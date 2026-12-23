package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------------------
// Serial port

type PortInfo struct {
	Name string `json:"name"`
	H4   bool   `json:"h4"` // its USB ID is the NanoVNA's
}

var reTTY = regexp.MustCompile(`^/dev/cu\.(usbmodem|usbserial)\S*$`)

// listPorts returns USB serial ports present now, NanoVNAs first.
// macOS names CDC-ACM devices /dev/cu.usbmodem* and FTDI bridges /dev/cu.usbserial*.
func listPorts() []PortInfo {
	h4 := h4Devices()
	out := []PortInfo{}
	seen := map[string]bool{}
	for _, pat := range []string{"/dev/cu.usbmodem*", "/dev/cu.usbserial*"} {
		found, _ := filepath.Glob(pat)
		for _, f := range found {
			if seen[f] {
				continue
			}
			seen[f] = true
			out = append(out, PortInfo{f, h4[f]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.H4 != b.H4 {
			return a.H4
		}
		if len(a.Name) != len(b.Name) {
			return len(a.Name) < len(b.Name)
		}
		return a.Name < b.Name
	})
	return out
}

// h4Devices returns the /dev/cu.* paths whose owning USB device has the
// NanoVNA's VID:PID (0483:5740), so the UI can badge the H4 first in the port
// list. Parsed from ioreg's tree output.
func h4Devices() map[string]bool {
	b, err := exec.Command("ioreg", "-r", "-c", "IOUSBHostDevice", "-l", "-w", "0").Output()
	if err != nil {
		return map[string]bool{}
	}
	return parseIoregForUSB(string(b), "1155", "22336")
}

// parseIoregForUSB walks ioreg's indented tree output and returns the
// IOCalloutDevice paths (/dev/cu.*) whose nearest IOUSBHostDevice ancestor has
// the given decimal idVendor and idProduct. A depth stack keyed on the column
// of the "+-o" marker tracks ancestry; VID and PID properties are collected
// into the owning node's frame as they appear.
func parseIoregForUSB(input, wantVID, wantPID string) map[string]bool {
	out := map[string]bool{}
	type frame struct {
		indent int
		class  string
		vid    string
		pid    string
	}
	var stack []frame
	reNode := regexp.MustCompile(`^(.*)\+-o .*?<class (\S+?),`)
	reVID := regexp.MustCompile(`"idVendor"\s*=\s*(\d+)`)
	rePID := regexp.MustCompile(`"idProduct"\s*=\s*(\d+)`)
	reDev := regexp.MustCompile(`"IOCalloutDevice"\s*=\s*"([^"]+)"`)
	for _, line := range strings.Split(input, "\n") {
		if m := reNode.FindStringSubmatch(line); m != nil {
			indent := len(m[1])
			for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
				stack = stack[:len(stack)-1]
			}
			stack = append(stack, frame{indent: indent, class: m[2]})
			continue
		}
		if len(stack) == 0 {
			continue
		}
		top := &stack[len(stack)-1]
		if top.class == "IOUSBHostDevice" {
			if m := reVID.FindStringSubmatch(line); m != nil {
				top.vid = m[1]
			}
			if m := rePID.FindStringSubmatch(line); m != nil {
				top.pid = m[1]
			}
		}
		if m := reDev.FindStringSubmatch(line); m != nil {
			// Only the nearest IOUSBHostDevice ancestor owns this serial
			// device; further ancestors are hubs.
			for i := len(stack) - 1; i >= 0; i-- {
				f := stack[i]
				if f.class != "IOUSBHostDevice" {
					continue
				}
				if f.vid == wantVID && f.pid == wantPID {
					out[m[1]] = true
				}
				break
			}
		}
	}
	return out
}

// heldBy names another program that has the port open.
func heldBy(name string) string {
	if real, err := filepath.EvalSymlinks(name); err == nil {
		name = real
	}
	b, err := exec.Command("lsof", "-t", name).Output()
	if err != nil || len(strings.TrimSpace(string(b))) == 0 {
		return ""
	}
	me := os.Getpid()
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var pid int
		fmt.Sscanf(line, "%d", &pid)
		if pid == 0 || pid == me {
			continue
		}
		c, _ := exec.Command("ps", "-p", fmt.Sprint(pid), "-o", "comm=").Output()
		if s := strings.TrimSpace(string(c)); s != "" {
			return filepath.Base(s)
		}
		return "another program"
	}
	return ""
}

