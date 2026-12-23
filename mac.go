package main

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Windows and Linux on real Apple computers: installing them, taking them off
// again, and getting back to macOS.

//go:embed ui/mac.html
var applePage string

// Mac is the Apple computer in question.
type Mac struct {
	Real    bool   `json:"real"`
	Kind    string `json:"kind"` // intel, t2 (Intel with Apple's security chip), arm
	Name    string `json:"name"`
	Model   string `json:"model"`
	Chip    string `json:"chip"` // M3 Pro
	Board   string `json:"-"`
	MacOS   string `json:"macos"`
	Windows string `json:"windows,omitempty"` // set when the app runs in Windows
	Laptop  bool   `json:"laptop"`
	RAM     int    `json:"ram"`
	Other   bool   `json:"other,omitempty"` // another computer: only the guide applies
	Keeps   bool   `json:"keeps,omitempty"` // seen from Windows: macOS is still on the disk
}

// macInfo is the part of the knowledge about Apple computers.
type macInfo struct {
	Latest string              `json:"latest"` // newest macOS, for Apple silicon
	Names  map[string]string   `json:"names"`
	Boards map[string][]string `json:"boards"` // last macOS of each Intel Mac, by board
	T2     []string            `json:"t2"`     // models
	Asahi  []string            `json:"asahi"`  // chips its installer accepts
	Slow   []string            `json:"slow"`   // of those, the ones without graphics acceleration
	Ubuntu string              `json:"ubuntu"`
}

var chipRe = regexp.MustCompile(`Apple ([AM]\d+(?: (?:Pro|Max|Ultra))?)`)

// apple tells whether the firmware is Apple's own. A PC posing as a Mac still
// has the tables of its maker.
func appleFirmware(dsdt []byte) bool {
	return len(dsdt) > 16 && strings.HasPrefix(string(dsdt[10:16]), "APPLE")
}

func hasT2(model string, pci []PCI) bool {
	return slices.Contains(know.Mac.T2, model) ||
		slices.ContainsFunc(pci, func(p PCI) bool { return p.Vendor == 0x106b && (p.Device == 0x1801 || p.Device == 0x1802) })
}

// who identifies the computer. It is quick, so the page can decide at once
// what to show.
func (a *App) who() (*Mac, error) {
	if a.mac != nil {
		return a.mac, nil
	}
	m := &Mac{}
	if a.win {
		p, err := a.machine()
		if err != nil {
			return nil, err
		}
		m.Real, m.Kind = strings.Contains(strings.ToLower(p.Maker), "apple"), "intel"
		m.Model, m.Board, m.Windows, m.Laptop, m.RAM = p.Product, p.Board, p.Windows, p.Laptop, p.RAM
		m.Keeps = slices.ContainsFunc(p.Disks, func(d Disk) bool { return d.Mac })
		if hasT2(m.Model, p.PCI) {
			m.Kind = "t2"
		}
		m.Name = modelName(m.Model)
		a.mac = m
		return m, nil
	}
	line := func(key, name string, args ...string) string {
		return strings.TrimSpace(a.Run.Out(key, name, args...))
	}
	m.MacOS, m.Model = line("sw_vers", "sw_vers", "-productVersion"), line("model", "sysctl", "-n", "hw.model")
	if n, err := strconv.ParseInt(line("memsize", "sysctl", "-n", "hw.memsize"), 10, 64); err == nil {
		m.RAM = int(n >> 30)
	}
	if line("vmm", "sysctl", "-n", "kern.hv_vmm_present") == "1" {
		a.mac = m
		return m, nil // a virtual machine
	}
	if line("arm", "sysctl", "-n", "hw.optional.arm64") == "1" {
		m.Real, m.Kind = true, "arm"
		if x := chipRe.FindStringSubmatch(line("cpu", "sysctl", "-n", "machdep.cpu.brand_string")); x != nil {
			m.Chip = x[1]
		}
	} else {
		for _, n := range nodes(a.Run.Out("tables", "ioreg", "-a", "-r", "-d", "1", "-c", "AppleACPIPlatformExpert")) {
			if t, _ := n["ACPI Tables"].(dict); t != nil {
				b, _ := t["DSDT"].([]byte)
				m.Real = m.Real || appleFirmware(b)
			}
		}
		m.Kind = "intel"
		if m.Real {
			if hasT2(m.Model, readPCI(a.Run.Out("pci", "ioreg", "-a", "-r", "-d", "1", "-c", "IOPCIDevice"))) {
				m.Kind = "t2"
			}
			for _, n := range nodes(a.Run.Out("platform", "ioreg", "-a", "-r", "-d", "1", "-c", "IOPlatformExpertDevice")) {
				m.Board = text(n, "board-id")
			}
		}
	}
	if m.Real {
		var hw struct {
			SPHardwareDataType []struct {
				Name string `json:"machine_name"`
			}
		}
		json.Unmarshal([]byte(a.Run.Out("hardware", "system_profiler", "-json", "SPHardwareDataType")), &hw)
		m.Name = modelName(m.Model)
		if len(hw.SPHardwareDataType) > 0 && hw.SPHardwareDataType[0].Name != "" {
			m.Name = hw.SPHardwareDataType[0].Name
		}
		m.Laptop = strings.Contains(m.Name, "Book")
	}
	a.mac = m
	return m, nil
}

