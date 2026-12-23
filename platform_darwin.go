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

// h4Devices should return /dev/cu.* paths whose owning USB device matches the
// NanoVNA's VID:PID (0483:5740), so the UI can badge the H4 first in the
// port list. The macOS registry (ioreg) exposes the mapping but its output is
// deeply nested, and the IODialinDevice key names the /dev/tty.* twin of the
// /dev/cu.* path. Left empty for now; the port list still works without a
// badge. See the macOS-port TODO in README.
func h4Devices() map[string]bool { return map[string]bool{} }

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

// runWindow currently defers to the default browser via openURL. A future
// change can look for Chrome/Brave/Edge/Chromium under /Applications and
// launch with open -na "App" --args --app=<url> for a chromeless window.
func runWindow(url, data string) (opened, closed bool) { return false, false }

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
