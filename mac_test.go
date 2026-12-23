package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"howett.net/plist"
)

// The test binary also plays the app's administrator half and the macOS
// tools, which work on disks described in a file.
func TestMain(m *testing.M) {
	if len(os.Args) > 4 && os.Args[1] == "-root" {
		rootMain(os.Args[2], os.Args[4])
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "-fake" {
		os.Exit(fakeTool(os.Args[2], os.Args[3], os.Args[4:]))
	}
	code := m.Run()
	if left := unheard(); len(left) > 0 {
		fmt.Printf("%d texts are not in lang/en.txt:\n%s\n", len(left), strings.Join(left, "\n"))
		code = 1
	}
	os.Exit(code)
}

type fakePart struct {
	Dev, Type, Name, UUID, Mount string
	Off, Size                    int64
}

type fakeDisk struct {
	Dev, Bus, Media string
	Size            int64
	Internal        bool
	Parts           []fakePart
}

type fakeState struct {
	Disks      []fakeDisk
	Container  string // of the running macOS
	Store      string // its partition
	Stores     []string
	Group      string
	Free       int64
	OldDelete  bool // deleteContainer leaves an HFS+ partition behind
	Renumber   bool // partitions get new numbers after every change
	FailResize bool
	Intruder   bool // the first deletion makes another partition change
	Log        []string
}

func fakeTool(dir, name string, args []string) int {
	file := filepath.Join(dir, "disk.json")
	var s fakeState
	b, _ := os.ReadFile(file)
	if err := json.Unmarshal(b, &s); err != nil {
		panic(err)
	}
	save := func() {
		s.Log = append(s.Log, name+" "+strings.Join(args, " "))
		b, _ := json.MarshalIndent(s, "", " ")
		os.WriteFile(file, b, 0o600)
	}
	out := func(v any) {
		b, _ := plist.Marshal(v, plist.XMLFormat)
		os.Stdout.Write(b)
	}
	find := func(dev string) (*fakeDisk, int) {
		for i := range s.Disks {
			for j := range s.Disks[i].Parts {
				if s.Disks[i].Parts[j].Dev == dev {
					return &s.Disks[i], j
				}
			}
		}
		return nil, -1
	}
	fail := func(m string) int { fmt.Fprintln(os.Stderr, m); return 1 }
	switch name {
	case "bless", "codesign":
		save()
		return 0
	case "softwareupdate":
		b, _ := os.ReadFile(filepath.Join(dir, "softwareupdate"))
		if args[0] == "--fetch-full-installer" {
			save()
			for i := 0; i <= 100; i += 20 {
				fmt.Printf("\rInstalling: %d.0%%", i)
			}
			p := filepath.Join(dir, "root/Applications/Install macOS "+map[bool]string{true: "Monterey", false: "Tahoe"}[strings.HasPrefix(args[2], "12")]+".app/Contents/Resources")
			os.MkdirAll(p, 0o755)
			os.WriteFile(filepath.Join(p, "createinstallmedia"), nil, 0o755)
			return 0
		}
		os.Stdout.Write(b)
		return 0
	case "createinstallmedia":
		save()
		fmt.Print("Erasing disk: 0%... 10%... 100%\nCopying essential files...\nCopying the macOS RecoveryOS...\nInstall media now available\n")
		return 0
	case "diskutil":
	default:
		return fail("no such tool")
	}
	switch args[0] {
	case "list":
		var l []dict
		var other []dict
		for _, d := range s.Disks {
			if len(args) > 2 && args[2] == "external" && d.Internal {
				continue
			}
			var ps []dict
			for _, p := range d.Parts {
				x := dict{"Content": p.Type, "DeviceIdentifier": p.Dev, "DiskUUID": p.UUID, "Size": p.Size}
				if p.Name != "" {
					x["VolumeName"] = p.Name
				}
				if p.Mount != "" {
					x["MountPoint"] = p.Mount
				}
				ps = append(ps, x)
			}
			l = append(l, dict{"DeviceIdentifier": d.Dev, "Size": d.Size, "Content": "GUID_partition_scheme", "Partitions": ps})
			if d.Internal {
				var st []dict
				for _, x := range append([]string{s.Store}, s.Stores...) {
					st = append(st, dict{"DeviceIdentifier": x})
				}
				other = append(other, dict{"DeviceIdentifier": s.Container, "Size": d.Size, "Content": "EF57347C-0000-11AA-AA11-0030654", "Partitions": []dict{}, "APFSPhysicalStores": st, "APFSVolumes": []dict{}})
			}
		}
		out(dict{"AllDisksAndPartitions": append(l, other...)})
		return 0
	case "info":
		what := args[2]
		if what == "/" {
			out(dict{"APFSContainerReference": s.Container, "APFSContainerFree": s.Free, "APFSVolumeGroupID": s.Group, "DeviceIdentifier": s.Container + "s1", "Internal": true})
			return 0
		}
		for _, d := range s.Disks {
			if d.Dev == what {
				out(dict{"DeviceIdentifier": d.Dev, "MediaName": d.Media, "BusProtocol": d.Bus, "VirtualOrPhysical": "Physical", "Internal": d.Internal, "WholeDisk": true, "WritableMedia": true, "Size": d.Size})
				return 0
			}
		}
		if d, i := find(what); d != nil {
			p := d.Parts[i]
			out(dict{"DeviceIdentifier": p.Dev, "DiskUUID": p.UUID, "Content": p.Type, "PartitionMapPartitionOffset": p.Off, "Size": p.Size})
			return 0
		}
		return fail("Could not find disk: " + what)
	}
	defer save()
	drop := func(d *fakeDisk, i int) {
		d.Parts = slices.Delete(d.Parts, i, i+1)
		if s.Renumber {
			for j := range d.Parts {
				old := d.Parts[j].Dev
				d.Parts[j].Dev = fmt.Sprintf("%ss%d", d.Dev, j+1)
				if old == s.Store {
					s.Store = "!" + d.Parts[j].Dev
				}
			}
			s.Store = strings.TrimPrefix(s.Store, "!")
		}
		if s.Intruder {
			for j := range d.Parts {
				if linuxType(d.Parts[j].Type) {
					d.Parts[j].Size += 4096
				}
			}
		}
	}
	switch args[0] {
	case "eraseVolume":
		d, i := find(args[3])
		if d == nil || args[1] != "free" {
			return fail("bad arguments")
		}
		if t := d.Parts[i].Type; args[3] == s.Store || t == "Apple_APFS" || t == "Apple_APFS_ISC" || t == "Apple_APFS_Recovery" {
			panic("tried to erase " + t)
		}
		drop(d, i)
	case "apfs":
		d, i := find(args[2])
		switch {
		case args[1] == "deleteContainer" && d != nil && d.Parts[i].Type == "Apple_APFS" && args[2] != s.Store:
			if s.OldDelete {
				d.Parts[i].Type, d.Parts[i].Name = "Apple_HFS", "Untitled"
				return 0
			}
			drop(d, i)
		case args[1] == "resizeContainer" && args[2] == s.Store && args[3] == "0":
			if s.FailResize {
				return fail("Error: -69716: Storage system verify or repair failed")
			}
			end := d.Size
			if i+1 < len(d.Parts) {
				end = d.Parts[i+1].Off
			}
			s.Free += end - d.Parts[i].Off - d.Parts[i].Size
			d.Parts[i].Size = end - d.Parts[i].Off
		default:
			panic("diskutil " + strings.Join(args, " "))
		}
	case "mount":
		d, i := find(args[len(args)-1])
		if d == nil {
			return fail("no such partition")
		}
		at := args[slices.Index(args, "-mountPoint")+1]
		if es, _ := os.ReadDir(at); len(es) > 0 {
			return fail("not empty")
		}
		os.Remove(at)
		if err := os.Symlink(filepath.Join(dir, "esp-"+d.Parts[i].UUID), at); err != nil {
			return fail(err.Error())
		}
		d.Parts[i].Mount = at
	case "unmount":
		if d, i := find(args[len(args)-1]); d != nil {
			at := d.Parts[i].Mount
			os.Remove(at)
			os.Mkdir(at, 0o700)
			d.Parts[i].Mount = ""
		}
	case "unmountDisk", "eject", "eraseDisk":
	default:
		panic("diskutil " + strings.Join(args, " "))
	}
	return 0
}

const g = int64(1e9)

// fakeMac makes a fixture with changeable disks and an app on top of it.
func fakeMac(t *testing.T, s fakeState, files map[string]string) (*App, string) {
	t.Helper()
	macOnly(t)
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "bin"), 0o755)
	self, _ := os.Executable()
	for _, n := range []string{"diskutil", "bless", "codesign", "softwareupdate", "createinstallmedia"} {
		os.WriteFile(filepath.Join(dir, "bin", n), fmt.Appendf(nil, "#!/bin/sh\nexec '%s' -fake '%s' %s \"$@\"\n", self, dir, n), 0o755)
	}
	at := map[string]int64{}
	for i := range s.Disks {
		d := &s.Disks[i]
		off := int64(24576)
		for j := range d.Parts {
			p := &d.Parts[j]
			if p.Type == "free" {
				off += p.Size
				continue
			}
			p.Off, p.UUID = off, fmt.Sprintf("%08X-0000-4000-8000-%012X", i, j)
			if p.Dev == "" {
				p.Dev = fmt.Sprintf("%ss%d", d.Dev, j+1)
			}
			off += p.Size
			at[p.Dev] = off
		}
		d.Parts = slices.DeleteFunc(d.Parts, func(p fakePart) bool { return p.Type == "free" })
	}
	b, _ := json.Marshal(s)
	os.WriteFile(filepath.Join(dir, "disk.json"), b, 0o600)
	for n, x := range files {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(x), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return &App{Run: Runner{dir}, Data: t.TempDir(), job: &Job{}}, dir
}