// modelName turns MacBookPro16,1 into MacBook Pro.
func modelName(s string) string {
	for _, x := range [][2]string{{"MacBookPro", "MacBook Pro"}, {"MacBookAir", "MacBook Air"}, {"MacBook", "MacBook"}, {"iMacPro", "iMac Pro"}, {"iMac", "iMac"}, {"Macmini", "Mac mini"}, {"MacPro", "Mac Pro"}} {
		if strings.HasPrefix(s, x[0]) {
			return x[1]
		}
	}
	return "Mac"
}

// Latest is the newest macOS for a computer.
type Latest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"` // the exact release, once Apple has answered
	Size    int64  `json:"size,omitempty"`
	Title   string `json:"title,omitempty"`
	Asking  bool   `json:"asking"`
	Path    string `json:"path,omitempty"` // of the installer, when it is here already
}

// last is the newest macOS the app knows for this model without asking.
func (m *Mac) last() Latest {
	id := ""
	if m.Kind == "arm" {
		id = know.Mac.Latest
	}
	for v, l := range know.Mac.Boards {
		if slices.Contains(l, m.Board) {
			id = v
		}
	}
	return Latest{ID: id, Name: osName(id)}
}

func osName(id string) string {
	if n := know.Mac.Names[id]; n != "" {
		return n
	}
	v, _ := version(id)
	return v.Name
}

var fullRe = regexp.MustCompile(`\* Title: (.+?), Version: ([\d.]+), Size: (\d+)Ki?B?`)

// offered picks the newest full installer from softwareupdate's list, which
// Apple already limits to what this Mac can run.
func offered(out, limit string) (l Latest) {
	for _, x := range fullRe.FindAllStringSubmatch(out, -1) {
		v := parseVer(x[2])
		if limit != "" && cmpv([3]int{v[0]}, [3]int{parseVer(limit)[0]}) > 0 || cmpv(v, parseVer(l.Version)) <= 0 {
			continue
		}
		n, _ := strconv.ParseInt(x[3], 10, 64)
		l = Latest{ID: strconv.Itoa(v[0]), Version: x[2], Size: n << 10, Title: x[1], Name: strings.TrimPrefix(x[1], "macOS ")}
	}
	return
}

// asker remembers Apple's answer about the newest macOS. It takes a while, so
// it runs next to everything else.
type asker struct {
	mu   sync.Mutex
	on   bool
	done bool
	got  Latest
}

