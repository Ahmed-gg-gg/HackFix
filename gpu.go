package main

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// tErr is an error with a message in both languages.
type tErr T

func (e tErr) Error() string { return e.En }

const igpuPath = "PciRoot(0x0)/Pci(0x2,0x0)"

// Intel graphics by generation. Max is the last Darwin whose drivers know it.
// GT1 parts (HD 510, HD 610, UHD 610...) have no driver at all.
var intelGens = []struct {
	Name     string
	Max      int
	IDs, GT1 string
}{
	{"Sandy Bridge", 17, "0112 0116 0122 0126", "0102 0106 010A"},
	{"Ivy Bridge", 20, "0162 0166 016A", "0152 0156 015A"},
	{"Haswell", 21, "0412 0416 041A 041B 041E 0422 0426 042A 042B 042E 0A16 0A1A 0A1B 0A1E 0A12 0A22 0A26 0A2A 0A2B 0A2E 0C12 0C16 0C1A 0C1B 0C1E 0C22 0C26 0C2A 0C2B 0C2E 0D12 0D16 0D1A 0D1B 0D1E 0D22 0D26 0D2A 0D2B 0D2E",
		"0402 0406 040A 040B 040E 0A02 0A06 0A0A 0A0B 0A0E 0C02 0C06 0C0A 0C0B 0C0E 0D02 0D06 0D0A 0D0B 0D0E"},
	{"Broadwell", 21, "1612 1616 161A 161B 161D 161E 1622 1626 162A 162B 162D 162E", "1602 1606 160A 160B 160D 160E"},
	{"Skylake", 21, "1912 1916 1917 191A 191B 191D 191E 1921 1923 1926 1927 192A 192B 192D 1932 193A 193B 193D", "1902 1906 190A 190B 190E 1913 1915"},
	{"Kaby Lake", 25, "5912 5916 5917 591A 591B 591C 591D 591E 5921 5923 5926 5927 593B 87C0", "5902 5906 5908 590A 590B 590E 5913 5915"},
	{"Coffee Lake", 25, "3E91 3E92 3E94 3E96 3E98 3E9A 3E9B 3EA0 3EA2 3EA3 3EA5 3EA6 3EA7 3EA8 3EA9 87CA 9B41 9BC0 9BC2 9BC4 9BC5 9BC6 9BC8 9BCA 9BCB 9BCC 9BE6 9BF6",
		"3E90 3E93 3E99 3E9C 3EA1 3EA4 9B21 9BA0 9BA2 9BA4 9BA5 9BA8 9BAA 9BAB 9BAC"},
	{"Ice Lake", 25, "8A51 8A52 8A53 8A5A 8A5B 8A5C 8A5D 8A70 8A71", "8A50 8A54 8A56 8A57 8A58 8A59"},
}

// intelGPU returns the generation name, its last Darwin, and whether macOS
// has a driver for this part at all.
func intelGPU(dev uint16) (gen string, last int, ok bool) {
	id := fmt.Sprintf("%04X", dev)
	for _, g := range intelGens {
		if strings.Contains(g.IDs, id) {
			return g.Name, g.Max, true
		}
		if strings.Contains(g.GT1, id) {
			return g.Name, 0, false
		}
	}
	return "", 0, false
}

func isID(dev uint16, list string) bool { return strings.Contains(list, fmt.Sprintf("%04X", dev)) }