type ttyPort struct{ f *os.File }

func openSerial(name string) (Port, error) {
	if !reTTY.MatchString(name) {
		return nil, errors.New("pick a USB serial port")
	}
	busy := func(who string) error {
		return fmt.Errorf("%s is in use by %s. Close NanoVNA Saver or anything else using the NanoVNA, then try again", name, who)
	}
	if who := heldBy(name); who != "" {
		return nil, busy(who)
	}
	f, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, os.ErrPermission):
		return nil, fmt.Errorf("this account is not allowed to use %s. Unplug the NanoVNA and plug it in again", name)
	case errors.Is(err, syscall.EBUSY):
		return nil, busy("another program")
	case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENXIO), errors.Is(err, syscall.ENODEV):
		return nil, fmt.Errorf("%s is gone. Check the USB cable and that the NanoVNA is switched on", name)
	case err != nil:
		return nil, fmt.Errorf("could not open %s: %w", name, err)
	}
	if err = setRaw(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("could not set up %s: %w", name, err)
	}
	return &ttyPort{f}, nil
}

// setRaw: 115200 8N1, no flow control, every byte passed through untouched.
// Darwin names the termios ioctls TIOCGETA/TIOCSETA and takes real baud values
// in Ispeed/Ospeed, not the index-mask Linux uses in Cflag.
func setRaw(f *os.File) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var e syscall.Errno
	err = c.Control(func(fd uintptr) {
		call := func(req, arg uintptr) syscall.Errno {
			_, _, n := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
			return n
		}
		var t syscall.Termios
		if e = call(syscall.TIOCGETA, uintptr(unsafe.Pointer(&t))); e != 0 {
			return
		}
		const crtscts = 0x00030000 // CCTS_OFLOW | CRTS_IFLOW
		t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
		t.Cflag &^= uint64(crtscts | syscall.CSIZE | syscall.PARENB | syscall.CSTOPB)
		t.Cflag |= uint64(syscall.CS8 | syscall.CREAD | syscall.CLOCAL)
		t.Ispeed, t.Ospeed = 115200, 115200
		t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 1, 0
		if e = call(syscall.TIOCSETA, uintptr(unsafe.Pointer(&t))); e != 0 {
			return
		}
		call(syscall.TIOCEXCL, 0) // no one else may open it now
		lines := int32(syscall.TIOCM_DTR | syscall.TIOCM_RTS)
		call(syscall.TIOCMBIS, uintptr(unsafe.Pointer(&lines)))
		flush := int32(3) // FREAD | FWRITE
		call(syscall.TIOCFLUSH, uintptr(unsafe.Pointer(&flush)))
	})
	if err == nil && e != 0 {
		err = e
	}
	return err
}

func (p *ttyPort) Read(b []byte) (int, error) {
	if err := p.f.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		return 0, err
	}
	n, err := p.f.Read(b)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = nil
	} else if err == io.EOF {
		err = errors.New("the port closed")
	}
	return n, err
}

func (p *ttyPort) Write(b []byte) (int, error) {
	if err := p.f.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return 0, err
	}
	n, err := p.f.Write(b)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = errors.New("write timed out")
	}
	return n, err
}

func (p *ttyPort) Close() error { return p.f.Close() }

// ---------------------------------------------------------------------------
// Window and shell

var macBrowsers = []string{
	"Google Chrome",
	"Chromium",
	"Microsoft Edge",
	"Brave Browser",
	"Arc",
}