func (a *App) latest() Latest {
	m, _ := a.who()
	a.ask.mu.Lock()
	defer a.ask.mu.Unlock()
	l := m.last()
	limit := ""
	if m.Kind != "arm" {
		limit = l.ID
	}
	if !a.win && !m.Other && !a.ask.on && !a.ask.done {
		a.ask.on = true
		go func() {
			var b strings.Builder
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			a.Run.Do(ctx, func(s string) { b.WriteString(s) }, "/usr/sbin/softwareupdate", "--list-full-installers")
			a.ask.mu.Lock()
			defer a.ask.mu.Unlock()
			a.ask.got, a.ask.on, a.ask.done = offered(b.String(), limit), false, true
		}()
	}
	if a.ask.got.Version != "" {
		l = a.ask.got
	}
	l.Asking = a.ask.on
	l.Path = a.installerPath(l)
	return l
}

// installerPath is where the full installer lands, or empty. One that was
// downloaded long ago has the same name but would install an older release.
func (a *App) installerPath(l Latest) string {
	p := "/Applications/Install macOS " + l.Name + ".app"
	if l.Name == "" || !a.Run.Exists(p+"/Contents/Resources/createinstallmedia") {
		return ""
	}
	if want := parseVer(l.Version); l.Version != "" && l.Version != a.got {
		info, _ := readPlist(filepath.Join(a.Run.root(), p, "Contents/Info.plist"))
		have := parseVer(str(info, "DTPlatformVersion")) // often without the third number
		if have[0] >= 11 && cmpv([3]int{have[0], have[1]}, [3]int{want[0], want[1]}) < 0 {
			return ""
		}
	}
	return p
}

type MacView struct {
	*Mac
	Latest  Latest    `json:"latest"`
	Layout  *layout   `json:"layout"`
	Linux   *wipe     `json:"linux"`
	WinHere bool      `json:"win_here"`
	Gap     int64     `json:"gap"`
	Startup bool      `json:"startup"` // another system is set to start by default
	Battery bool      `json:"battery"` // running without the charger
	Guide   []Section `json:"guide"`
	VMs     []string  `json:"vms"`
	Notes   []T       `json:"notes"`
	Know    string    `json:"know"`
	Newer   string    `json:"newer"`
	Get     string    `json:"get"`
}

func (a *App) macView() (*MacView, error) {
	m, err := a.who()
	if err != nil {
		return nil, err
	}
	v := &MacView{Mac: m, Know: know.Date, Newer: newer(), Get: know.Get, VMs: []string{}, Notes: []T{}}
	if m.Real && !a.win {
		arm := m.Kind == "arm"
		l, err := readLayout(a.Run, arm)
		if err != nil {
			v.Notes = append(v.Notes, T(errLayout))
		} else {
			v.Layout, v.WinHere, v.Gap = l, l.has("windows"), l.gap()
			v.Linux, _ = l.linux(arm)
			v.Startup = arm && a.startsOther(l.Group)
		}
		v.Battery = a.onBattery()
		home, _ := os.UserHomeDir()
		if a.Run.Fixture != "" {
			home = filepath.Join(a.Run.Fixture, "home")
		}
		for _, g := range []string{"Virtual Machines.localized/*.vmwarevm", "Virtual Machines/*.vmwarevm", "Parallels/*.pvm"} {
			l, _ := filepath.Glob(filepath.Join(home, g))
			for _, p := range l {
				v.VMs = append(v.VMs, filepath.Base(p))
			}
		}
	}
	v.Latest = a.latest()
	v.Guide = m.guide(v.Latest, v.Layout)
	return v, nil
}

// startsOther tells whether Apple silicon starts something else by default.
func (a *App) startsOther(group string) bool {
	_, s, ok := strings.Cut(strings.TrimSpace(a.Run.Out("nv-boot-volume", "nvram", "boot-volume")), "\t")
	x := strings.Split(s, ":")
	return ok && group != "" && len(x) == 3 && x[2] != "" && !strings.EqualFold(x[2], group)
}

func (a *App) onBattery() bool {
	return strings.Contains(a.Run.Out("batt", "pmset", "-g", "batt"), "'Battery Power'")
}