func diskNow(t *testing.T, dir string) (s fakeState) {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "disk.json"))
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return
}

func types(s fakeState) (out []string) {
	for _, p := range s.Disks[0].Parts {
		out = append(out, p.Type)
	}
	return
}

// wait returns the end of the running job.
func waitJob(t *testing.T, a *App) JobView {
	t.Helper()
	for range 600 {
		if v := a.job.View(); !v.Running {
			return v
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the job does not end")
	return JobView{}
}

func apfs(size int64) fakePart { return fakePart{Type: "Apple_APFS", Size: size} }

func m1(s ...fakePart) fakeState {
	parts := append([]fakePart{{Type: "Apple_APFS_ISC", Size: 524 * 1e6}, apfs(300 * g)}, s...)
	parts = append(parts, fakePart{Type: "Apple_APFS_Recovery", Size: 5400 * 1e6})
	total := int64(0)
	for _, p := range parts {
		total += p.Size
	}
	return fakeState{Disks: []fakeDisk{{Dev: "disk0", Internal: true, Media: "APPLE SSD", Bus: "Apple Fabric", Size: total + 1e6, Parts: parts}},
		Container: "disk3", Store: "disk0s2", Group: "AAAAAAAA-1111-4111-8111-AAAAAAAAAAAA", Free: 120 * g}
}

var asahiParts = []fakePart{apfs(2500 * 1e6), {Type: "EFI", Name: "EFI - FEDOR", Size: 524 * 1e6}, {Type: "Linux Filesystem", Size: 1100 * 1e6}, {Type: "Linux Filesystem", Size: 120 * g}}

const bootMac = "boot-volume\tEF57347C-0000-AA11-AA11-00306543ECAC:BBBBBBBB-0000-4000-8000-000000000000:AAAAAAAA-1111-4111-8111-AAAAAAAAAAAA\n"

func armFiles(chip string) map[string]string {
	return map[string]string{"arm": "1\n", "cpu": "Apple " + chip + "\n", "model": "Mac15,6\n", "sw_vers": "26.4\n", "memsize": "19327352832\n",
		"hardware": `{"SPHardwareDataType":[{"machine_name":"MacBook Pro","chip_type":"Apple ` + chip + `"}]}`, "nv-boot-volume": bootMac,
		"batt": "Now drawing from 'AC Power'\n",
		"softwareupdate": `Finding available software
Software Update found the following full installers:
* Title: macOS Golden Gate, Version: 27.3, Size: 17000000KiB, Build: 27D100, Deferred: NO
* Title: macOS Tahoe, Version: 26.7, Size: 16000000KiB, Build: 25H100, Deferred: NO
* Title: macOS Golden Gate, Version: 27.2, Size: 17000000KiB, Build: 27C100, Deferred: NO
`}
}

func intelFiles(model, board string, t2 bool) map[string]string {
	dsdt := append([]byte("DSDT\x00\x00\x00\x00\x03\x00APPLE MacBookP"), make([]byte, 64)...)
	x := func(v any) string { b, _ := plist.Marshal(v, plist.XMLFormat); return string(b) }
	f := map[string]string{"cpu": "Intel(R) Core(TM) i7-9750H CPU @ 2.60GHz\n", "model": model + "\n", "sw_vers": "15.7\n", "memsize": "17179869184\n", "batt": "Now drawing from 'AC Power'\n",
		"tables": x([]dict{{"ACPI Tables": dict{"DSDT": dsdt}}}), "platform": x([]dict{{"board-id": append([]byte(board), 0)}}),
		"hardware": `{"SPHardwareDataType":[{"machine_name":"MacBook Pro"}]}`, "paths": "/System/Applications/Utilities/Boot Camp Assistant.app\n",
		"softwareupdate": "* Title: macOS Golden Gate, Version: 27.3, Size: 17000000KiB, Build: 27D100, Deferred: NO\n* Title: macOS Tahoe, Version: 26.7, Size: 16000000KiB, Build: 25H100, Deferred: NO\n"}
	if t2 {
		f["pci"] = x([]dict{{"vendor-id": []byte{0x6b, 0x10, 0, 0}, "device-id": []byte{1, 0x18, 0, 0}, "class-code": []byte{0, 0, 8, 0}}})
	}
	return f
}

func intel(s ...fakePart) fakeState {
	parts := append([]fakePart{{Type: "EFI", Name: "EFI", Size: 314 * 1e6}, apfs(300 * g)}, s...)
	total := int64(0)
	for _, p := range parts {
		total += p.Size
	}
	return fakeState{Disks: []fakeDisk{{Dev: "disk0", Internal: true, Media: "APPLE SSD", Bus: "PCI-Express", Size: total + 1e6, Parts: parts}}, Container: "disk1", Store: "disk0s2", Group: "AAAAAAAA-1111-4111-8111-AAAAAAAAAAAA", Free: 120 * g}
}

func TestWhoIsIt(t *testing.T) {
	for _, x := range []struct {
		files              map[string]string
		kind, chip, latest string
		real               bool
	}{
		{armFiles("M3 Pro"), "arm", "M3 Pro", "27", true},
		{armFiles("M1"), "arm", "M1", "27", true},
		{intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true), "t2", "", "26", true},
		{intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false), "intel", "", "12", true},
	} {
		a, _ := fakeMac(t, m1(), x.files)
		m, err := a.who()
		if err != nil || m.Real != x.real || m.Kind != x.kind || m.Chip != x.chip || m.last().ID != x.latest || m.Name != "MacBook Pro" || !m.Laptop {
			t.Errorf("%+v %v latest %s", m, err, m.last().ID)
		}
	}
	// The scans of Hackintoshes in testdata must never pass for the real thing.
	es, _ := filepath.Glob("testdata/*/cpu")
	if len(es) == 0 {
		t.Fatal("no scans")
	}
	for _, e := range es {
		a := &App{Run: Runner{filepath.Dir(e)}}
		if m, _ := a.who(); m.Real {
			t.Error(e, "is taken for a real Mac")
		}
	}
	vm := armFiles("M3")
	vm["vmm"] = "1\n"
	if a, _ := fakeMac(t, m1(), vm); a != nil {
		if m, _ := a.who(); m.Real {
			t.Error("a virtual machine is not a Mac to repartition")
		}
	}
}