// How long main.go's poll waits with no UI heartbeat before deciding the
// window is gone. macOS Chrome does not quit when its last --app window
// closes (if the user has other Chrome windows open), so the HTTP tab going
// quiet is the only fallback signal. The UI's own watch() hits /api/state
// every 5 s while connected and /api/ports every 1.5 s while not, so
// quietLimit must comfortably outlast one such cycle. 10 s is just over
// 2× the heartbeat interval — small enough for the red-X close to feel
// prompt, large enough that a one-off slow state tick doesn't false-trip
// it. Cmd-Q on DipDesk or on the browser runs the same cleanup instantly
// through the signal path, so this limit only shapes the red-X close-with-
// other-Chrome-windows-open case.
const (
	quietLimit = 10 * time.Second
	pollSleep  = 2 * time.Second
)

// chromeCmd is the Chrome-family process we started with --app, kept so
// closeWindow can end it after the window shuts.
var chromeCmd *exec.Cmd

// runWindow gives DipDesk a window of its own using a Chromium-family browser
// from /Applications, with a separate profile. opened is false when none of
// them is installed, and the caller should use the default browser. Returns
// closed=false in every case: on macOS Chrome does not exit when its last
// window closes, so main.go's quiet-poll is the only way to know.
func runWindow(url, data string) (opened, closed bool) {
	if os.Geteuid() == 0 {
		return false, false
	}
	profile := filepath.Join(data, "window")
	for _, b := range macBrowsers {
		exe := filepath.Join("/Applications", b+".app", "Contents", "MacOS", b)
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		cmd := exec.Command(exe,
			"--app="+url,
			"--user-data-dir="+profile,
			"--class=dipdesk",
			"--window-size=1360,860",
			"--no-first-run",
			"--no-default-browser-check",
			"--disable-background-networking",
			"--disable-sync",
			"--password-store=basic",
		)
		if err := cmd.Start(); err != nil {
			continue
		}
		// Give the browser a moment to open its window; if it died (profile
		// locked, binary quarantined, etc.), try the next browser.
		time.Sleep(400 * time.Millisecond)
		if cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			continue
		}
		chromeCmd = cmd
		// If Chrome exits on its own (user Cmd-Q'd it, or killed it) or is
		// ended by closeWindow, wake main's signal handler so the shutdown
		// runs through the same path as a Cmd-Q on DipDesk itself. The
		// signal handler is a sync.Once; firing it again is a no-op.
		go func() {
			_, _ = cmd.Process.Wait()
			_ = syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
		}()
		return true, false
	}
	return false, false
}

// closeWindow ends the Chrome-family process runWindow started, so its Dock
// icon goes away when DipDesk itself exits. The goroutine in runWindow owns
// cmd.Wait and takes care of reaping; we only signal here.
func closeWindow() {
	cmd := chromeCmd
	chromeCmd = nil
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
}

func showError(s string) {
	fmt.Fprintln(os.Stderr, s)
	script := fmt.Sprintf(`display dialog %q with title %q with icon stop buttons {"OK"} default button "OK"`,
		s, appName)
	exec.Command("osascript", "-e", script).Run()
}

func openURL(u string) error    { return exec.Command("/usr/bin/open", u).Run() }
func openFolder(d string) error { return exec.Command("/usr/bin/open", d).Start() }

func documentsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents")
}

// ---------------------------------------------------------------------------
// One copy at a time

// claim makes this the running copy. Same shape as Linux: an exclusive flock on
// a file under the data dir, keeping the handle open so the kernel releases it
// when the program ends. If another copy holds it, we read its URL and token.
func claim(data string, app *App) (string, bool) {
	if os.MkdirAll(data, 0o700) != nil {
		return "", true
	}
	f, err := os.OpenFile(filepath.Join(data, "running"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return "", true
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		b, _ := io.ReadAll(f)
		f.Close()
		base, token, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
		return ticketFrom(base, token), false
	}
	f.Truncate(0)
	f.WriteAt([]byte("http://"+app.addr+" "+app.token), 0)
	held = f // open until the program ends
	return "", true
}

var held *os.File

// startURL is the address to hand to a browser. Anyone on the computer can read
// a running program's command line, so it must not hold the real token.
func startURL(a *App) string { return a.ticket() }

const noBrowser = "DipDesk needs a web browser. None could be started."