// macOpen opens the right window of macOS, so nobody has to look for it.
func (a *App) macOpen(id string) error {
	major := 0
	if m, err := a.who(); err == nil {
		major = parseVer(m.MacOS)[0]
	}
	pane := func(now, old string) []string {
		if major >= 13 {
			return []string{"x-apple.systempreferences:" + now}
		}
		return []string{"x-apple.systempreferences:" + old}
	}
	var args []string
	switch id {
	case "bootcamp":
		p := "/System/Applications/Utilities/Boot Camp Assistant.app"
		if !a.Run.Exists(p) {
			return tErr{"Boot Camp Assistant مش موجود في نسخة الماك دي", "Boot Camp Assistant is not part of this macOS"}
		}
		args = []string{p}
	case "disks":
		args = []string{"-a", "Disk Utility"}
	case "startup":
		args = pane("com.apple.Startup-Disk-Settings.extension", "com.apple.preference.startupdisk")
	case "update":
		args = pane("com.apple.Software-Update-Settings.extension", "com.apple.preferences.softwareupdate")
	case "installer":
		p := a.latest().Path
		if p == "" {
			return tErr{"نزّل نسخة الماك الأول", "Download macOS first"}
		}
		args = []string{p}
	case "asahi":
		m, err := a.who()
		if err != nil {
			return err
		}
		if ok, why := m.asahi(); !ok {
			return tErr(why)
		}
		// Terminal opens .command files by itself. The line inside is the
		// one the project gives on its own page.
		p := filepath.Join(a.Data, "Asahi Linux.command")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nclear\ncurl https://alx.sh | sh\n"), 0o700); err != nil {
			return err
		}
		args = []string{p}
	default:
		return errors.New("unknown window")
	}
	return a.Run.User("open", args...)
}

// asahi tells whether its installer accepts this Mac.
func (m *Mac) asahi() (bool, T) {
	if m.Kind != "arm" {
		return false, T{"المشروع ده لأجهزة M بس", "That project is for Apple silicon only"}
	}
	if !slices.Contains(know.Mac.Asahi, m.Chip) || strings.HasPrefix(m.Chip, "M3") && !m.Laptop && !strings.Contains(m.Name, "iMac") {
		return false, T{"لينكس لسه مش بينزل على جهازك (" + m.Chip + "). مشروع Asahi Linux شغال عليه، ومفيش ميعاد.", "Linux cannot be installed on this Mac yet (" + m.Chip + "). The Asahi Linux project is working on it, without a date."}
	}
	if m.MacOS != "" && cmpv(parseVer(m.MacOS), [3]int{13, 5}) < 0 {
		return false, T{"حدّث الماك الأول: محتاج macOS 13.5 أو أحدث.", "Update macOS first: it takes 13.5 or later."}
	}
	return true, T{}
}

var errBattery = tErr{"وصّل الشاحن الأول. لو البطارية خلصت في النص ممكن الماك مايقومش.", "Plug in the charger first. If the battery runs out halfway, the Mac may not start."}

// startErase removes Linux, or with only set just joins free space to macOS.
func (a *App) startErase(ids []string, join bool) error {
	m, err := a.who()
	if err != nil {
		return err
	}
	if !m.Real || a.win {
		return errors.New("only on a Mac")
	}
	if a.onBattery() {
		return errBattery
	}
	arm := m.Kind == "arm"
	l, err := readLayout(a.Run, arm)
	if err != nil {
		return err
	}
	t := rootTask{Kind: "erase", Arm: arm, Mac: l.Parts[l.mac].UUID, Keep: filepath.Join(a.Data, "linux-boot-"+time.Now().Format("2006-01-02_15-04-05"))}
	if !join {
		w, err := l.linux(arm)
		if err != nil {
			return err
		}
		if arm && a.startsOther(l.Group) {
			return tErr{"الجهاز لسه بيفتح على لينكس لوحده. خلي الماك هو الأساسي من Startup Disk الأول، وبعدها امسح لينكس.", "This Mac still starts Linux by default. Make macOS the startup disk first, then remove Linux."}
		}
		slices.Sort(ids)
		if t.IDs = w.ids(); !slices.Equal(ids, t.IDs) { // what the page showed is what goes
			return tErr{"تقسيم الهارد اتغير من ساعة ما فحصته. افحص تاني.", "The partitions changed since they were checked. Scan again."}
		}
	} else if l.gap() == 0 {
		return tErr{"مفيش مساحة فاضية جنب الماك", "There is no free space next to macOS"}
	}
	return a.job.start("erase", func(ctx context.Context) (any, error) { return a.root(ctx, t) })
}