func erase(t *testing.T, a *App) JobView {
	t.Helper()
	v, err := a.macView()
	if err != nil || v.Linux == nil {
		t.Fatal(err, v)
	}
	if err := a.startErase(v.Linux.ids(), false); err != nil {
		t.Fatal(err)
	}
	return waitJob(t, a)
}

func TestRemoveAsahi(t *testing.T) {
	for _, x := range []struct{ renumber, old bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		s := m1(asahiParts...)
		s.Renumber, s.OldDelete = x.renumber, x.old
		a, dir := fakeMac(t, s, armFiles("M1"))
		v, _ := a.macView()
		if len(v.Linux.Delete) != 4 || v.Linux.Apart || v.Linux.Shared != nil || v.Startup {
			t.Fatalf("%+v %v", v.Linux, v.Startup)
		}
		r := erase(t, a)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		now := diskNow(t, dir)
		if !slices.Equal(types(now), []string{"Apple_APFS_ISC", "Apple_APFS", "Apple_APFS_Recovery"}) {
			t.Error(types(now))
		}
		if grew := now.Disks[0].Parts[1].Size - 300*g; grew != 124124*1e6 || r.Result.(map[string]any)["grew"] != float64(grew) {
			t.Error("grew", grew, r.Result)
		}
	}
}

