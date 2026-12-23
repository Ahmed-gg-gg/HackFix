package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Readers for the formats Windows describes hardware in. They are kept apart
// from the calls that fetch the data, so they can be tested anywhere.

var identRe = regexp.MustCompile(`Family (\d+) Model (\d+) Stepping (\d+)`)

// parseIdent reads "Intel64 Family 6 Model 158 Stepping 10".
func parseIdent(s string) (fam, model, step int) {
	if m := identRe.FindStringSubmatch(s); m != nil {
		fam, _ = strconv.Atoi(m[1])
		model, _ = strconv.Atoi(m[2])
		step, _ = strconv.Atoi(m[3])
	}
	return
}

func hexAfter(s, key string, digits int) (uint32, bool) {
	i := strings.Index(strings.ToUpper(s), key)
	if i < 0 || len(s) < i+len(key)+digits {
		return 0, false
	}
	n, err := strconv.ParseUint(s[i+len(key):i+len(key)+digits], 16, 32)
	return uint32(n), err == nil
}

// winDev is one device as SetupAPI lists it.
type winDev struct {
	Bus     string // enumerator: PCI, USB, ACPI, HDAUDIO...
	Class   string
	Name    string
	HW, Com []string // hardware and compatible IDs
	Paths   []string // location paths
}