// freeSpace is what macOS has left, or 0 when that is not known.
func (a *App) freeSpace() int64 {
	l, err := readLayout(a.Run, false)
	if err != nil {
		return 0
	}
	return l.Free
}

// startFull downloads the newest macOS with Apple's own updater.
func (a *App) startFull() error {
	l := a.latest()
	if l.Version == "" && !l.Asking {
		return tErr{"Apple مش بتعرض ملف كامل لجهازك من هنا. استخدم Software Update، أو الطريقة التانية اللي تحت الخطوات: بتنزّل النسخة المناسبة من Apple على طول.",
			"Apple offers no full installer for this Mac here. Use Software Update, or the second way below the steps, which gets the right version straight from Apple."}
	}
	if l.Version == "" {
		return tErr{"لسه مستني رد Apple عن آخر نسخة. اتأكد من النت وجرّب كمان دقيقة.", "Still waiting for Apple to name the newest version. Check the connection and try again in a minute."}
	}
	if free := a.freeSpace(); free > 0 && free < 2*l.Size+5e9 {
		need := (2*l.Size + 5e9) / 1e9
		return tErr{fmt.Sprintf("محتاج %d جيجا فاضية على الماك عشان النسخة تنزل", need), fmt.Sprintf("macOS needs %d GB of free space to download", need)}
	}
	return a.job.start("macos", func(ctx context.Context) (any, error) {
		what := T{"تنزيل macOS " + l.Name + " " + l.Version + " من Apple", "Downloading macOS " + l.Name + " " + l.Version + " from Apple"}
		at := int64(0)
		a.job.step(what, 0, 0)
		if err := a.Run.Do(ctx, func(s string) {
			if n, ok := percent(s); ok {
				at = n
			}
			a.job.step(what, at, 100)
		}, "/usr/sbin/softwareupdate", "--fetch-full-installer", "--full-installer-version", l.Version); err != nil {
			return nil, netErr(err)
		}
		a.ask.mu.Lock()
		a.got = l.Version
		found := a.installerPath(l) != ""
		a.ask.mu.Unlock()
		if !found {
			return nil, tErr{"التنزيل خلص بس ملف التثبيت مش في Applications. نزّله من App Store: دوّر على macOS " + l.Name + ".", "The download ended, but the installer is not in Applications. Get macOS " + l.Name + " from the App Store instead."}
		}
		return map[string]any{"version": l.Version}, nil
	})
}

// findUSB returns the drive the user chose from the list.
func (a *App) findUSB(dev string, least int64) (usbDisk, error) {
	for _, u := range macUSB(a.Run) {
		if u.Dev != dev {
			continue
		}
		if u.Size < least {
			return u, tErr{fmt.Sprintf("الفلاشة صغيرة. محتاج %d جيجا أو أكتر.", least/1e9+1), fmt.Sprintf("The drive is too small. It takes %d GB or more.", least/1e9+1)}
		}
		return u, nil
	}
	return usbDisk{}, errNoUSB
}

func (a *App) startMacUSB(dev string) error {
	l := a.latest()
	if l.Path == "" {
		return tErr{"نزّل نسخة الماك الأول", "Download macOS first"}
	}
	u, err := a.findUSB(dev, max(14e9, l.Size+2e9))
	if err != nil {
		return err
	}
	return a.job.start("macusb", func(ctx context.Context) (any, error) {
		return a.root(ctx, rootTask{Kind: "installer", USB: u, App: l.Path})
	})
}

// distro is a Linux image in one or more pieces.
type distro struct {
	Name string
	URLs []string
	SHA  string // of the pieces in order
}

const t2Meta = "https://raw.githubusercontent.com/t2linux/wiki/HEAD/docs/tools/distro-metadata.json"

// ubuntuMirror is replaced in tests.
var ubuntuMirror, t2MetaURL, t2Prefix = "https://releases.ubuntu.com/", t2Meta, "https://github.com/t2linux/"