// What a half-finished install or removal leaves behind can go as well.
func TestRemoveLeftovers(t *testing.T) {
	for _, parts := range [][]fakePart{asahiParts[:2], asahiParts[1:2], asahiParts[3:]} {
		a, dir := fakeMac(t, m1(parts...), armFiles("M2"))
		if r := erase(t, a); r.Error != nil || len(diskNow(t, dir).Disks[0].Parts) != 3 {
			t.Error(r.Error, types(diskNow(t, dir)))
		}
	}
}

func TestRemoveLinuxOnlyAsShown(t *testing.T) {
	// Linux is still what starts by default.
	f := armFiles("M1")
	f["nv-boot-volume"] = strings.ReplaceAll(bootMac, "AAAAAAAA-1111", "CCCCCCCC-1111")
	a, dir := fakeMac(t, m1(asahiParts...), f)
	v, _ := a.macView()
	if err := a.startErase(v.Linux.ids(), false); !v.Startup || err == nil || !strings.Contains(err.Error(), "startup") {
		t.Error(v.Startup, err)
	}
	// No charger.
	f = armFiles("M1")
	f["batt"] = "Now drawing from 'Battery Power'\n"
	a, _ = fakeMac(t, m1(asahiParts...), f)
	if err := a.startErase(v.Linux.ids(), false); err != errBattery {
		t.Error(err)
	}
	// Something else than the page showed.
	a, dir = fakeMac(t, m1(asahiParts...), armFiles("M1"))
	if err := a.startErase(v.Linux.ids()[1:], false); err == nil {
		t.Error("an incomplete list went through")
	}
	if n := len(diskNow(t, dir).Log); n != 0 {
		t.Error("something ran", diskNow(t, dir).Log)
	}
	// The disk changes while it works: stop, and macOS is as it was.
	s := m1(asahiParts...)
	s.Intruder = true
	a, dir = fakeMac(t, s, armFiles("M1"))
	r := erase(t, a)
	now := diskNow(t, dir)
	if r.Error == nil || !strings.Contains(r.Error.En, "Stopped") || now.Disks[0].Parts[1].Size != 300*g || len(now.Disks[0].Parts) != 6 {
		t.Error(r.Error, types(now))
	}
	// Growing fails: Linux is gone, and the reason is told.
	s = m1(asahiParts...)
	s.FailResize = true
	a, dir = fakeMac(t, s, armFiles("M1"))
	r = erase(t, a)
	if r.Error != nil || len(r.Result.(map[string]any)["notes"].([]any)) != 1 {
		t.Error(r)
	}
	v, _ = a.macView()
	if v.Linux != nil || v.Gap < 124*g {
		t.Error("the free space should be offered", v.Gap)
	}
	now = diskNow(t, dir)
	now.FailResize = false
	b, _ := json.Marshal(now)
	os.WriteFile(filepath.Join(dir, "disk.json"), b, 0o600)
	if err := a.startErase(nil, true); err != nil {
		t.Fatal(err)
	}
	if r = waitJob(t, a); r.Error != nil || r.Result.(map[string]any)["grew"] != float64(124124*1e6) {
		t.Error(r.Error, r.Result)
	}
	if err := a.startErase(nil, true); err == nil {
		t.Error("nothing left to join")
	}
}