// devicePath turns PCIROOT(0)#PCI(1C04)#PCI(0000) into the form OpenCore's
// DeviceProperties use.
func devicePath(paths []string) string {
	for _, p := range paths {
		var out strings.Builder
		ok := true
		for i, x := range strings.Split(strings.ToUpper(p), "#") {
			v, found := strings.CutSuffix(x[strings.IndexByte(x, '(')+1:], ")")
			n, err := strconv.ParseUint(v, 16, 16)
			switch {
			case !found || err != nil:
				ok = false
			case i == 0 && strings.HasPrefix(x, "PCIROOT("):
				fmt.Fprintf(&out, "PciRoot(0x%X)", n)
			case i > 0 && strings.HasPrefix(x, "PCI("):
				fmt.Fprintf(&out, "/Pci(0x%X,0x%X)", n>>8, n&0xff)
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && out.Len() > 0 {
			return out.String()
		}
	}
	return ""
}

// add files one device under the right part of the PC.
func (p *PC) add(d winDev) {
	ids := append(slices.Clone(d.HW), d.Com...)
	if len(d.HW) == 0 {
		return
	}
	switch d.Bus {
	case "PCI":
		v, ok1 := hexAfter(d.HW[0], "VEN_", 4)
		dev, ok2 := hexAfter(d.HW[0], "DEV_", 4)
		if !ok1 || !ok2 {
			return
		}
		x := PCI{Vendor: uint16(v), Device: uint16(dev), Name: d.Name, Path: devicePath(d.Paths)}
		for _, id := range ids {
			if c, ok := hexAfter(id, "CC_", 6); ok {
				x.Class = c
				break
			} else if c, ok := hexAfter(id, "CC_", 4); ok && x.Class == 0 {
				x.Class = c << 8
			}
		}
		p.PCI = append(p.PCI, x)
	case "USB":
		v, ok1 := hexAfter(d.HW[0], "VID_", 4)
		dev, ok2 := hexAfter(d.HW[0], "PID_", 4)
		if !ok1 || !ok2 || strings.Contains(strings.ToUpper(d.HW[0]), "&MI_") {
			return
		}
		n := d.Name
		if d.Class == "Bluetooth" && !strings.Contains(strings.ToLower(n), "bluetooth") {
			n += " Bluetooth"
		}
		if d.Class == "Biometric" && !strings.Contains(strings.ToLower(n), "fingerprint") {
			n += " Fingerprint"
		}
		p.USB = append(p.USB, USB{uint16(v), uint16(dev), strings.TrimSpace(n)})
	case "HDAUDIO", "INTELAUDIO", "SOUNDWIRE":
		v, ok1 := hexAfter(d.HW[0], "VEN_", 4)
		dev, ok2 := hexAfter(d.HW[0], "DEV_", 4)
		if !ok1 || !ok2 || !strings.Contains(strings.ToUpper(d.HW[0]), "FUNC_01") {
			return
		}
		switch id := v<<16 | dev; {
		case v == 0x8086 || v == 0x10de || v == 0x1002: // HDMI sound of a graphics card
		case !slices.Contains(p.Codecs, id):
			p.Codecs = append(p.Codecs, id)
		}
	case "ACPI":
		for _, id := range ids {
			if id, ok := strings.CutPrefix(id, "*"); ok && !slices.Contains(p.HIDs, id) {
				p.HIDs = append(p.HIDs, strings.ToUpper(id))
			}
		}
	}
}

// chassis returns the enclosure type from the raw SMBIOS data, 0 if unknown.
func chassis(raw []byte) byte {
	if len(raw) < 8 {
		return 0
	}
	t := raw[8:]
	for len(t) >= 4 {
		kind, n := t[0], int(t[1])
		if n < 4 || n > len(t) {
			return 0
		}
		if kind == 3 && n > 5 {
			return t[5] & 0x7f
		}
		end := bytes.Index(t[n:], []byte{0, 0})
		if end < 0 {
			return 0
		}
		t = t[n+end+2:]
	}
	return 0
}

func portable(chassis byte) bool {
	return slices.Contains([]byte{8, 9, 10, 14, 30, 31, 32}, chassis)
}

var busNames = map[uint32]string{1: "SCSI", 3: "ATA", 7: "USB", 8: "RAID", 9: "iSCSI", 10: "SAS", 11: "SATA", 12: "SD", 13: "MMC", 16: "Storage Spaces", 17: "NVMe", 19: "UFS"}

// diskName reads a STORAGE_DEVICE_DESCRIPTOR.
func diskName(b []byte) (name, bus string) {
	if len(b) < 32 {
		return
	}
	text := func(at int) string {
		o := int(binary.LittleEndian.Uint32(b[at:]))
		if o == 0 || o >= len(b) {
			return ""
		}
		s, _, _ := bytes.Cut(b[o:], []byte{0})
		return strings.TrimSpace(string(s))
	}
	return strings.TrimSpace(text(12) + " " + text(16)), busNames[binary.LittleEndian.Uint32(b[28:])]
}

type extent struct {
	Start, Size uint64
	ESP, Mac    bool
}

var espType = []byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}

// The types Apple made up (APFS, HFS+, Core Storage) all end the same way.
var macType = []byte{0xaa, 0x11, 0xaa, 0x11, 0x00, 0x30, 0x65, 0x43, 0xec, 0xac}

// diskLayout reads a DRIVE_LAYOUT_INFORMATION_EX.
func diskLayout(b []byte) (gpt bool, parts []extent) {
	if len(b) < 48 {
		return
	}
	gpt = binary.LittleEndian.Uint32(b) == 1
	n := int(binary.LittleEndian.Uint32(b[4:]))
	for i := 0; i < n && len(b) >= 48+(i+1)*144; i++ {
		e := b[48+i*144:]
		x := extent{binary.LittleEndian.Uint64(e[8:]), binary.LittleEndian.Uint64(e[16:]), gpt && bytes.Equal(e[32:48], espType), gpt && bytes.Equal(e[38:48], macType)}
		if x.Size > 0 {
			parts = append(parts, x)
		}
	}
	return
}

// fill sets what the layout says about the disk.
func (d *Disk) fill(size uint64, gpt bool, parts []extent) {
	d.GB, d.GPT = int(size/1e9), gpt
	slices.SortFunc(parts, func(a, b extent) int { return int(int64(a.Start-b.Start) >> 20) })
	at, gap := uint64(1<<20), uint64(0)
	for _, x := range parts {
		if x.Start > at {
			gap = max(gap, x.Start-at)
		}
		at = max(at, x.Start+x.Size)
		d.Mac = d.Mac || x.Mac
		if x.ESP {
			d.ESPs++
			d.ESP = max(d.ESP, int(x.Size>>20))
		}
	}
	if size > at {
		gap = max(gap, size-at)
	}
	d.Free = int(gap >> 30)
}
