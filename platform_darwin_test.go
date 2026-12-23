package main

import (
	"reflect"
	"sort"
	"testing"
)

// A crafted ioreg fragment with two USB devices, one of which is the NanoVNA
// (idVendor 1155, idProduct 22336), nested two levels inside a hub. The
// serial device lives three levels deeper still.
const ioregSample = `+-o USB2.1 Hub  <class IOUSBHostDevice, id 0x1, registered>
  |   "idVendor" = 1507
  |   "idProduct" = 1552
  +-o AppleUSB20Hub  <class AppleUSB20Hub, id 0x2, registered>
  | +-o AppleUSB20HubPort  <class AppleUSB20HubPort, id 0x3, registered>
  | | +-o NanoVNA  <class IOUSBHostDevice, id 0x4, registered>
  | |   |   "idVendor" = 1155
  | |   |   "idProduct" = 22336
  | |   +-o IOUSBHostInterface@1  <class IOUSBHostInterface, id 0x5, registered>
  | |   | +-o AppleUSBACMData  <class AppleUSBACMData, id 0x6, registered>
  | |   |   +-o IOSerialBSDClient  <class IOSerialBSDClient, id 0x7, registered>
  | |   |         "IOCalloutDevice" = "/dev/cu.usbmodem13101"
  | |   |         "IODialinDevice" = "/dev/tty.usbmodem13101"
  | +-o AppleUSB20HubPort  <class AppleUSB20HubPort, id 0x8, registered>
  | | +-o Other  <class IOUSBHostDevice, id 0x9, registered>
  | |     "idVendor" = 8594
  | |     "idProduct" = 16
`

func TestParseIoregForUSB_MatchesNanoVNA(t *testing.T) {
	got := parseIoregForUSB(ioregSample, "1155", "22336")
	want := map[string]bool{"/dev/cu.usbmodem13101": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("want %v, got %v", want, got)
	}
}

func TestParseIoregForUSB_IgnoresOtherVendors(t *testing.T) {
	got := parseIoregForUSB(ioregSample, "1507", "1552")
	if len(got) != 0 {
		t.Errorf("hub has no IOCalloutDevice child; want empty, got %v", got)
	}
}

func TestParseIoregForUSB_Empty(t *testing.T) {
	if got := parseIoregForUSB("", "1155", "22336"); len(got) != 0 {
		t.Errorf("want empty, got %v", got)
	}
}

func TestListPortsSortsH4First(t *testing.T) {
	// listPorts talks to the live filesystem, so we can't fully control it
	// here. But we can at least assert that when it returns, H4-tagged
	// entries come before untagged ones.
	ports := listPorts()
	tagged := []string{}
	for _, p := range ports {
		if p.H4 {
			tagged = append(tagged, p.Name)
		}
	}
	sort.Strings(tagged)
	for i, p := range ports {
		if !p.H4 {
			for j := i + 1; j < len(ports); j++ {
				if ports[j].H4 {
					t.Errorf("H4 port %q at position %d sorts after non-H4 %q at %d",
						ports[j].Name, j, p.Name, i)
				}
			}
			break
		}
	}
}