// igpuProps returns the DeviceProperties for an Intel GPU, following
// Dortania's config.plist tables. headless is for desktops whose monitor
// is connected to another card.
func igpuProps(dev uint16, laptop, headless bool, darwin, width int) (map[string]string, error) {
	gen, last, ok := intelGPU(dev)
	sky13 := gen == "Skylake" && darwin >= 22
	if !ok {
		return nil, tErr{"كارت Intel ده مالوش تعريف في ماك", "macOS has no driver for this Intel GPU"}
	}
	if darwin > last && !sky13 {
		return nil, tErr{"كارت " + gen + " مش مدعوم في نسخة macOS دي. محتاج نسخة أقدم أو OpenCore Legacy Patcher", gen + " graphics are not supported on this macOS. Use an older version or OpenCore Legacy Patcher"}
	}
	platform, spoof := "", ""
	pick := func(book, desk, blind string) {
		switch {
		case laptop:
			platform = book
		case headless:
			platform = blind
		default:
			platform = desk
		}
	}
	m := map[string]string{}
	switch gen {
	case "Sandy Bridge":
		id := "10000300"
		switch {
		case laptop:
			id = "00000100"
			if width >= 1600 {
				m["AAPL00,DualLink"] = "01000000"
			}
		case headless:
			id, m["device-id"] = "00000500", "02010000"
		default:
			m["device-id"] = "26010000"
		}
		m["AAPL,snb-platform-id"] = id
		return m, nil
	case "Ivy Bridge":
		book := "04006601"
		if width > 0 && width < 1600 {
			book = "03006601"
		}
		pick(book, "0A006601", "07006201")
	case "Haswell":
		pick("0600260A", "0300220D", "04001204")
		if isID(dev, "0A26 0A2A 0A2B 0A2E 0D22 0D26 0D2A 0D2B 0D2E") && laptop {
			platform = "0500260A"
		} else if isID(dev, "0412 0416 041A 041B 041E 0A16 0A1A 0A1B 0A1E") {
			spoof = "12040000"
		}
		if laptop {
			m["framebuffer-cursormem"] = "00009000"
		}
	case "Broadwell":
		pick("06002616", "07002216", "07002216")
		if isID(dev, "1612") {
			spoof = "26160000"
		}
	case "Skylake":
		if sky13 { // Apple dropped Skylake in 13; the Kaby Lake driver runs it
			pick("00001659", "00001259", "03001259")
			spoof = "12590000"
			if laptop {
				spoof = "16590000"
				if isID(dev, "191B 191D 1932 193A 193B 193D") {
					platform, spoof = "00001B59", "1B590000"
				}
			}
			break
		}
		pick("00001619", "00001219", "01001219")
		if !isID(dev, "1916 191E 1926 1927 1912 1932 1917 193B 191B") {
			spoof = "1B190000"
		}
	case "Kaby Lake":
		pick("00001B59", "00001259", "03001259")
		if laptop && dev == 0x5917 {
			platform = "0000C087"
		}
		if !isID(dev, "5912 5916 591B 591C 591E 5926 5927 5923 87C0") {
			spoof = "16590000"
			if !laptop {
				spoof = "12590000"
			}
		}
	case "Coffee Lake":
		pick("0900A53E", "07009B3E", "0300913E")
		if laptop && isID(dev, "3EA0 3EA2 3EA3 9B41 9BCA 9BCB 9BCC") {
			platform = "00009B3E"
		}
		if headless && !laptop && isID(dev, "9BC5 9BC8 9BC6 9BE6 9BF6") {
			platform = "0300C89B"
		}
		if !isID(dev, "3E9B 3EA5 3EA6 3E92 3E91 3E98 9BC8 9BC5") {
			spoof = "9B3E0000"
		}
	case "Ice Lake":
		pick("0000528A", "0000528A", "0000528A")
	default:
		return nil, tErr{"الجيل ده لازم يتظبط يدوي من الدليل", "This generation has to be set up by hand from the guide"}
	}
	m["AAPL,ig-platform-id"] = platform
	if spoof != "" {
		m["device-id"] = spoof
	}
	if !headless || laptop {
		m["framebuffer-patch-enable"] = "01000000"
		m["framebuffer-stolenmem"] = "00003001"
		if gen != "Haswell" || !laptop {
			m["framebuffer-fbmem"] = "00009000"
		}
	}
	return m, nil
}

// gpuKind sorts a graphics card: ok, spoof (works under another ID), old
// (dropped by Apple, the last Darwin is returned), apu, or none.
func gpuKind(g PCI) (kind string, last int, spoof uint16) {
	d := g.Device
	in := func(lo, hi uint16) bool { return d >= lo && d <= hi }
	switch g.Vendor {
	case 0x8086:
		_, last, ok := intelGPU(d)
		switch {
		case !ok:
			return "none", 0, 0
		case last < 25 && !isID(d, intelGens[4].IDs):
			return "old", last, 0
		}
		return "ok", 0, 0
	case 0x10de:
		switch {
		case in(0x0FC0, 0x103F), in(0x1180, 0x11FF), in(0x1280, 0x12BF):
			return "old", 20, 0 // Kepler
		case in(0x1340, 0x1DFF):
			return "old", 17, 0 // Maxwell and Pascal
		}
		return "none", 0, 0
	case 0x1002:
		switch {
		case slices.Contains([]uint16{0x15D8, 0x15DD, 0x15E7, 0x1636, 0x1638, 0x164C}, d):
			return "apu", 0, 0
		case d == 0x73EF:
			return "spoof", 0, 0x73FF
		case d == 0x73A5 || d == 0x73AF:
			return "spoof", 0, 0x73BF
		case d == 0x73E1:
			return "spoof", 0, 0x73E3
		case in(0x6980, 0x699F):
			return "spoof", 0, 0x67FF
		case slices.Contains([]uint16{0x73BF, 0x73A2, 0x73A3, 0x73AB, 0x73FF, 0x73E0, 0x73E3, 0x7310, 0x7312, 0x7319, 0x731B, 0x731F, 0x7340, 0x7341, 0x7347, 0x734F, 0x7360}, d),
			in(0x6860, 0x687F), in(0x66A0, 0x66AF), in(0x67C0, 0x67FF), in(0x6940, 0x694F):
			return "ok", 0, 0
		case in(0x6600, 0x665F), in(0x6780, 0x67BF), in(0x6800, 0x683F), in(0x6900, 0x693F), in(0x7300, 0x730F):
			return "old", 21, 0
		}
	}
	return "none", 0, 0
}