func TestWhatIsNotLinux(t *testing.T) {
	for n, s := range map[string]fakeState{
		"plain":       m1(),
		"another os":  m1(apfs(2500*1e6), fakePart{Type: "EFI", Size: 524 * 1e6}, fakePart{Type: "824CC7A0-36A8-11E3-890A-952519AD3F61", Size: 60 * g}),
		"second mac":  m1(apfs(80 * g)),
		"small mac":   m1(apfs(2500 * 1e6)), // no EFI behind it
		"data":        intel(fakePart{Type: "Microsoft Basic Data", Name: "Files", Size: 90 * g}),
		"windows":     intel(fakePart{Type: "Microsoft Basic Data", Name: "BOOTCAMP", Size: 90 * g}, fakePart{Type: "Windows Recovery", Size: 6e8}),
		"exfat":       intel(fakePart{Type: "Microsoft Basic Data", Name: "LINUX", Size: 40 * g}),
		"other apple": intel(fakePart{Type: "Apple_HFS", Name: "Old", Size: 40 * g}),
	} {
		arm := s.Container == "disk3"
		a, _ := fakeMac(t, s, map[string]string{"arm": map[bool]string{true: "1", false: "0"}[arm]})
		l, err := readLayout(a.Run, arm)
		if err != nil {
			t.Fatal(n, err)
		}
		if w, err := l.linux(arm); err == nil {
			t.Error(n, "would delete", w.Delete)
		}
		if l.has("windows") != (n == "windows") {
			t.Error(n, "windows", l.has("windows"))
		}
	}
	// A Fusion Drive and an unreadable list are left alone.
	s := intel(fakePart{Type: "Linux Filesystem", Size: 40 * g})
	s.Stores = []string{"disk1s2"}
	a, _ := fakeMac(t, s, nil)
	if _, err := readLayout(a.Run, false); err == nil {
		t.Error("a Fusion Drive went through")
	}
	if _, err := readLayout(Runner{t.TempDir()}, false); err == nil {
		t.Error("nothing went through")
	}
}

func TestRemoveLinuxIntel(t *testing.T) {
	linux := []fakePart{{Type: "Linux Filesystem", Size: 60 * g}, {Type: "0657FD6D-A4AB-43C4-84E5-0933C84B4F4F", Size: 8 * g}}
	win := fakePart{Type: "Microsoft Basic Data", Name: "BOOTCAMP", Size: 90 * g}
	esp := "esp-00000000-0000-4000-8000-000000000000/"
	grub, ms := "\x00GRUB  shim", "the windows boot manager"
	a, dir := fakeMac(t, intel(append(slices.Clone(linux), win)...), intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true))
	put := func(n, x string) {
		p := filepath.Join(dir, esp, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(x), 0o644)
	}
	put("EFI/APPLE/FIRMWARE/x.fd", "apple")
	put("EFI/ubuntu/grubx64.efi", grub)
	put("EFI/BOOT/BOOTX64.EFI", grub)
	put("EFI/BOOT/fbx64.efi", "fb")
	put("EFI/Microsoft/Boot/bootmgfw.efi", ms)
	v, _ := a.macView()
	if v.Kind != "t2" || v.Linux.Apart || v.Linux.Shared == nil || !v.WinHere {
		t.Fatalf("%+v", v.Linux)
	}
	if r := erase(t, a); r.Error != nil || len(r.Result.(map[string]any)["notes"].([]any)) != 0 || r.Result.(map[string]any)["grew"] != float64(68*g) {
		t.Fatal(r.Error, r.Result)
	}
	now := diskNow(t, dir)
	if !slices.Equal(types(now), []string{"EFI", "Apple_APFS", "Microsoft Basic Data"}) || !strings.HasPrefix(now.Log[0], "bless --mount / --setBoot") {
		t.Error(types(now), now.Log)
	}
	for n, want := range map[string]string{"EFI/APPLE/FIRMWARE/x.fd": "apple", "EFI/BOOT/bootx64.efi": ms, "EFI/Microsoft/Boot/bootmgfw.efi": ms, "EFI/ubuntu/grubx64.efi": "", "EFI/BOOT/fbx64.efi": ""} {
		if b, _ := os.ReadFile(filepath.Join(dir, esp, n)); string(b) != want {
			t.Errorf("%s = %q", n, b)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(a.Data, "linux-boot-*", "ubuntu", "grubx64.efi")); len(l) != 1 {
		t.Error("no copy of the Linux boot files")
	}

	// Windows in between: the space cannot reach macOS, and Windows stays.
	a, dir = fakeMac(t, intel(append([]fakePart{win}, linux...)...), intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false))
	os.MkdirAll(filepath.Join(dir, esp, "EFI/APPLE"), 0o755)
	if v, _ = a.macView(); !v.Linux.Apart {
		t.Error("not told that the space stays apart")
	}
	if r := erase(t, a); r.Error != nil || r.Result.(map[string]any)["grew"] != float64(0) {
		t.Error(r.Error, r.Result)
	}
	if now := diskNow(t, dir); !slices.Equal(types(now), []string{"EFI", "Apple_APFS", "Microsoft Basic Data"}) || now.Disks[0].Parts[1].Size != 300*g {
		t.Error(types(now))
	}

	// A second EFI partition goes only when nothing but Linux is on it.
	for boot, gone := range map[string]bool{"EFI/ubuntu/grubx64.efi": true, "EFI/OC/OpenCore.efi": false} {
		a, dir = fakeMac(t, intel(append([]fakePart{{Type: "EFI", Size: 5e8}}, linux...)...), intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false))
		os.MkdirAll(filepath.Join(dir, esp, "EFI/APPLE"), 0o755)
		p := filepath.Join(dir, "esp-00000000-0000-4000-8000-000000000002", boot)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(grub), 0o644)
		r := erase(t, a)
		if r.Error != nil || (len(types(diskNow(t, dir))) == 2) != gone {
			t.Error(boot, r.Error, types(diskNow(t, dir)))
		}
	}
}

