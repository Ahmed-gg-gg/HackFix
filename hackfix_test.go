package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const guid = "11111111-2222-3333-4444-555555555555"

// macOnly skips what runs the tools and scripts of the Mac edition.
func macOnly(t *testing.T) {
	t.Helper()
	if onWindows {
		t.Skip("part of the Mac edition")
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fakeKext(t *testing.T, dir, name, id, ver, deps string) {
	exe := strings.TrimSuffix(filepath.Base(name), ".kext")
	libs := ""
	for _, d := range strings.Fields(deps) {
		libs += "<key>" + d + "</key><string>1</string>"
	}
	write(t, filepath.Join(dir, name, "Contents/Info.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>`+id+
		`</string><key>CFBundleExecutable</key><string>`+exe+`</string><key>CFBundleVersion</key><string>`+ver+`</string><key>OSBundleLibraries</key><dict>`+libs+`</dict></dict></plist>`)
	write(t, filepath.Join(dir, name, "Contents/MacOS", exe), "bin")
}

// setup builds a fake EFI from OpenCore's own Sample.plist.
func setup(t *testing.T) (*App, string) {
	fx, mp := "testdata/zbook", t.TempDir()
	oc := filepath.Join(mp, "EFI/OC")
	sample, err := os.ReadFile("testdata/Sample.plist")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(oc, "config.plist"), string(sample))
	k := filepath.Join(oc, "Kexts")
	fakeKext(t, k, "Lilu.kext", "as.vit9696.Lilu", "1.6.0", "")
	fakeKext(t, k, "VirtualSMC.kext", "as.vit9696.VirtualSMC", "1.3.0", "as.vit9696.Lilu")
	s, err := openStage(oc, 25, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries(sub(s.Cfg, "UEFI"), "Drivers") {
		write(t, filepath.Join(oc, "Drivers", str(e, "Path")), "efi")
	}
	a := newApp(Runner{fx}, t.TempDir())
	a.TestMP = mp
	return a, oc
}

func levels(f *Facts) map[string]Finding {
	m := map[string]Finding{}
	for _, x := range diagnose(f) {
		m[x.ID] = x
	}
	return m
}

func TestScanAndRules(t *testing.T) {
	f := scan(Runner{"testdata/zbook"})
	m := levels(f)
	for id, want := range map[string]string{"oc": "ok", "last-macos": "info", "dgpu": "warn", "battery": "bad", "backlight": "bad", "audio": "bad",
		"wifi": "bad", "bt": "warn", "ethernet": "warn", "tap": "info", "sleep": "warn", "keyboard": "ok"} {
		if m[id].Level != want {
			t.Errorf("%s = %q, want %q", id, m[id].Level, want)
		}
	}
	if m["audio"].Fix != "audio-26" || !fixes["audio-26"].Test {
		t.Error("macOS 26 without AppleHDA needs the experimental fix, marked as such")
	}
	if len(f.Codecs) != 1 || f.Codecs[0] != 0x10ec0285 {
		t.Errorf("codecs %x", f.Codecs)
	}
	if strings.Join(f.WakeReasons, ",") != "XHC1,EC.LidOpen" {
		t.Errorf("wake %q", f.WakeReasons)
	}
	for _, x := range diagnose(f) {
		if x.Fix != "" && fixes[x.Fix].EFI == nil && fixes[x.Fix].Live == nil {
			t.Errorf("%s points to missing fix %s", x.ID, x.Fix)
		}
	}
}

func TestDesktopRules(t *testing.T) {
	f := scan(Runner{"testdata/ryzen"})
	if f.Laptop || !f.AMD || f.Cores != 8 {
		t.Fatalf("laptop %v amd %v cores %d", f.Laptop, f.AMD, f.Cores)
	}
	m := levels(f)
	for id, want := range map[string]string{"accel": "gpu-spoof", "dgpu": "disable-dgpu", "ethernet": "ethernet-rtl812xlucy", "en0": "en0", "wake": "instant-wake",
		"amd-power": "amd-power", "memory": "memory-warning", "ota": "ota", "sleep": "sleep", "usbx": "usbx"} {
		if m[id].Fix != want {
			t.Errorf("%s offers %q, want %q", id, m[id].Fix, want)
		}
	}
	for _, id := range []string{"battery", "keyboard", "touchpad", "tap", "bright-keys", "camera", "plug"} {
		if m[id].ID != "" {
			t.Errorf("%s makes no sense on an AMD desktop", id)
		}
	}
	if m["bt"].Fix != "" || m["wifi"].Link == "" || m["space"].Level != "warn" || m["audio"].Level != "ok" {
		t.Errorf("%+v\n%+v\n%+v\n%+v", m["bt"], m["wifi"], m["space"], m["audio"])
	}
	paths := map[string]string{}
	for _, p := range f.PCI {
		paths[p.ID()] = p.Path
	}
	if paths["1002:73ef"] != "PciRoot(0x0)/Pci(0x3,0x1)/Pci(0x0,0x0)/Pci(0x0,0x0)" || paths["10ec:8125"] != "PciRoot(0x0)/Pci(0x1,0x2)/Pci(0x0,0x0)/Pci(0x0,0x0)" {
		t.Error(paths)
	}
}

func TestGraphicsAdvice(t *testing.T) {
	for _, c := range []struct {
		dev    PCI
		darwin int
		fix    string
		link   string
	}{
		{PCI{Vendor: 0x8086, Device: 0x9A49, Class: 0x030000}, 25, "xe", "WhateverXe"},
		{PCI{Vendor: 0x8086, Device: 0x0166, Class: 0x030000}, 23, "", "Legacy-Patcher"},
		{PCI{Vendor: 0x10de, Device: 0x1180, Class: 0x030000}, 24, "", "Legacy-Patcher"},
		{PCI{Vendor: 0x10de, Device: 0x2504, Class: 0x030000}, 24, "", "nullmoth"},
		{PCI{Vendor: 0x10de, Device: 0x2504, Class: 0x030000}, 23, "", "GPU-Buyers-Guide"},
		{PCI{Vendor: 0x1002, Device: 0x1681, Class: 0x038000}, 25, "", "Radeonized"},
		{PCI{Vendor: 0x1002, Device: 0x1506, Class: 0x030000}, 25, "", "GPU-Buyers-Guide"},
		{PCI{Vendor: 0x1002, Device: 0x1638, Class: 0x030000}, 24, "", "NootedRed"},
		{PCI{Vendor: 0x1002, Device: 0x73FF, Class: 0x030000}, 24, "navi", ""},
		{PCI{Vendor: 0x8086, Device: 0x3E9B, Class: 0x030000}, 25, "igpu", ""},
	} {
		x := levels(&Facts{Darwin: c.darwin, Major: c.darwin - 9, PCI: []PCI{c.dev}, FreeGB: -1, XCPM: -1})["accel"]
		if x.Fix != c.fix || !strings.Contains(x.Link, c.link) {
			t.Errorf("%s: %+v", c.dev.ID(), x)
		}
	}
}

func TestOlderLaptopRules(t *testing.T) {
	f := scan(Runner{"testdata/latitude"})
	m := levels(f)
	for id, want := range map[string]string{"accel": "igpu", "wifi": "ok", "bt": "bt-broadcom", "card": "card-reader", "trim": "trim", "touchpad": "touchpad-i2c", "ethernet": "ethernet-intelmausi"} {
		if m[id].Fix != want && m[id].Level != want {
			if id == "wifi" && m[id].Fix == "wifi-broadcom" {
				continue
			}
			t.Errorf("%s = %+v, want %q", id, m[id], want)
		}
	}
	if !f.Laptop || m["battery"].Level != "warn" || m["raid"].Level != "warn" || m["tap"].ID != "" || m["camera"].ID != "" {
		t.Errorf("%v %+v %+v", f.Laptop, m["battery"], m["raid"])
	}
}

func TestEveryOfferIsReal(t *testing.T) {
	for id, x := range fixes {
		if (x.EFI == nil) == (x.Live == nil) || x.Title.Ar == "" || x.Title.En == "" {
			t.Errorf("fix %s must have two titles and be exactly one of EFI or Live", id)
		}
	}
	offered := map[string]bool{"update-kexts": true, "repair": true}
	src := ""
	for _, n := range []string{"rules.go", "doctor.go", "auto.go", "troubles.go", "sound.go", "build.go", "ui/common.js"} {
		b, _ := os.ReadFile(n)
		src += string(b)
	}
	var list []struct {
		ID, Area, On, Link string
		T                  T
		S                  []T
		Fix                []string
	}
	if err := json.Unmarshal(symptomJSON, &list); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, x := range list {
		if seen[x.ID] || x.T.Ar == "" || x.T.En == "" || len(x.S) == 0 || !strings.Contains(src, x.Area) || !strings.Contains("all laptop desktop", x.On) {
			t.Errorf("bad symptom %+v", x)
		}
		seen[x.ID] = true
		if x.Link != "" && !strings.HasPrefix(x.Link, "https://") {
			t.Error(x.Link)
		}
		for _, id := range x.Fix {
			offered[id] = true
			if _, ok := fixes[id]; !ok {
				t.Errorf("symptom %s points to missing fix %s", x.ID, id)
			}
		}
	}
	for id := range fixes {
		if !offered[id] && !strings.Contains(src, `"`+id+`"`) && !strings.HasPrefix(id, "ethernet-") {
			t.Errorf("nothing offers %s", id)
		}
	}
	for _, e := range ethernet {
		if _, ok := fixes["ethernet-"+strings.ToLower(e.Kext)]; !ok {
			t.Errorf("no fix for %s", e.Kext)
		}
	}
	for _, m := range []string{"zbook", "ryzen", "latitude"} {
		for _, x := range diagnose(scan(Runner{"testdata/" + m})) {
			if _, ok := fixes[x.Fix]; x.Fix != "" && !ok {
				t.Errorf("%s: %s points to missing fix %s", m, x.ID, x.Fix)
			}
		}
	}
}

func TestIntelGraphicsTable(t *testing.T) {
	for _, c := range []struct {
		dev              uint16
		laptop, headless bool
		darwin           int
		platform, spoof  string
	}{
		{0x3E9B, true, false, 25, "0900A53E", ""}, {0x3E92, false, false, 25, "07009B3E", ""}, {0x3E92, false, true, 25, "0300913E", ""},
		{0x9BC5, false, true, 25, "0300C89B", ""}, {0x9B41, true, false, 25, "00009B3E", "9B3E0000"}, {0x3EA0, true, false, 24, "00009B3E", "9B3E0000"},
		{0x5917, true, false, 24, "0000C087", "16590000"}, {0x5916, true, false, 24, "00001B59", ""}, {0x5912, false, true, 24, "03001259", ""},
		{0x1916, true, false, 21, "00001619", ""}, {0x1916, true, false, 22, "00001659", "16590000"}, {0x191B, true, false, 24, "00001B59", "1B590000"},
		{0x1912, false, false, 24, "00001259", "12590000"}, {0x0416, true, false, 21, "0600260A", "12040000"}, {0x0A2E, true, false, 21, "0500260A", ""},
		{0x1616, true, false, 21, "06002616", ""}, {0x0166, true, false, 20, "04006601", ""}, {0x8A52, true, false, 25, "0000528A", ""},
	} {
		m, err := igpuProps(c.dev, c.laptop, c.headless, c.darwin, 0)
		if err != nil || m["AAPL,ig-platform-id"] != c.platform || m["device-id"] != c.spoof {
			t.Errorf("%04X: %v %v", c.dev, m, err)
		}
		if _, patched := m["framebuffer-patch-enable"]; patched == c.headless {
			t.Errorf("%04X: headless framebuffers must stay unpatched", c.dev)
		}
	}
	for _, c := range []struct {
		dev    uint16
		darwin int
	}{{0x9A49, 25}, {0x3E90, 25}, {0x1616, 22}, {0x0166, 21}} {
		if _, err := igpuProps(c.dev, true, false, c.darwin, 0); err == nil {
			t.Errorf("%04X on Darwin %d must be refused", c.dev, c.darwin)
		}
	}
}

func TestInstantWakeAndGraphicsWrites(t *testing.T) {
	_, oc := setup(t)
	s, _ := openStage(oc, 24, nil)
	s.F = scan(Runner{"testdata/ryzen"})
	fakeKext(t, filepath.Join(oc, "Kexts"), "WhateverGreen.kext", "as.vit9696.WhateverGreen", "1.7.0", "as.vit9696.Lilu")
	for _, id := range []string{"instant-wake", "instant-wake", "gpu-spoof", "disable-dgpu", "en0"} {
		if err := fixes[id].EFI(s, Params{}); err != nil {
			t.Fatal(id, err)
		}
	}
	n := 0
	for _, e := range entries(sub(s.Cfg, "ACPI"), "Patch") {
		if on(e) && string(e["Find"].([]byte)) == "GPRW\x02" && string(e["Replace"].([]byte)) == "XPRW\x02" {
			n++
		}
	}
	dp := sub(s.Cfg, "DeviceProperties", "Add")
	if n != 1 || string(sub(dp, "PciRoot(0x0)/Pci(0x3,0x1)/Pci(0x0,0x0)/Pci(0x0,0x0)")["device-id"].([]byte)) != "\xff\x73\x00\x00" ||
		sub(dp, "PciRoot(0x0)/Pci(0x7,0x0)")["disable-gpu"] == nil || slices.Contains(s.bootArgs(), "-wegnoegpu") {
		t.Error(n, dp, s.bootArgs())
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
}

func TestAudio26Modes(t *testing.T) {
	for _, c := range []struct {
		args   []string
		layout int
		want   string
		alc    bool
	}{{nil, 0, "-shdavd", false}, {[]string{"alcid=11"}, 0, "alcid=11", true}, {[]string{"-shdavd"}, 52, "alcid=52", true}} {
		_, oc := setup(t)
		s, _ := openStage(oc, 25, nil)
		s.setBootArgs(func(string) bool { return true }, c.args...)
		fakeKext(t, filepath.Join(oc, "Kexts"), "SimpleHDA.kext", "x.SimpleHDA", "1.0", "")
		fakeKext(t, filepath.Join(oc, "Kexts"), "AppleALC.kext", "as.vit9696.AppleALC", "1.9", "as.vit9696.Lilu")
		if err := s.enableEntry("AppleALC.kext"); err != nil {
			t.Fatal(err)
		}
		if err := fixes["audio-26"].EFI(s, Params{Codec: 0x10ec0285, Layout: c.layout}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(s.bootArgs(), " "); got != c.want || s.hasKext("AppleALC.kext") != c.alc {
			t.Errorf("%v layout %d: %q, AppleALC %v", c.args, c.layout, got, s.hasKext("AppleALC.kext"))
		}
	}
}

func TestDoctor(t *testing.T) {
	_, oc := setup(t)
	k := filepath.Join(oc, "Kexts")
	for _, n := range []string{"FakeSMC", "SMCBatteryManager", "IntelBluetoothInjector", "itlwm", "AirportItlwm"} {
		fakeKext(t, k, n+".kext", "x."+n, "1.0", "")
	}
	s, _ := openStage(oc, 25, nil)
	s.F = scan(Runner{"testdata/ryzen"})
	for _, n := range []string{"FakeSMC", "SMCBatteryManager", "IntelBluetoothInjector", "itlwm", "AirportItlwm"} {
		if err := s.enableEntry(n + ".kext"); err != nil {
			t.Fatal(err)
		}
	}
	sub(s.Cfg, "Kernel", "Quirks")["XhciPortLimit"] = true
	s.setBootArgs(isArg(), "-radvesa")
	got := map[string]string{}
	for _, x := range diagnoseEFI(s) {
		got[x.ID] = x.Fix
		if _, ok := fixes[x.Fix]; x.Fix != "" && !ok {
			t.Errorf("%s points to missing fix %s", x.ID, x.Fix)
		}
	}
	for id, fix := range map[string]string{"efi-conflicts": "conflicts", "efi-lilu": "update-kexts", "efi-xhci": "xhci-limit", "efi-vesa": "clean-vesa", "efi-serial": "", "efi-scan": "show-disks"} {
		if f, ok := got[id]; !ok || f != fix {
			t.Errorf("%s: %q %v", id, f, ok)
		}
	}
	for _, id := range []string{"conflicts", "xhci-limit", "clean-vesa", "show-disks", "windows-smbios"} {
		if err := fixes[id].EFI(s, Params{}); err != nil {
			t.Fatal(id, err)
		}
	}
	s.repair()
	if len(s.conflicts()) != 0 || !s.hasKext("itlwm.kext") || s.hasKext("AirportItlwm.kext") || s.hasKext("FakeSMC.kext") || !s.hasKext("VirtualSMC.kext") {
		t.Error("conflicts left", s.conflicts())
	}
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
}

func TestSmbiosVersions(t *testing.T) {
	for m, v := range map[string]int{"MacBookPro16,1": 26, "MacBookPro16,3": 15, "MacBookPro15,1": 15, "MacBookPro14,1": 13, "MacBookPro11,1": 11, "MacBookPro11,4": 12,
		"iMac20,2": 26, "iMac19,1": 15, "iMac18,3": 13, "iMac14,2": 10, "iMac14,4": 11, "iMacPro1,1": 15, "MacPro7,1": 26, "MacPro6,1": 12, "Macmini8,1": 15, "MacBookAir8,1": 14, "VMware7,1": 0} {
		if smbiosLast(m) != v {
			t.Errorf("%s = %d, want %d", m, smbiosLast(m), v)
		}
	}
}

func TestUndoQuotes(t *testing.T) {
	macOnly(t)
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	out := filepath.Join(t.TempDir(), "it's a file")
	if err := a.saveUndo("sleep", [][]string{{"/bin/sh", "-c", "echo hi"}, {"touch", out}}, true); err != nil {
		t.Fatal(err)
	}
	if err := a.undo("sleep"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}
}

func TestPanicCause(t *testing.T) {
	for in, want := range map[string]string{
		"panic(cpu 0): Sleep transition timed out ... last started kext: com.zxystd.itlwm loaded kexts: AppleHDA": "sleep",
		"nvme: IONVMeController.cpp Fatal error":               "nvme",
		"nothing known here loaded kexts: as.vit9696.AppleALC": "",
	} {
		if got := panicCause(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestRoundTripSample(t *testing.T) {
	_, oc := setup(t)
	s, _ := openStage(oc, 25, nil)
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	back, _ := openStage(oc, 25, nil)
	if !same(s.Cfg, back.Cfg) {
		t.Fatal("config changed")
	}
}

func TestOfflineApplyAndRestore(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	orig, _ := os.ReadFile(filepath.Join(oc, "config.plist"))
	if err := a.load("disk0s1"); err != nil {
		t.Fatal(err)
	}
	p, err := a.plan([]string{"clean-boot"}, Params{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Blockers) != 0 || p.Files[len(p.Files)-1] != "config.plist" {
		t.Fatalf("%+v", p)
	}
	id, err := a.apply()
	if err != nil {
		t.Fatal(err)
	}
	now, _ := openStage(oc, 25, nil)
	for _, e := range now.kexts() {
		if n := str(e, "BundlePath"); on(e) && n != "Lilu.kext" && n != "VirtualSMC.kext" {
			t.Errorf("%s is enabled but has no files", n)
		}
	}
	if x := now.blockers(); len(x) > 0 || len(now.repairable()) > 0 {
		t.Errorf("result still broken: %v %v", x, now.repairable())
	}
	if _, err := a.restore(id); err == nil {
		t.Error("restore must require opening the partition")
	}
	if err := a.load("disk0s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.restore(id); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(oc, "config.plist")); string(b) != string(orig) {
		t.Error("restore did not bring back the original config")
	}
}

// usbFixture is the ZBook started from a USB drive made on Windows.
func usbFixture(t *testing.T) string {
	fx := filepath.Join(t.TempDir(), "fx")
	if d := os.Getenv("SAVE_FIXTURE"); d != "" {
		fx = d
	}
	if err := os.CopyFS(fx, os.DirFS("testdata/zbook")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(fx, "diskutil-list"))
	i := strings.LastIndex(string(b), "</array>")
	disk := func(n, content, extra string) string {
		return "<dict><key>DeviceIdentifier</key><string>" + n + "</string><key>Partitions</key><array><dict><key>Content</key><string>" + content +
			"</string><key>DeviceIdentifier</key><string>" + n + "s1</string>" + extra + "</dict></array></dict>"
	}
	write(t, filepath.Join(fx, "diskutil-list"), string(b[:i])+
		disk("disk2", "Windows_FAT_32", "<key>VolumeUUID</key><string>AAAA</string><key>VolumeName</key><string>MACUSB</string>")+
		disk("disk3", "Windows_NTFS", "<key>VolumeUUID</key><string>BBBB</string>")+string(b[i:]))
	usb := `<?xml version="1.0"?><plist version="1.0"><dict><key>Internal</key><false/><key>MediaName</key><string>Ultra</string></dict></plist>`
	write(t, filepath.Join(fx, "diskutil-info-disk2"), usb)
	write(t, filepath.Join(fx, "diskutil-info-disk3"), usb)
	write(t, filepath.Join(fx, "nv-boot-path"), `4D1FDA02-38C7-4A6A-9CC6-4BCCA8B30102:boot-path	PciRoot(0x0)/Pci(0x14,0x0)/USB(0x3,0x0)/HD(1,MBR,0x1C2D3E4F,0x800,0x1D34800)/\\EFI\\OC\\OpenCore.efi`)
	return fx
}

func TestMoveToDisk(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	a.Run = Runner{usbFixture(t)}
	l := listEFI(a.Run)
	if len(l) != 2 || l[0].Booted || !l[0].Inside || l[1].Dev != "disk2s1" || !l[1].Booted || l[1].Inside || !strings.Contains(l[1].Disk, "MACUSB") {
		t.Fatalf("%+v", l)
	}
	write(t, filepath.Join(oc, "OpenCore.efi"), "oc")
	write(t, filepath.Join(oc, "../BOOT/BOOTx64.efi"), "launcher")
	write(t, filepath.Join(oc, "../../opencore-2026-01-01-000000.txt"), "old")
	write(t, filepath.Join(oc, "../../opencore-2026-02-01-000000.txt"), "last log")
	to := t.TempDir()
	a.TestTo = to
	write(t, filepath.Join(to, "EFI/Microsoft/Boot/bootmgfw.efi"), "windows")
	write(t, filepath.Join(to, "EFI/BOOT/BOOTx64.efi"), "windows copy")
	write(t, filepath.Join(to, "EFI/BOOT/other.efi"), "other")
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	if err := a.move("disk0s1"); err == nil {
		t.Fatal("moved without opening")
	}
	open := func() {
		if err := a.load("disk2s1"); err != nil {
			t.Fatal(err)
		}
	}
	open()
	if read(filepath.Join(a.work, "base/oc.log")) != "last log" {
		t.Error("log not read")
	}
	if _, err := a.plan([]string{"clean-boot"}, Params{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.apply(); err != nil {
		t.Fatal(err)
	}
	from, _ := os.ReadFile(filepath.Join(oc, "config.plist"))
	open()
	for _, bad := range []string{"disk2s1", "disk3s1", "disk0s2", "../x"} {
		if a.move(bad) == nil {
			t.Error("moved to", bad)
		}
	}
	if err := a.move("disk0s1"); err != nil {
		t.Fatal(err)
	}
	if read(filepath.Join(to, "EFI/Microsoft/Boot/bootmgfw.efi")) != "windows" || read(filepath.Join(to, "EFI/BOOT/other.efi")) != "other" {
		t.Error("touched other files")
	}
	if read(filepath.Join(to, "EFI/BOOT/BOOTx64.efi")) != "launcher" || read(filepath.Join(to, "EFI/OC/OpenCore.efi")) != "oc" {
		t.Error("OpenCore not in place")
	}
	c, err := readPlist(filepath.Join(to, "EFI/OC/config.plist"))
	if err != nil || str(sub(c, "Misc", "Boot"), "LauncherOption") != "Full" {
		t.Error("not registered in the BIOS", err)
	}
	if read(filepath.Join(oc, "config.plist")) != string(from) {
		t.Error("the USB drive changed")
	}
	saved, _ := filepath.Glob(filepath.Join(a.Data, "backups/*/EFI/BOOT/BOOTx64.efi"))
	if len(saved) != 2 || read(saved[1]) != "windows copy" { // the first is from apply
		t.Error("the old launcher was not kept", saved)
	}
	n := len(a.backups())

	// Again, over the OpenCore that is there now, with a swap that fails.
	write(t, filepath.Join(to, "EFI/OC/mine.txt"), "mine")
	bin := t.TempDir()
	write(t, filepath.Join(bin, "mv"), "#!/bin/bash\ncase \"$1\" in *BOOTx64.efi.hfnew) exit 1;; esac\nexec /bin/mv \"$@\"\n")
	os.Chmod(filepath.Join(bin, "mv"), 0o755)
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+":"+path)
	open()
	if err := a.move("disk0s1"); err == nil || !strings.Contains(err.Error(), "ROLLED BACK") {
		t.Fatal(err)
	}
	if read(filepath.Join(to, "EFI/OC/mine.txt")) != "mine" || read(filepath.Join(to, "EFI/BOOT/BOOTx64.efi")) != "launcher" {
		t.Error("not rolled back")
	}
	t.Setenv("PATH", path)
	if err := a.move("disk0s1"); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(to, "EFI/OC/mine.txt")) || len(a.backups()) != n+2 {
		t.Error("the older OpenCore was not backed up", len(a.backups()), n)
	}
	left, _ := filepath.Glob(filepath.Join(to, "EFI/*/*.hf*"))
	more, _ := filepath.Glob(filepath.Join(to, "EFI/*.hf*"))
	if len(left)+len(more) != 0 {
		t.Error("left behind", left, more)
	}
}

func TestApplyRefusesChangedEFI(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	a.load("disk0s1")
	if _, err := a.plan([]string{"clean-boot"}, Params{}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(oc, "config.plist"), "someone else's edit")
	if _, err := a.apply(); err == nil || !strings.Contains(err.Error(), "changed-since-scan") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(oc, "config.plist")); string(b) != "someone else's edit" {
		t.Error("overwrote an outside edit")
	}
}

func TestApplyRollsBack(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	a.load("disk0s1")
	if _, err := a.plan([]string{"backlight-test"}, Params{}, nil); err == nil {
		t.Fatal("unknown fix accepted")
	}
	if _, err := a.plan([]string{"clean-boot"}, Params{}, nil); err != nil {
		t.Fatal(err)
	}
	// A swap that fails on its second item: a fake mv refuses config.plist.
	bin := t.TempDir()
	write(t, filepath.Join(bin, "mv"), "#!/bin/bash\ncase \"$1\" in *config.plist.hfnew) exit 1;; esac\nexec /bin/mv \"$@\"\n")
	os.Chmod(filepath.Join(bin, "mv"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	a.stage.addSSDT("SSDT-PNLF.aml", pnlfAML)
	a.stage.save()
	orig, _ := os.ReadFile(filepath.Join(oc, "config.plist"))
	if _, err := a.apply(); err == nil || !strings.Contains(err.Error(), "ROLLED BACK") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(oc, "config.plist")); string(b) != string(orig) {
		t.Error("config not rolled back")
	}
	left, _ := filepath.Glob(filepath.Join(oc, "ACPI", "*"))
	if len(left) != 0 {
		t.Errorf("left behind %v", left)
	}
}

func TestDependencyOrder(t *testing.T) {
	_, oc := setup(t)
	s, _ := openStage(oc, 25, nil)
	l, _ := kextEntry(oc, "Lilu.kext")
	v, _ := kextEntry(oc, "VirtualSMC.kext")
	dup, _ := kextEntry(oc, "Lilu.kext")
	setEntries(sub(s.Cfg, "Kernel"), "Add", []dict{v, l, dup})
	s.repair()
	k := s.kexts()
	if str(k[0], "BundlePath") != "Lilu.kext" || !on(k[0]) || str(k[1], "BundlePath") != "VirtualSMC.kext" || on(k[2]) {
		t.Errorf("%v", k)
	}
}

func TestPmPlan(t *testing.T) {
	undo, set := pmPlan("Battery Power:\n hibernatemode        3\n powernap             0\nAC Power:\n hibernatemode        3\n womp                 1\n")
	if strings.Join(set, " ") != "/usr/bin/pmset -a hibernatemode 0 womp 0" || len(undo) != 3 || strings.Join(undo[2], " ") != "/usr/bin/pmset -c womp 1" {
		t.Error(undo, set)
	}
}

// The USB guide tells people to drop UTBMap.kext into the folder and choose
// this fix; the real map must then replace the stand-in.
func TestRegisterOwnKexts(t *testing.T) {
	_, oc := setup(t)
	k := filepath.Join(oc, "Kexts")
	fakeKext(t, k, "UTBDefault.kext", "com.dhinakg.USBToolBox.default", "1", "")
	s, err := openStage(oc, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	fix := fixes["add-local"].EFI
	if err := fix(s, Params{}); err != nil || !s.hasKext("UTBDefault.kext") {
		t.Fatal(err)
	}
	if fix(s, Params{}) == nil {
		t.Error("nothing left to add, yet no message")
	}
	write(t, filepath.Join(k, "UTBMap.kext/Contents/Info.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>map</string></dict></plist>`)
	if err := fix(s, Params{}); err != nil || !s.hasKext("UTBMap.kext") || s.hasKext("UTBDefault.kext") {
		t.Error("the port map did not take over", err)
	}
	s.repair()
	if b := s.blockers(); len(b) > 0 || s.save() != nil {
		t.Error(b)
	}
	write(t, filepath.Join(k, "Broken.kext/Contents/Info.plist"), "not a plist")
	if fix(s, Params{}) == nil {
		t.Error("a damaged kext was registered")
	}
}

// Uses the network: real downloads, real kexts, every EFI fix on its own.
// KEEP_CONFIG saves each result so that ocvalidate can check it.
func TestAllFixesOnline(t *testing.T) {
	if os.Getenv("ONLINE") == "" {
		t.Skip("set ONLINE=1")
	}
	_, clean := setup(t)
	store := &Store{Dir: t.TempDir()}
	var facts []*Facts
	for _, m := range []string{"zbook", "ryzen", "latitude"} {
		facts = append(facts, scan(Runner{"testdata/" + m}))
	}
	for _, m := range machines { // Xe graphics
		if v, _ := version("15"); m.id == "x1c11" {
			facts = append(facts, m.pc().facts(v))
		}
	}
	facts = append(facts, dellFirmware())
	for id, f := range fixes {
		if f.EFI == nil || id == "know" { // TestNewSolutionArrives covers that one
			continue
		}
		done := false
		var last error
		for _, x := range facts {
			oc := t.TempDir()
			if err := os.CopyFS(oc, os.DirFS(clean)); err != nil {
				t.Fatal(err)
			}
			s, err := openStage(oc, x.Darwin, store)
			if err != nil {
				t.Fatal(err)
			}
			s.F = x
			if id == "add-local" { // needs a kext the user put there by hand
				fakeKext(t, filepath.Join(oc, "Kexts"), "Mine.kext", "me.mine", "1", "as.vit9696.Lilu")
			}
			if last = f.EFI(s, Params{Codec: 0x10ec0285, Layout: 52}); last != nil {
				if _, ok := last.(tErr); !ok {
					t.Errorf("%s: %v", id, last)
				}
				continue
			}
			done = true
			s.repair()
			if err := s.save(); err != nil {
				t.Errorf("%s: %v", id, err)
			}
			if len(s.repairable()) > 0 || len(s.blockers()) > 0 || len(s.conflicts()) > 0 {
				t.Error(id, s.repairable(), s.blockers(), s.conflicts())
			}
			if out := os.Getenv("KEEP_CONFIG"); out != "" {
				b, _ := os.ReadFile(filepath.Join(oc, "config.plist"))
				write(t, filepath.Join(out, fmt.Sprintf("%s-%d.plist", id, x.Darwin)), string(b))
			}
			for _, e := range s.kexts() {
				if on(e) {
					if _, err := os.Stat(filepath.Join(oc, "Kexts", str(e, "BundlePath"), "Contents/Info.plist")); err != nil {
						t.Errorf("%s: %v", id, err)
					}
				}
			}
		}
		if !done {
			t.Errorf("%s worked on no test machine: %v", id, last)
		}
	}
	for k := range catalog {
		if err := store.Fetch(k, t.TempDir()); err != nil {
			t.Error(err)
		}
	}
}