// findLinux looks up the current image for this kind of Mac. Both lists come
// from the people who make the images, with their checksums.
func (m *Mac) findLinux() (*distro, error) {
	want := know.Mac.Ubuntu
	if m.Kind == "t2" {
		b, err := get(t2MetaURL)
		if err != nil {
			return nil, err
		}
		var l struct {
			All []struct {
				Name   string
				ISO    []string
				SHA256 string
			}
		}
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, err
		}
		for _, x := range l.All {
			sha, err := hex.DecodeString(x.SHA256)
			if !strings.HasPrefix(x.Name, "Ubuntu "+want) || err != nil || len(sha) != 32 || len(x.ISO) == 0 ||
				slices.ContainsFunc(x.ISO, func(u string) bool { return !strings.HasPrefix(u, t2Prefix) }) {
				continue
			}
			return &distro{x.Name + " (T2)", x.ISO, strings.ToLower(x.SHA256)}, nil
		}
		return nil, errors.New("no image of Ubuntu " + want + " for this Mac")
	}
	b, err := get(ubuntuMirror + want + "/SHA256SUMS")
	if err != nil {
		return nil, err
	}
	var best []int
	var d *distro
	for _, x := range regexp.MustCompile(`(?m)^([0-9a-f]{64}) \*(ubuntu-([\d.]+)-desktop-amd64\.iso)$`).FindAllStringSubmatch(string(b), -1) {
		var v []int // up to four parts, as in 24.04.5.1
		for _, n := range strings.Split(x[3], ".") {
			i, _ := strconv.Atoi(n)
			v = append(v, i)
		}
		if slices.Compare(v, best) > 0 {
			best, d = v, &distro{"Ubuntu " + x[3], []string{ubuntuMirror + want + "/" + x[2]}, x[1]}
		}
	}
	if d == nil {
		return nil, errors.New("no image of Ubuntu " + want)
	}
	return d, nil
}

func (a *App) startLinuxUSB(dev string) error {
	m, err := a.who()
	if err != nil {
		return err
	}
	if m.Kind == "arm" {
		return tErr{"أجهزة M مش بتقوم من فلاشة لينكس. استخدم برنامج Asahi.", "Apple silicon cannot start Linux from a USB drive. Use the Asahi installer."}
	}
	u, err := a.findUSB(dev, 7.5e9)
	if err != nil {
		return err
	}
	return a.job.start("linuxusb", func(ctx context.Context) (any, error) {
		a.job.phase(1, 2)
		a.job.step(T{"بدوّر على آخر نسخة", "Looking up the newest version"}, 0, 0)
		d, err := m.findLinux()
		if err != nil {
			return nil, netErr(err)
		}
		files, err := a.fetchLinux(ctx, d)
		if err != nil {
			return nil, err
		}
		a.job.phase(2, 2)
		if _, err := a.root(ctx, rootTask{Kind: "image", USB: u, Files: files, SHA: d.SHA}); err != nil {
			return nil, err
		}
		os.RemoveAll(filepath.Join(a.Data, "linux"))
		return map[string]any{"name": d.Name}, nil
	})
}