func usb(size int64, name string) fakeDisk {
	return fakeDisk{Dev: "disk4", Bus: "USB", Media: name, Size: size, Parts: []fakePart{{Type: "Microsoft Basic Data", Name: "PHOTOS", Size: size - 1e6}}}
}

func TestLinuxUSB(t *testing.T) {
	iso := bytes.Repeat([]byte("ubuntu for a mac"), 700_001) // not a whole number of blocks
	sum := sha256.Sum256(iso)
	third := len(iso) / 3
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Range"))
		part := func(b []byte) { http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(b)) }
		switch r.URL.Path {
		case "/26.04/SHA256SUMS":
			fmt.Fprintf(w, "%064x *ubuntu-26.04-desktop-amd64.iso\n%x *ubuntu-26.04.1-desktop-amd64.iso\n%064x *ubuntu-26.04.1-live-server-amd64.iso\n", 1, sum, 2)
		case "/26.04/ubuntu-26.04.1-desktop-amd64.iso":
			part(iso)
		case "/meta":
			u := "http://" + r.Host + "/t2/"
			fmt.Fprintf(w, `{"all":[{"name":"Fedora","iso":["%sf"],"sha256":"%064x"},{"name":"Ubuntu 26.04 - Resolute Raccoon","iso":["%sa","%sb"],"sha256":"%x"}]}`, u, 1, u, u, sum)
		case "/t2/a":
			part(iso[:third])
		case "/t2/b":
			part(iso[third:])
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m, mt, mp := ubuntuMirror, t2MetaURL, t2Prefix
	defer func() { ubuntuMirror, t2MetaURL, t2Prefix = m, mt, mp }()
	ubuntuMirror, t2MetaURL, t2Prefix = srv.URL+"/", srv.URL+"/meta", srv.URL+"/t2/"
	for _, t2 := range []bool{false, true} {
		s := intel()
		s.Disks = append(s.Disks, usb(16*g, "SanDisk Ultra"))
		a, dir := fakeMac(t, s, intelFiles(map[bool]string{true: "MacBookPro16,1", false: "MacBookPro11,4"}[t2], "Mac-06F11FD93F0323C5", t2))
		dev := filepath.Join(dir, "raw-disk4")
		os.WriteFile(dev, make([]byte, len(iso)+8<<20), 0o600)
		if t2 { // the first half of a piece is there from an earlier try
			p := filepath.Join(a.Data, "linux", hex.EncodeToString(sum[:])[:16])
			os.MkdirAll(p, 0o700)
			os.WriteFile(filepath.Join(p, "0"), iso[:third/2], 0o600)
			os.MkdirAll(filepath.Join(a.Data, "linux", "older"), 0o700)
		}
		if l := macUSB(a.Run); len(l) != 1 || l[0].Holds[0] != "PHOTOS" {
			t.Fatal(l)
		}
		if err := a.startLinuxUSB("disk4"); err != nil {
			t.Fatal(err)
		}
		r := waitJob(t, a)
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		b, _ := os.ReadFile(dev)
		if !bytes.Equal(b[:len(iso)], iso) {
			t.Error("wrong bytes on the drive")
		}
		if t2 && !slices.Contains(asked, fmt.Sprintf("GET /t2/a bytes=%d-", third/2)) {
			t.Error("the download did not go on", asked)
		}
		if exists(filepath.Join(a.Data, "linux")) {
			t.Error("the download was left behind")
		}
	}
}