// usable tells whether this macOS can drive the card, with a fix if needed.
func usable(g PCI, darwin int) bool {
	k, last, _ := gpuKind(g)
	return k == "ok" || k == "spoof" || k == "old" && darwin <= last
}

func navi(g PCI) bool { return g.Vendor == 0x1002 && g.Device >= 0x7310 && g.Device <= 0x73FF }

// external lists graphics cards other than the processor's own.
func (f *Facts) external() []PCI {
	var out []PCI
	for _, g := range f.gpus() {
		if k, _, _ := gpuKind(g); g.Vendor == 0x10de || g.Vendor == 0x1002 && k != "apu" {
			out = append(out, g)
		}
	}
	return out
}

func (f *Facts) intelGPU() *PCI {
	for _, g := range f.gpus() {
		if g.Vendor == 0x8086 {
			return &g
		}
	}
	return nil
}

// props writes DeviceProperties, given as hex, for one device.
func (s *Stage) props(path string, m map[string]string) {
	d := sub(s.Cfg, "DeviceProperties", "Add", path)
	keys := make([]string, 0, len(m))
	for k, v := range m {
		b, err := hex.DecodeString(v)
		if err != nil {
			panic(err)
		}
		d[k] = b
		keys = append(keys, k+"="+v)
	}
	slices.Sort(keys)
	s.say("خصائص %s: %s", "Properties of %s: %s", path, strings.Join(keys, ", "))
}

func fixIGPU(s *Stage, p Params) error {
	g := s.F.intelGPU()
	if g == nil {
		return tErr{"مفيش كارت شاشة Intel ظاهر في الجهاز ده", "No Intel GPU was found in this machine"}
	}
	headless := false
	if !s.F.Laptop {
		for _, x := range s.F.external() {
			headless = headless || usable(x, s.F.Darwin)
		}
	}
	m, err := igpuProps(g.Device, s.F.Laptop, headless, s.F.Darwin, s.F.ScreenW)
	if err != nil {
		return err
	}
	if err := s.addGreen(); err != nil {
		return err
	}
	// Patches written for another framebuffer would corrupt this one.
	d := sub(s.Cfg, "DeviceProperties", "Add", igpuPath)
	for k := range d {
		if strings.HasPrefix(k, "framebuffer-") || k == "device-id" || k == "AAPL,snb-platform-id" {
			delete(d, k)
		}
	}
	s.setBootArgs(isArg("-igfxvesa"))
	s.props(igpuPath, m)
	return nil
}

func fixSpoof(s *Stage, p Params) error {
	for _, g := range s.F.external() {
		if k, _, id := gpuKind(g); k == "spoof" {
			if g.Path == "" {
				return errNoPath
			}
			if err := s.addGreen(); err != nil {
				return err
			}
			s.props(g.Path, map[string]string{"device-id": fmt.Sprintf("%02X%02X0000", id&0xff, id>>8)})
			if navi(g) {
				s.setBootArgs(isArg("agdpmod"), "agdpmod=pikera")
			}
			return nil
		}
	}
	return tErr{"مفيش كارت محتاج التعديل ده", "No card here needs this change"}
}

var errNoPath = tErr{"معرفتش أحدد مكان الكارت على اللوحة، فماقدرش أكتب الإعداد ده", "The card's position on the board is unknown, so this can't be written"}

// fixDGPU hides cards macOS cannot drive. The boot argument hides every
// external card, so it is only used when none of them works.
func fixDGPU(s *Stage, p Params) error {
	var dead []PCI
	good := false
	for _, g := range s.F.external() {
		if usable(g, s.F.Darwin) {
			good = true
		} else {
			dead = append(dead, g)
		}
	}
	if len(dead) == 0 {
		return tErr{"مفيش كارت محتاج يتخفي", "There is no card to hide"}
	}
	if err := s.addGreen(); err != nil {
		return err
	}
	if !good {
		s.setBootArgs(isArg("-wegnoegpu"), "-wegnoegpu")
		return nil
	}
	for _, g := range dead {
		if g.Path == "" {
			return errNoPath
		}
		s.props(g.Path, map[string]string{"disable-gpu": "01000000"})
	}
	s.setBootArgs(isArg("-wegnoegpu"))
	return nil
}