// fetchLinux downloads the pieces. What is there already stays, so a broken
// connection costs little.
func (a *App) fetchLinux(ctx context.Context, d *distro) ([]string, error) {
	dir := filepath.Join(a.Data, "linux")
	keep := filepath.Join(dir, d.SHA[:16])
	if es, _ := os.ReadDir(dir); len(es) > 0 { // an older release
		for _, e := range es {
			if e.Name() != d.SHA[:16] {
				os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	if err := os.MkdirAll(keep, 0o700); err != nil {
		return nil, err
	}
	what := T{"تنزيل " + d.Name, "Downloading " + d.Name}
	var total, before int64
	sizes := make([]int64, len(d.URLs))
	for i, u := range d.URLs {
		n, err := remoteSize(ctx, u)
		if err != nil {
			return nil, netErr(err)
		}
		sizes[i] = n
		total += n
	}
	have := int64(0)
	for i := range d.URLs {
		if st, err := os.Stat(filepath.Join(keep, strconv.Itoa(i))); err == nil {
			have += st.Size()
		}
	}
	if free := a.freeSpace(); free > 0 && free < total-have+3e9 {
		need := (total-have+3e9)/1e9 + 1
		return nil, tErr{fmt.Sprintf("محتاج %d جيجا فاضية على الماك عشان التنزيل", need), fmt.Sprintf("The download needs %d GB of free space on this Mac", need)}
	}
	var files []string
	for i, u := range d.URLs {
		f := filepath.Join(keep, strconv.Itoa(i))
		if err := fetchOn(ctx, u, "", f, true, func(done, _ int64) { a.job.step(what, before+done, total) }); err != nil {
			return nil, netErr(err)
		}
		before += sizes[i]
		files = append(files, f)
	}
	a.job.step(T{"مراجعة اللي نزل", "Checking the download"}, 0, 0)
	if hashAll(files) != d.SHA {
		os.RemoveAll(keep)
		return nil, tErr{"الملف نزل ناقص أو متغير، فمسحته. جرّب تاني.", "The download was damaged and has been deleted. Try again."}
	}
	return files, nil
}

func (a *App) macAPI(api func(string, func([]byte) (any, error))) {
	type req struct {
		ID   string   `json:"id"`
		Dev  string   `json:"dev"`
		IDs  []string `json:"ids"`
		Kind string   `json:"kind"`
		Mac  string   `json:"macos"`
	}
	in := func(b []byte) (q req, err error) { err = json.Unmarshal(b, &q); return }
	ok := map[string]bool{"ok": true}
	api("POST /api/mac/who", func([]byte) (any, error) { return a.who() })
	api("POST /api/mac/scan", func([]byte) (any, error) {
		a.freshKnow()
		a.mac = nil
		a.ask.mu.Lock()
		a.ask.done = a.ask.got.Version != "" // no answer last time: ask again
		a.ask.mu.Unlock()
		if a.pcFile == "" {
			a.pc = nil
		}
		return a.macView()
	})
	api("POST /api/mac/latest", func([]byte) (any, error) { return a.latest(), nil })
	// The guide for a computer that is not this one, chosen by hand.
	other := func(b []byte) (*Mac, Latest, error) {
		q, err := in(b)
		if err != nil {
			return nil, Latest{}, err
		}
		if !slices.Contains([]string{"intel", "t2", "arm"}, q.Kind) {
			m, err := a.who()
			if err != nil {
				return nil, Latest{}, err
			}
			return m, a.latest(), nil
		}
		m := &Mac{Kind: q.Kind, Other: true, Name: "Mac"}
		return m, m.last(), nil
	}
	api("POST /api/mac/guide", func(b []byte) (any, error) {
		m, l, err := other(b)
		if err != nil {
			return nil, err
		}
		return &MacView{Mac: m, Latest: l, Guide: m.guide(l, nil), VMs: []string{}, Notes: []T{}, Know: know.Date}, nil
	})
	api("POST /api/mac/save", func(b []byte) (any, error) {
		m, l, err := other(b)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(m.Name + " " + m.Model)
		return map[string]string{"html": string(sectionsHTML(a.speech(), m.guide(l, nil), T{"ويندوز ولينكس على " + name, "Windows and Linux on " + name}))}, nil
	})
	if a.win {
		return
	}
	api("POST /api/mac/open", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return ok, a.macOpen(q.ID)
	})
	api("POST /api/mac/usb", func([]byte) (any, error) { return macUSB(a.Run), nil })
	api("POST /api/mac/run", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		if m, err := a.who(); err != nil || !m.Real {
			return nil, tErr{"ده مش جهاز Apple", "This is not an Apple computer"}
		}
		switch q.ID {
		case "erase":
			err = a.startErase(q.IDs, false)
		case "join":
			err = a.startErase(nil, true)
		case "macos":
			err = a.startFull()
		case "macusb":
			err = a.startMacUSB(q.Dev)
		case "linuxusb":
			err = a.startLinuxUSB(q.Dev)
		default:
			err = errors.New("unknown task")
		}
		return ok, err
	})
}