func TestDrivesThatAreNotErased(t *testing.T) {
	s := intel()
	big := usb(2000*g, "Backup")
	big.Dev = "disk5"
	sata := usb(500*1e6*100, "Thunderbolt")
	sata.Dev, sata.Bus = "disk6", "SATA"
	small := usb(4*g, "Old")
	s.Disks = append(s.Disks, big, sata, small)
	a, _ := fakeMac(t, s, intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false))
	if l := macUSB(a.Run); len(l) != 1 || l[0].Dev != "disk4" {
		t.Error(l)
	}
	for _, d := range []string{"disk0", "disk1", "disk4", "disk5", "disk6", "", "disk9"} {
		if err := a.startLinuxUSB(d); err == nil {
			t.Error(d, "was accepted")
		}
	}
	// Another drive in its place, after it was chosen.
	task := rootTask{Kind: "image", USB: usbDisk{Dev: "disk4", Name: "Old", Size: 8 * g}}
	if err := task.image(context.Background(), a.Run, func(T, int64, int64) {}); err == nil {
		t.Error("a different drive was accepted")
	}
}

func TestNewestMacOS(t *testing.T) {
	wait := func(a *App) Latest {
		for range 200 {
			if l := a.latest(); !l.Asking {
				return l
			}
			time.Sleep(20 * time.Millisecond)
		}
		return Latest{}
	}
	a, _ := fakeMac(t, m1(), armFiles("M3 Pro"))
	if l := a.latest(); !l.Asking || l.Name != "Golden Gate" {
		t.Error(l)
	}
	if l := wait(a); l.Version != "27.3" || l.Name != "Golden Gate" || l.Size != 17000000<<10 {
		t.Error(l)
	}
	// An Intel Mac is never offered what cannot run on it.
	s := intel()
	s.Disks = append(s.Disks, usb(32*g, "Kingston"))
	a, dir := fakeMac(t, s, intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true))
	if l := wait(a); l.Version != "26.7" || l.Path != "" {
		t.Error(l)
	}
	if err := a.startMacUSB("disk4"); err == nil {
		t.Error("no installer yet")
	}
	// One from long ago has the same name.
	app := filepath.Join(dir, "root/Applications/Install macOS Tahoe.app/Contents")
	for v, found := range map[string]bool{"26.2": false, "26.7": true, "26.8": true, "": true} {
		write(t, filepath.Join(app, "Info.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>DTPlatformVersion</key><string>`+v+`</string></dict></plist>`)
		write(t, filepath.Join(app, "Resources/createinstallmedia"), "")
		if (a.latest().Path != "") != found {
			t.Errorf("installer %q: found %t", v, !found)
		}
	}
	write(t, filepath.Join(app, "Info.plist"), `<?xml version="1.0"?><plist version="1.0"><dict><key>DTPlatformVersion</key><string>26.2</string></dict></plist>`)
	if err := a.startFull(); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); r.Error != nil {
		t.Fatal(r.Error)
	}
	l := a.latest()
	if l.Path != "/Applications/Install macOS Tahoe.app" {
		t.Fatal(l)
	}
	if err := a.startMacUSB("disk4"); err != nil {
		t.Fatal(err)
	}
	if r := waitJob(t, a); r.Error != nil {
		t.Fatal(r.Error)
	}
	log := strings.Join(diskNow(t, dir).Log, "\n")
	for _, x := range []string{"softwareupdate --fetch-full-installer --full-installer-version 26.7", "codesign --verify", "diskutil eraseDisk JHFS+ HACKFIXMAC GPT disk4", "createinstallmedia --volume /Volumes/HACKFIXMAC --nointeraction"} {
		if !strings.Contains(log, x) {
			t.Error("missing", x, "in\n"+log)
		}
	}
	// Apple lists nothing for an old Mac: no promise, and no endless asking.
	a, _ = fakeMac(t, intel(), intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false))
	if l := wait(a); l.ID != "12" || l.Version != "" || a.latest().Asking {
		t.Error(l)
	}
	m, _ := a.who()
	for _, x := range m.toMacOS(a.latest()).Steps {
		if x.Do == "macos" || x.Do == "macusb" {
			t.Error("offers a download that does not exist")
		}
	}
	// Too little room.
	s.Free = 20 * g
	a, _ = fakeMac(t, s, intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true))
	wait(a)
	if err := a.startFull(); err == nil {
		t.Error("20 GB are not enough")
	}
}

