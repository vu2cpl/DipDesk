# DipDesk 0.3.2

A Windows, Linux and macOS app for the NanoVNA, in the style of the DipStick firmware from DudeTested. It works with the stock NanoVNA-D firmware, so there is nothing to flash.

**Status: early version, tested on a real NanoVNA-H4** running stock NanoVNA-D firmware. Other NanoVNA models have not been tested. If a reading matters, check it against the NanoVNA's own screen. The Linux version has been tested on an AMD64 laptop running Linux Mint. It has not yet been confirmed on a Raspberry Pi. The macOS version is new: it builds and starts on Apple Silicon Macs, and opens the UI in the default browser.

![Antenna Check, with the SSB part of 20 m shaded (demo data)](docs/antenna-check.png)

![Multi-band Scan as a single sweep (demo data)](docs/single-sweep.png)

**New here? Read the [DipDesk User Guide](docs/DipDesk-User-Guide.pdf) (PDF, 26 pages).** It covers every screen, with pictures, plus trimming an antenna, troubleshooting and plain definitions.

## Run it on Windows

1. Run `DipDesk-x.y.z-Setup.exe`. It installs for your account only, needs no administrator password, and adds Start menu and desktop shortcuts. Or, to run it without installing, unzip `DipDesk-x.y.z-Windows.zip` and double-click `DipDesk.exe`.
2. The program is not signed, so Windows may say "Windows protected your PC". Choose *More info*, then *Run anyway*, if you are happy to.
3. Close NanoVNA Saver, switch on the NanoVNA and plug it in. DipDesk finds it and connects.
4. Choose **Calibrate**, then **HF all bands**, and follow the steps. Tick *Include PORT 2* if you want to measure filters.

No NanoVNA to hand? Press **TRY THE DEMO**. Demo calibrations and results are kept apart from real ones, and demo files are marked as simulated.

Needs 64-bit Windows 10 or 11. The window uses Microsoft Edge WebView2, which Windows 11 includes and most Windows 10 PCs already have. Without it, DipDesk opens in your web browser.

## Run it on Debian, Ubuntu or Raspberry Pi OS

1. Download the package for your computer. If you're not sure which, type `dpkg --print-architecture` in a terminal.

   | It says | Package | Typical computer |
   |---|---|---|
   | `amd64` | `dipdesk_x.y.z_amd64.deb` | An ordinary PC or laptop |
   | `arm64` | `dipdesk_x.y.z_arm64.deb` | Raspberry Pi with the 64-bit system |
   | `armhf` | `dipdesk_x.y.z_armhf.deb` | Raspberry Pi with the 32-bit system |

2. In a terminal, go to the folder it's in and install it: `sudo apt install ./dipdesk_x.y.z_arm64.deb`
3. Unplug the NanoVNA if it was plugged in, then plug it back in. Start DipDesk from the menu, or type `dipdesk`.

DipDesk opens in its own window if Chromium, Chrome, Edge or Brave is installed, and in your web browser if not. The package lets whoever is sitting at the computer use the NanoVNA. If you're told the account is not allowed to, such as over a remote connection, type `sudo usermod -aG dialout $USER` and restart.

On a small screen, such as a 1280 x 720 handheld, DipDesk uses a tighter layout. If the text is too small, hold Ctrl and press + to enlarge it, or Ctrl and 0 to put it back.

To remove it: `sudo apt remove dipdesk`. Your calibrations stay in `~/.config/DipDesk`.

## Run it on macOS

No installer yet. Build from source:

    go build -o DipDesk .

Then plug in the NanoVNA and run `./DipDesk`. DipDesk opens the UI in your default browser (Safari, usually). Pick the `/dev/cu.usbmodem*` port for the NanoVNA from the list — Mac Minis and MacBooks typically show only one unless you have other USB-serial devices.

Needs macOS 11 (Big Sur) or later. Tested on Apple Silicon (arm64); an Intel (amd64) build should work but has not been tried. If `osascript` is not available (unusual on macOS), errors print to stderr instead of a dialog.

Known limits of the macOS build in this version:

- No chromeless window: the UI opens in Safari. A later version can detect Chrome, Brave, Edge or Chromium under `/Applications` and launch with `open -na "App" --args --app=<url>` for a window of its own.
- No H4 badge in the port list. All USB-serial devices are listed; the NanoVNA is the one on `/dev/cu.usbmodem*`.
- No `.app` bundle or `.dmg`.

Calibrations live in `~/Library/Application Support/DipDesk`. Exports go to `~/Documents/DipDesk`.

## Screens

| Screen | What it does |
|---|---|
| Antenna Check | SWR at your target, best SWR, most resonant frequency, 2:1 width, trim hint, live chart |
| Multi-band Scan | Best SWR in every band of a group, as a list or as a single sweep on one chart |
| Tune Mode | One frequency, live, with a meter and history |
| Charts | SWR, Smith, R + jX, return loss, over a band or any range |
| Cable Check | Length, loss on every band, distance to a short |
| Coax Test | A cable's impedance and velocity factor |
| Filter / S21 | Filter type, -3 dB points, insertion loss |
| Saved Results | Keep a result and compare it with a live sweep |

Exports: Touchstone (.s1p, .s2p), CSV and a one-page picture, into `Documents\DipDesk`.

## Good to know

- **New to this?** Rest the mouse on a reading with a dotted underline for a plain definition. *Tool tips* in Settings turns these on or off.
- **Mode shading:** when you choose a MODE in Antenna Check, the graph shades that part of the band, from the ARRL band plan (Region 2) or the IARU plans (Regions 1 and 3). It is a guide, not a statement of what your license allows.
- **Reading a graph:** move the mouse over it to see the frequency and value at that point. *Graph readout* in Settings turns this on or off.
- **To update on Windows,** close DipDesk and run the newer installer. **To remove it,** use *Installed apps* in Windows Settings; it asks before deleting your calibrations.
- **Calibrations live on the computer**, in `%APPDATA%\DipDesk` on Windows, `~/.config/DipDesk` on Linux, or `~/Library/Application Support/DipDesk` on macOS. The NanoVNA's own calibrations are never changed. Until you calibrate here, DipDesk uses the NanoVNA's own and marks it *NanoVNA CAL*.
- **Points** above the NanoVNA's own limit are measured as several sweeps joined together.
- **.s2p files** hold S11 and S21. The NanoVNA cannot measure S12 and S22, so they are written as zero.
- **Amplifiers:** never connect an amplifier's output to the NanoVNA without a suitable attenuator.
- Not included, because they belong to the device itself: firmware update, SD card, touch, brightness and jog settings.

## Build it

Install Go 1.22 or later, then run in this folder:

    go test .
    go build -ldflags "-s -w -H=windowsgui" -o DipDesk.exe .

To make the installer, put `DipDesk.exe` in `dist` and, with [NSIS](https://nsis.sourceforge.io) 3 that includes the 64-bit target, run:

    makensis -DVERSION=0.3.2 installer/dipdesk.nsi

To make the Debian packages, on Linux, run:

    sh installer/linux/build-deb.sh

The user guide is built from `docs/guide` with `python3 docs/guide/build.py`.

Everything the app itself needs is in the folder. `DipDesk.exe -serve` starts it without a window; `-simulate` makes it act as a NanoVNA on standard input and output.

## Credits and license

The measurement methods, band plans, wording and look come from [DipStick](https://github.com/HamRadioDude/NanoVNA-DipStick) by Dude Tested and Friends, built on [NanoVNA-D](https://github.com/DiSlord/NanoVNA-D) by DiSlord and the original NanoVNA by edy555. The USB approach was checked against [NanoVNA-Saver](https://github.com/NanoVNA-Saver/nanovna-saver). DipDesk is an independent project, not made or endorsed by any of them.

GNU GPL v3 or later, with no warranty: see `LICENSE`. If you share the program, share its source too. Parts with their own licenses: go-webview2 and go-winloader (MIT and ISC style, in `third_party`), golang.org/x/sys (BSD), Atkinson Hyperlegible Next (SIL OFL, in `ui/fonts`).