func TestMacGuide(t *testing.T) {
	arabic, latin := regexp.MustCompile(`[\x{0600}-\x{06ff}]`), regexp.MustCompile(`[A-Za-z]{3}`)
	check := func(name string, l []Section) {
		if len(l) != 5 {
			t.Fatal(name, len(l))
		}
		for _, s := range l {
			all := []T{s.Title, s.Text}
			all = append(all, s.Limits...)
			for _, x := range append(slices.Clone(s.Steps), s.Hard...) {
				all = append(all, x.T)
			}
			if len(s.Hard) > 0 {
				all = append(all, s.HardT)
			}
			hear(all)
			for _, x := range all {
				if !arabic.MatchString(x.Ar) || arabic.MatchString(x.En) || !latin.MatchString(x.En) {
					t.Errorf("%s %s: %+v", name, s.ID, x)
				}
			}
			if len(s.Steps) == 0 && s.State != "no" {
				t.Error(name, s.ID, "has no steps")
			}
		}
	}
	for _, k := range []string{"arm", "t2", "intel"} {
		m := &Mac{Kind: k, Other: true, Name: "Mac"}
		check(k, m.guide(m.last(), nil))
		if h := string(sectionsHTML(dictionary("ar"), m.guide(m.last(), nil), T{"أ", "b"})); !strings.Contains(h, "<h3>") || strings.Contains(h, "hard_t") {
			t.Error("page")
		}
	}
	state := func(files map[string]string, s fakeState, id string) string {
		a, _ := fakeMac(t, s, files)
		v, err := a.macView()
		if err != nil {
			t.Fatal(err)
		}
		check(id, v.Guide)
		for _, x := range v.Guide {
			if x.ID == id {
				return x.State
			}
		}
		return "?"
	}
	small := m1()
	small.Free = 30 * g
	ultra := armFiles("M3 Ultra")
	studio := armFiles("M3 Max")
	studio["hardware"] = `{"SPHardwareDataType":[{"machine_name":"Mac Studio"}]}`
	old := armFiles("M1")
	old["sw_vers"] = "12.6\n"
	for i, x := range []struct {
		files    map[string]string
		disk     fakeState
		id, want string
	}{
		{armFiles("M1"), m1(), "linux", "ok"}, {armFiles("M3 Pro"), m1(), "linux", "warn"}, {armFiles("M4"), m1(), "linux", "no"}, {ultra, m1(), "linux", "no"},
		{studio, m1(), "linux", "no"}, {old, m1(), "linux", "no"}, {armFiles("M1"), small, "linux", "no"}, {armFiles("M1"), m1(), "windows", "vm"},
		{intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false), intel(), "windows", "ok"},
		{intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false), intel(), "linux", "ok"},
		{intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true), intel(), "linux", "warn"},
		{intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true), intel(fakePart{Type: "Linux Filesystem", Size: 40 * g}), "windows", "warn"},
	} {
		if got := state(x.files, x.disk, x.id); got != x.want {
			t.Error(i, x.id, got, "instead of", x.want)
		}
	}
	// Asahi's installer is not opened on a Mac it does not support.
	a, _ := fakeMac(t, m1(), armFiles("M4 Pro"))
	if err := a.macOpen("asahi"); err == nil {
		t.Error("opened on M4")
	}
}

// TestSaveMacs writes whole computers to a folder, to look at the page.
func TestSaveMacs(t *testing.T) {
	to := os.Getenv("HF_MACS")
	if to == "" {
		t.Skip("only by hand")
	}
	linux := fakePart{Type: "Linux Filesystem", Size: 60 * g}
	win := fakePart{Type: "Microsoft Basic Data", Name: "BOOTCAMP", Size: 90 * g}
	t2, old := intelFiles("MacBookPro16,1", "Mac-E1008331FDC96864", true), intelFiles("MacBookPro11,4", "Mac-06F11FD93F0323C5", false)
	none := maps.Clone(old)
	old["sw_vers"], none["sw_vers"] = "12.6\n", "12.6\n"
	old["softwareupdate"] = "* Title: macOS Monterey, Version: 12.7.6, Size: 12000000KiB, Build: 21H1, Deferred: NO\n"
	other := armFiles("M1")
	other["nv-boot-volume"] = strings.ReplaceAll(bootMac, "AAAAAAAA-1111", "CCCCCCCC-1111")
	other["home/Virtual Machines.localized/Windows 11.vmwarevm/x"] = "1"
	for n, x := range map[string]struct {
		s fakeState
		f map[string]string
	}{"m1": {m1(asahiParts...), armFiles("M1")}, "m1boot": {m1(asahiParts...), other}, "m4": {m1(), armFiles("M4 Pro")}, "t2": {intel(linux, win), t2}, "old": {intel(), old}, "none": {intel(), none}} {
		x.s.Disks = append(x.s.Disks, usb(64*g, "SanDisk Ultra"))
		_, dir := fakeMac(t, x.s, x.f)
		os.MkdirAll(filepath.Join(dir, "esp-00000000-0000-4000-8000-000000000000/EFI/APPLE"), 0o755)
		if err := os.CopyFS(filepath.Join(to, n), os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		bins, _ := filepath.Glob(filepath.Join(to, n, "bin/*"))
		for _, b := range bins { // point the tools at their new home
			c, _ := os.ReadFile(b)
			os.WriteFile(b, bytes.ReplaceAll(c, []byte(dir), []byte(filepath.Join(to, n))), 0o755)
			os.Chmod(b, 0o755)
		}
	}
}

// TestLinuxOnline asks the real servers what would be downloaded.
func TestLinuxOnline(t *testing.T) {
	if os.Getenv("ONLINE") == "" {
		t.Skip("set ONLINE=1")
	}
	for _, k := range []string{"intel", "t2"} {
		d, err := (&Mac{Kind: k}).findLinux()
		if err != nil {
			t.Fatal(k, err)
		}
		total := int64(0)
		for _, u := range d.URLs {
			n, err := remoteSize(context.Background(), u)
			if err != nil {
				t.Fatal(u, err)
			}
			total += n
		}
		t.Log(k, d.Name, len(d.URLs), "pieces", total, d.SHA)
		if total < 2e9 || total > 7.4e9 {
			t.Error("does not fit an 8 GB drive")
		}
	}
}
