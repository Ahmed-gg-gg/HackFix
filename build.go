package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"howett.net/plist"
)

const appVersion = "5.0"

// The builder always starts from the official OpenCore release it was tested
// with, and from that release's own Sample.plist.
const (
	ocVersion = "1.0.8"
	ocURL     = gh + "acidanthera/OpenCorePkg/releases/download/1.0.8/OpenCore-1.0.8-RELEASE.zip"
	ocSHA     = "2011e8b7216ecb2645d97ea710df965947edd406846e92050b9bc4190be6d27b"
	hfsBase   = "https://raw.githubusercontent.com/acidanthera/OcBinaryData/c97da35bc2e0f3905c70a99c9e0ff22435cbf0a7/Drivers/"
	hfsSHA    = "a55b5fff36578864ba6792c4c6369c71f6f35b61dd5a853ddf8583cd36c31d8f"
	hfsOldSHA = "a7185433aacf677268ccfd339b8adc27fa07f19149500a78d08bf79670c82c37"
)

//go:embed data/Sample.plist
var samplePlist []byte

//go:embed data/SSDT-XOSI.aml
var xosiAML []byte

// Record is kept inside the EFI folder, so that the Mac edition, and anyone
// asked for help, can see what was built and why.
type Record struct {
	App      string            `json:"app"`
	Know     string            `json:"know"` // date of the knowledge used
	Date     string            `json:"date"`
	MacOS    string            `json:"macos"`
	OpenCore string            `json:"opencore"`
	Machine  string            `json:"machine"`
	CPU      string            `json:"cpu"`
	Chip     string            `json:"chip"`
	Laptop   bool              `json:"laptop"`
	RAM      int               `json:"ram"`
	Devices  []string          `json:"devices"`
	Options  map[string]string `json:"options"`
	Choices  map[string]string `json:"choices"` // only what the user changed
	Added    []T               `json:"added"`
	Compat   []Part            `json:"compat"`
}

const recordName = "HackFix.json"

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]))
}

func set(d dict, kv ...any) {
	for i := 0; i < len(kv); i += 2 {
		d[kv[i].(string)] = kv[i+1]
	}
}

// configure makes the config.plist for this machine, before any kext or ACPI
// table is added. It needs no network, so choices can be shown right away.
func (p *PC) configure(v macVer) (*Stage, error) {
	c, ok, why := p.chip()
	if !ok {
		return nil, tErr(why)
	}
	var cfg dict
	if _, err := plist.Unmarshal(samplePlist, &cfg); err != nil {
		return nil, err
	}
	s := &Stage{Cfg: cfg, Darwin: v.Darwin, F: p.facts(v), Changed: map[string]bool{}}
	for k := range cfg {
		if strings.HasPrefix(k, "#") {
			delete(cfg, k)
		}
	}
	none := []any{}
	set(sub(cfg, "ACPI"), "Add", none, "Delete", none, "Patch", none)
	set(sub(cfg, "Booter"), "MmioWhitelist", none, "Patch", none)
	set(sub(cfg, "DeviceProperties"), "Add", dict{}, "Delete", dict{})
	set(sub(cfg, "Kernel"), "Add", none, "Block", none, "Force", none, "Patch", none)
	set(sub(cfg, "Misc"), "Entries", none, "Tools", none)
	set(sub(cfg, "UEFI"), "ReservedMemory", none)

	old := slices.Contains([]string{"sandy", "ivy", "haswell", "broadwell"}, c.Key)
	mid := c.Key == "skylake" || c.Key == "kaby"
	fresh := slices.Contains([]string{"comet", "ice", "tiger", "rocket", "alder"}, c.Key) // firmware from 2020 on
	z390 := strings.Contains(p.Board, "Z390")

	// Booter
	q := sub(cfg, "Booter", "Quirks")
	set(q, "AvoidRuntimeDefrag", true, "EnableSafeModeSlide", true, "ProvideCustomSlide", true, "FixupAppleEfiImages", true, "ResizeAppleGpuBars", int64(-1),
		"DevirtualiseMmio", false, "ProtectUefiServices", false, "SetupVirtualMap", true)
	set(q, "EnableWriteUnprotector", old || mid, "RebuildAppleMemoryMap", !(old || mid), "SyncRuntimePermissions", !(old || mid))
	switch {
	case p.AMD:
		b := strings.ToUpper(p.Board)
		late := p.Family >= 0x19 && p.Model >= 0x60 || p.Family >= 0x1a // AM5
		for _, x := range []string{"B550", "A520", "X570", "TRX40", "B650", "X670", "A620", "X870", "B850", "B840"} {
			late = late || strings.Contains(b, x)
		}
		q["SetupVirtualMap"] = !late
	case fresh:
		// Most Tiger Lake laptops known to run macOS leave their MMIO alone.
		set(q, "DevirtualiseMmio", c.Key != "tiger", "ProtectUefiServices", true, "SetupVirtualMap", false)
	case c.Key == "coffee" && !p.Laptop:
		set(q, "DevirtualiseMmio", true, "ProtectUefiServices", z390)
	case c.Key == "coffee+" || c.Key == "comet-u62":
		set(q, "DevirtualiseMmio", true, "ProtectUefiServices", true)
	}

	// Kernel
	k := sub(cfg, "Kernel", "Quirks")
	hp := strings.HasPrefix(p.Maker, "HP") || strings.HasPrefix(p.Maker, "Hewlett")
	set(k, "PanicNoKextDump", true, "PowerTimeoutKernelPanic", true, "XhciPortLimit", v.Darwin <= 19, "LapicKernelPanic", hp,
		"AppleCpuPmCfgLock", c.Key == "sandy" || c.Key == "ivy", "AppleXcpmCfgLock", !p.AMD && c.Key != "sandy" && c.Key != "ivy", "DisableIoMapper", !p.AMD,
		"ProvideCurrentCpuInfo", p.AMD || c.Key == "alder" || c.Key == "tiger")
	e := sub(cfg, "Kernel", "Emulate")
	mask := bytes.Repeat([]byte{0xff}, 4)
	mask = append(mask, make([]byte, 12)...)
	switch {
	case p.AMD:
		e["DummyPowerManagement"] = true
	case c.Key == "comet-u62":
		set(e, "Cpuid1Data", append([]byte{0xec, 0x06, 0x08}, make([]byte, 13)...), "Cpuid1Mask", mask)
	case c.Key == "tiger": // as an Ice Lake
		set(e, "Cpuid1Data", append([]byte{0xe5, 0x06, 0x07}, make([]byte, 13)...), "Cpuid1Mask", mask)
	case c.Spoof:
		data := append([]byte{0x55, 0x06, 0x0a}, make([]byte, 13)...)
		if p.Laptop && c.Key == "alder" && p.Model != 0xbe {
			// Laptop chips with efficiency cores report 64 logical processors per
			// package. ProvideCurrentCpuInfo counts on 128; without it the kernel
			// divides by zero right after EXITBS.
			data[6], mask[6] = 0x80, 0xff
		}
		set(e, "Cpuid1Data", data, "Cpuid1Mask", mask)
	}

	// Misc
	set(sub(cfg, "Misc", "Boot"), "HideAuxiliary", false, "Timeout", uint64(0), "LauncherOption", "Disabled", "ShowPicker", true)
	set(sub(cfg, "Misc", "Debug"), "AppleDebug", true, "ApplePanic", true, "DisableWatchDog", true, "Target", uint64(67))
	set(sub(cfg, "Misc", "Security"), "AllowSetDefault", true, "ExposeSensitiveData", uint64(7), "ScanPolicy", uint64(0), "Vault", "Optional", "SecureBootModel", "Disabled", "DmgLoading", "Signed")

	// NVRAM
	nv := sub(cfg, "NVRAM", "Add", bootGUID)
	for key := range nv {
		if strings.HasPrefix(key, "#") {
			delete(nv, key)
		}
	}
	args := []string{"-v", "keepsyms=1", "debug=0x100"}
	set(nv, "boot-args", "", "prev-lang:kbd", []byte(installerLang(p.Lang)), "csr-active-config", make([]byte, 4))
	del := sub(cfg, "NVRAM", "Delete")
	l, _ := del[bootGUID].([]any)
	if !slices.Contains(l, any("prev-lang:kbd")) {
		del[bootGUID] = append(l, "prev-lang:kbd")
	}
	if cd, l := s.F.sound(p.Board); cd != nil {
		args = append(args, fmt.Sprintf("alcid=%d", l[0]))
	}
	s.setBootArgs(isArg(), args...)

	// PlatformInfo. The sample's serial numbers stay: this app makes none.
	set(sub(cfg, "PlatformInfo", "Generic"), "SystemProductName", p.smbios(c, v), "SystemUUID", uuid4(), "AdviseFeatures", true)

	// UEFI
	if v.Darwin < 20 {
		set(sub(cfg, "UEFI", "APFS"), "MinDate", int64(-1), "MinVersion", int64(-1))
	}
	hfs := "HfsPlus.efi"
	if c.Key == "sandy" {
		hfs = "HfsPlusLegacy.efi"
	}
	keep := []dict{}
	have := entries(sub(cfg, "UEFI"), "Drivers")
	for _, d := range []string{hfs, "OpenRuntime.efi", "ResetNvramEntry.efi"} {
		n := dict{}
		for _, x := range have {
			if strings.EqualFold(str(x, "Path"), d) || len(n) == 0 {
				n = clone(x).(dict)
			}
		}
		set(n, "Path", d, "Enabled", true, "Arguments", "", "Comment", "", "LoadEarly", false)
		keep = append(keep, n)
	}
	setEntries(sub(cfg, "UEFI"), "Drivers", keep)
	set(sub(cfg, "UEFI", "Quirks"), "ReleaseUsbOwnership", p.Laptop, "IgnoreInvalidFlexRatio", old, "UnblockFsConnect", hp, "RequestBootVarRouting", true)

	// Graphics that need no kext to be written down.
	if g := s.F.intelGPU(); g != nil {
		work, _ := p.screens(s.F)
		headless := !p.Laptop && slices.ContainsFunc(work, func(x PCI) bool { return x.Vendor != 0x8086 })
		if m, err := igpuProps(g.Device, p.Laptop, headless, v.Darwin, p.ScreenW); err == nil && drives(*g, v.Darwin) {
			s.props(igpuPath, m)
		}
	}
	_, tr := s.F.trial()
	if tr == routes["xe"] {
		s.xeSettings()
	}
	if s.option("no-dgpu") == "off" && p.hideCards(s.F) {
		s.setBootArgs(isArg("-wegnoegpu"), "-wegnoegpu")
	}
	if str(sub(cfg, "PlatformInfo"), "UpdateSMBIOSMode") == "Create" && p.Windows != "" {
		option("win-smbios").set(s, "on") // these machines dual-boot
	}
	s.Log = nil
	return s, nil
}

// option reads one option's value, or "" when it does not apply here.
func (s *Stage) option(id string) string {
	o := option(id)
	if o.show != nil && !o.show(s) {
		return ""
	}
	return o.get(s)
}

// hideCards tells whether every add-on card is useless to this macOS while
// the processor's own graphics work.
func (p *PC) hideCards(f *Facts) bool {
	work, dead := p.screens(f)
	ext := func(l []PCI) bool { return slices.ContainsFunc(l, func(g PCI) bool { return g.Vendor != 0x8086 }) }
	return ext(dead) && !ext(work) && len(work) > 0
}

// smbios picks the Mac model closest to the machine among those that can run
// this macOS.
func (p *PC) smbios(c chip, v macVer) string {
	f := p.facts(v)
	work, _ := p.screens(f)
	igpu := slices.ContainsFunc(work, func(g PCI) bool { return g.Vendor == 0x8086 })
	_, tr := f.trial()
	dgpu := slices.ContainsFunc(work, func(g PCI) bool { return g.Vendor != 0x8086 })
	// big is a 15-inch class processor (H, HQ, MQ) as opposed to a U or Y one.
	big := p.Cores >= 4 && !slices.Contains([]int{0x45, 0x3d, 0x4e, 0x8e, 0xa6, 0x7d, 0x7e}, p.Model)
	var want []string
	add := func(m ...string) { want = append(want, m...) }
	pair := func(small, large string) {
		if big {
			add(large, small)
		} else {
			add(small, large)
		}
	}
	switch { // what these projects were developed and tested on
	case tr != nil && p.Laptop:
		add("MacBookPro16,2")
	case tr == routes["xe"]:
		add("iMac20,1")
	}
	if p.Laptop {
		switch c.Key {
		case "sandy":
			pair("MacBookPro8,1", "MacBookPro8,2")
		case "ivy":
			pair("MacBookPro10,2", "MacBookPro10,1")
		case "haswell":
			pair("MacBookPro11,1", "MacBookPro11,4")
		case "broadwell":
			pair("MacBookPro12,1", "MacBookPro11,4")
		case "skylake":
			pair("MacBookPro13,1", "MacBookPro13,3")
		case "kaby":
			pair("MacBookPro14,1", "MacBookPro14,3")
		case "coffee":
			pair("MacBookPro15,2", "MacBookPro15,1")
		case "coffee+", "comet-u62":
			if !big {
				add("MacBookPro16,3", "MacBookPro16,2")
			}
			add("MacBookPro16,1")
		case "ice":
			add("MacBookAir9,1", "MacBookPro16,2")
		}
		// Newer systems drop old models: move on to the next generations.
		if big {
			add("MacBookPro11,1", "MacBookPro11,4", "MacBookPro13,3", "MacBookPro14,3", "MacBookPro15,1", "MacBookPro16,1")
		} else {
			add("MacBookPro11,1", "MacBookPro12,1", "MacBookPro13,1", "MacBookPro14,1", "MacBookPro15,2", "MacBookPro16,2")
		}
	} else {
		if p.AMD || !igpu || c.Key == "rocket" || c.Key == "alder" {
			add("MacPro7,1", "iMacPro1,1")
		}
		one := func(blank, card string) {
			if dgpu {
				add(card, blank)
			} else {
				add(blank, card)
			}
		}
		switch c.Key {
		case "sandy":
			add("iMac12,2")
		case "ivy":
			one("iMac13,1", "iMac13,2")
		case "haswell":
			one("iMac14,4", "iMac15,1")
		case "broadwell":
			one("iMac16,2", "iMac17,1")
		case "skylake":
			add("iMac17,1")
		case "kaby":
			one("iMac18,1", "iMac18,3")
		case "coffee":
			add("iMac19,1")
		case "comet":
			if p.Cores >= 10 {
				add("iMac20,2")
			}
			add("iMac20,1")
		}
		if old := map[string]bool{"sandy": true, "ivy": true, "haswell": true, "broadwell": true}; old[c.Key] && dgpu && v.Major >= 13 {
			add("MacPro7,1")
		}
		one("iMac14,4", "iMac15,1")
		one("iMac16,2", "iMac17,1")
		one("iMac18,1", "iMac18,3")
		add("iMac19,1", "iMac20,1", "MacPro7,1", "iMacPro1,1")
	}
	fit := macModels(p.Laptop, v.Darwin, v.Major)
	for _, m := range want {
		if slices.Contains(fit, m) {
			return m
		}
	}
	return want[0]
}

// unzip copies the files under each prefix of z into dir.
func unzip(z *zip.Reader, dir string, pick func(name string) (dest string, ok bool)) error {
	for _, f := range z.File {
		rel, ok := pick(f.Name)
		if !ok || !f.Mode().IsRegular() {
			continue
		}
		if !filepath.IsLocal(rel) || strings.Contains(rel, "\\") {
			return fmt.Errorf("unsafe path in archive: %s", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err == nil {
			err = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, rel), b, 0o644)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// build writes a complete EFI folder for v into dir, which must not exist
// yet. step reports progress.
func (p *PC) build(v macVer, choices map[string]string, dir string, st *Store, step func(n, of int, what T)) (*Stage, error) {
	parts, blocked := p.evaluate(v)
	if blocked {
		for _, x := range parts {
			if x.Status == "bad" {
				return nil, tErr(x.Text)
			}
		}
	}
	s, err := p.configure(v)
	if err != nil {
		return nil, err
	}
	asked := choices
	shown := strings.Fields(option("args").get(s)) // what the choices page showed
	s.Store, s.Dir = st, filepath.Join(dir, "OC")
	c, _, _ := p.chip()

	step(0, 1, T{"تنزيل OpenCore " + ocVersion, "Downloading OpenCore " + ocVersion})
	b, err := st.file(ocURL, ocSHA)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	drivers := map[string]bool{}
	hfs, sha := "HfsPlus.efi", hfsSHA
	for _, d := range entries(sub(s.Cfg, "UEFI"), "Drivers") {
		drivers[str(d, "Path")] = true
	}
	if drivers["HfsPlusLegacy.efi"] {
		hfs, sha = "HfsPlusLegacy.efi", hfsOldSHA
	}
	if err := unzip(z, dir, func(n string) (string, bool) {
		rel, ok := strings.CutPrefix(n, "X64/EFI/")
		d, isDriver := strings.CutPrefix(rel, "OC/Drivers/")
		return rel, ok && !strings.HasPrefix(rel, "OC/Tools/") && (!isDriver || drivers[d])
	}); err != nil {
		return nil, err
	}
	h, err := st.file(hfsBase+hfs, sha)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "Drivers", hfs), h, 0o644); err != nil {
		return nil, err
	}
	for _, d := range []string{"ACPI", "Kexts", "Drivers", "Resources"} {
		if err := os.MkdirAll(filepath.Join(s.Dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	s.say("OpenCore %s الرسمي مع الدرايفرات: %s و OpenRuntime و ResetNvramEntry", "Official OpenCore %s with the drivers %s, OpenRuntime and ResetNvramEntry", ocVersion, hfs)

	if err := p.tables(s, c); err != nil {
		return nil, err
	}
	list := p.recipe(s, c)
	params := Params{}
	if cd := s.F.codec(); cd != nil {
		params.Codec = cd.ID
		fmt.Sscan(argValue(s, "alcid"), &params.Layout)
	}
	for i, id := range list {
		f := fixes[id]
		step(i+1, len(list)+1, f.Title)
		if err := f.EFI(s, params); err != nil {
			if t, ok := err.(tErr); ok {
				return nil, tErr{f.Title.Ar + ": " + t.Ar, f.Title.En + ": " + t.En}
			}
			return nil, fmt.Errorf("%s: %w", f.Title.En, err)
		}
	}
	// The builder's own graphics choices win over what single fixes set.
	if s.option("no-dgpu") == "on" && !p.hideCards(s.F) {
		s.setBootArgs(isArg("-wegnoegpu"))
	}
	s.say("موديل الماك: %s", "Mac model: %s", str(sub(s.Cfg, "PlatformInfo", "Generic"), "SystemProductName"))
	if v, ok := choices["args"]; ok {
		// Fixes add arguments the page could not show yet, such as the one an
		// AMD card needs. They stay unless the user gave their own value.
		mine := strings.Fields(v)
		for _, x := range strings.Fields(option("args").get(s)) {
			key, _, _ := strings.Cut(x, "=")
			if !slices.Contains(shown, x) && !slices.ContainsFunc(mine, isArg(key)) {
				mine = append(mine, x)
			}
		}
		choices = maps.Clone(choices)
		choices["args"] = strings.Join(mine, " ")
	}
	if err := s.setOptions(choices); err != nil {
		return nil, err
	}
	s.repair()
	if v := strings.Join(s.bootArgs(), " "); v != "" {
		s.say("boot-args: \u2066%s\u2069", "boot-args: %s", v)
	}
	if bl := s.blockers(); len(bl) > 0 {
		return nil, tErr(bl[0])
	}
	if err := s.save(); err != nil {
		return nil, err
	}
	r := p.record(s, c, v, parts)
	r.Choices = asked
	j, _ := json.MarshalIndent(r, "", " ")
	return s, os.WriteFile(filepath.Join(s.Dir, recordName), j, 0o644)
}

func (p *PC) record(s *Stage, c chip, v macVer, parts []Part) Record {
	r := Record{App: appVersion, Know: know.Date, Date: time.Now().Format("2006-01-02"), MacOS: v.ID, OpenCore: ocVersion, Machine: s.F.Machine, CPU: p.CPU, Chip: c.Name,
		Laptop: p.Laptop, RAM: p.RAM, Options: map[string]string{}, Compat: parts}
	for _, l := range s.Log {
		if !strings.Contains(l.En, "already there and enabled") {
			r.Added = append(r.Added, l)
		}
	}
	for _, x := range p.PCI {
		switch x.Class >> 16 {
		case 1, 2, 3, 4, 0x0c, 0x0d, 0xff:
			r.Devices = append(r.Devices, strings.TrimSpace(x.ID()+" "+x.Name+" "+x.Path))
		}
	}
	for _, id := range p.Codecs {
		r.Devices = append(r.Devices, fmt.Sprintf("audio codec %08x", id))
	}
	for _, o := range s.optionViews() {
		r.Options[o.ID] = o.Value
	}
	return r
}

// tables adds the ACPI tables, written with this machine's device names.
func (p *PC) tables(s *Stage, c chip) error {
	if len(p.Tables) == 0 {
		return tErr{"معرفتش أقرا جداول ACPI بتاعة الجهاز، ومن غيرها الـ EFI ممكن مايقومش. اقفل البرنامج وافتحه تاني.",
			"This machine's ACPI tables could not be read, and an EFI made without them may not boot. Close the app and open it again."}
	}
	m := readACPI(p.Tables...)
	put := func(name string, b []byte, ar, en string) error {
		if b == nil {
			return nil
		}
		if err := s.addSSDT("SSDT-"+name+".aml", b); err != nil {
			return err
		}
		s.Log[len(s.Log)-1] = T{"SSDT-" + name + ": " + ar, "SSDT-" + name + ": " + en}
		return nil
	}
	var patches []dict
	ec, ps := m.ssdtEC(p.Laptop)
	patches = append(patches, ps...)
	if err := put("EC", ec, "متحكم EC بالاسم اللي ماك محتاجه", "the EC device under the name macOS looks for"); err != nil {
		return err
	}
	if c.Key != "sandy" && c.Key != "ivy" {
		if err := put("USBX", usbxAML, "طاقة منافذ USB", "USB port power"); err != nil {
			return err
		}
	}
	if p.AMD {
		if m.cpu() == "" {
			if err := put("CPUR", m.ssdtCPU(p.Threads, false), "تعريف أنوية المعالج بالطريقة اللي ماك بيفهمها", "the processor cores listed the way macOS reads them"); err != nil {
				return err
			}
		}
	} else {
		if c.Key != "sandy" && c.Key != "ivy" {
			if err := put("PLUG", m.ssdtPlug(p.Threads), "إدارة طاقة المعالج", "processor power management"); err != nil {
				return err
			}
		}
		if err := put("RTC", m.ssdtRTC(), "تشغيل ساعة النظام اللي ماك محتاجها", "the system clock macOS needs"); err != nil {
			return err
		}
	}
	if p.pmc() {
		if err := put("PMC", m.ssdtPMC(), "تشغيل NVRAM على لوحات Intel 300", "working NVRAM on Intel 300-series boards"); err != nil {
			return err
		}
	}
	if p.Laptop {
		gpu := m.child(0x20000)
		if err := put("PNLF", ssdtPNLF(gpu), "التحكم في إضاءة الشاشة", "backlight control"); err != nil {
			return err
		}
		if fix, _ := padFix(s.F); fix != "" {
			if err := put("XOSI", xosiAML, "تشغيل التاتش باد I2C زي ما بيشتغل مع الويندوز", "wakes the I2C touchpad the way Windows does"); err != nil {
				return err
			}
			patches = append(patches, acpiPatch("_OSI to XOSI", "_OSI", "XOSI", nil))
		}
	}
	// Ivy Bridge processors on 6-series boards, and Sandy Bridge on 7-series,
	// need their management engine under the other generation's ID.
	if c.Key == "sandy" || c.Key == "ivy" {
		if err := put("IMEI", m.ssdtIMEI(), "تعريف متحكم IMEI لكارت الشاشة", "the management engine that Intel graphics need"); err != nil {
			return err
		}
		if lpc := p.lpc(); lpc != nil {
			six := lpc.Device>>8 == 0x1c
			switch {
			case c.Key == "ivy" && six:
				s.props("PciRoot(0x0)/Pci(0x16,0x0)", map[string]string{"device-id": "3A1E0000"})
			case c.Key == "sandy" && !six:
				s.props("PciRoot(0x0)/Pci(0x16,0x0)", map[string]string{"device-id": "3A1C0000"})
			}
		}
	}
	setEntries(sub(s.Cfg, "ACPI"), "Patch", patches)
	return nil
}

func (p *PC) lpc() *PCI {
	for _, x := range p.PCI {
		if x.Vendor == 0x8086 && x.Class>>8 == 0x0601 {
			return &x
		}
	}
	return nil
}

// pmc tells whether the board is one of the "true" 300-series, whose NVRAM
// is hidden from macOS.
func (p *PC) pmc() bool {
	x := p.lpc()
	return x != nil && x.Device >= 0xa303 && x.Device <= 0xa30e
}

// recipe lists the fixes this machine gets, in order.
func (p *PC) recipe(s *Stage, c chip) []string {
	f := s.F
	out := []string{"base"}
	_, tr := f.trial()
	if tr == routes["xe"] {
		out = append(out, "xe")
	}
	if tr != nil && tr.Key != "xe" && len(tr.Kexts) > 0 || len(f.solved()) > 0 {
		out = append(out, "know")
	}
	add := func(ok bool, id ...string) {
		if ok {
			out = append(out, id...)
		}
	}
	work, _ := p.screens(f)
	for _, g := range work {
		k, _, _ := gpuKind(g)
		add(g.Vendor == 0x8086, "igpu")
		add(k == "spoof" && g.Path != "", "gpu-spoof")
		add(k == "ok" && navi(g), "navi")
	}
	if g := f.intelGPU(); g != nil && p.Laptop {
		gen, _, _ := intelGPU(g.Device)
		add(gen == "Ice Lake", "igfx-icl")
		add(p.ScreenW >= 3000 && drives(*g, s.Darwin) && s.Darwin >= 17, "igfx-mlr")
	}
	if f.codec() != nil {
		add(s.Darwin < 25, "audio")
		add(s.Darwin >= 25, "audio-26")
	}
	if p.Laptop {
		add(true, "battery", "keyboard", "brightness-keys")
		fix, _ := padFix(f)
		add(fix != "", fix)
	}
	for _, e := range f.pci(0x0200) {
		if k := ethKext(e); k != "" {
			add(true, "ethernet-"+strings.ToLower(k))
		}
	}
	for _, w := range f.pci(0x0280) {
		add(w.Vendor == 0x8086, "wifi-intel")
		add(w.Vendor == 0x14e4 && isID(w.Device, "4331 4353 4357 43A0 43A3 43B1 43B2 43BA"), "wifi-broadcom")
	}
	bt := btFix(f)
	add(bt != "", bt)
	add(len(f.pci(0x0108)) > 0 && s.Darwin >= 18, "nvme")
	add(p.AMD, "amd-patches")
	add(p.AMD && c.Key == "zen", "amd-power")
	add(!p.AMD, "sensors")
	model := str(sub(s.Cfg, "PlatformInfo", "Generic"), "SystemProductName")
	add(model == "MacPro7,1", "memory-warning")
	add(s.Darwin >= 21 && t2(model), "ota")
	add(p.AMD && model == "MacPro7,1" && s.Darwin >= 21, "mce")
	add(true, "usb-ports")
	return slices.Compact(out)
}

func init() {
	fixes["base"] = Fix{Title: T{"الأساسيات", "Essentials"}, EFI: func(s *Stage, p Params) error {
		if _, tr := s.F.trial(); tr != nil || s.ownGraphics() != "" { // WhateverGreen would fight the outside driver
			return kextFix("Lilu.kext", "VirtualSMC.kext")(s, p)
		}
		return kextFix("Lilu.kext", "VirtualSMC.kext", "WhateverGreen.kext")(s, p)
	}}
	fixes["xe"] = Fix{Title: T{"تشغيل كارت Intel Xe (WhateverXe)", "Run Intel Xe graphics (WhateverXe)"}, Test: true, EFI: fixXe}
	fixes["usb-ports"] = Fix{Title: T{"تشغيل منافذ USB قبل الخريطة", "USB ports before mapping"}, EFI: kextFix("USBToolBox.kext", "UTBDefault.kext")}
	fixes["add-local"] = Fix{Title: T{"تسجيل الكيكستات اللي ضفتها بنفسك", "Register kexts you added yourself"}, EFI: func(s *Stage, _ Params) error {
		l := s.strangers()
		if len(l) == 0 {
			return tErr{"كل الكيكستات اللي في فولدر Kexts متسجلة بالفعل", "Every kext in the Kexts folder is already registered"}
		}
		for _, k := range l {
			if err := s.enableEntry(k); err != nil {
				return tErr{k + ": ملف Info.plist ناقص أو تالف", k + ": its Info.plist is missing or damaged"}
			}
			s.say("تسجيل %s", "Register %s", k)
		}
		if own := s.ownGraphics(); own != "" {
			s.disable(T{"ماينفعش مع " + own, "cannot run together with " + own}, "WhateverGreen.kext")
		}
		if s.hasKext("UTBMap.kext") { // the real port map takes over from the stand-in
			s.disable(T{"خريطة المنافذ الحقيقية بقت موجودة", "the real port map is in place"}, "UTBDefault.kext")
		}
		return nil
	}}
	fixes["mce"] = Fix{Title: T{"منع انهيار MacPro7,1 على AMD", "Stop MacPro7,1 panics on AMD"}, EFI: func(s *Stage, _ Params) error {
		if !s.F.AMD {
			return tErr{"الإصلاح ده لمعالجات AMD بس", "This fix is only for AMD processors"}
		}
		p := filepath.Join(s.Dir, "Kexts", noMCE, "Contents/Info.plist")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, noMCEPlist, 0o644); err != nil {
			return err
		}
		s.Changed["Kexts/"+noMCE] = true
		s.say("إضافة %s", "Add %s", noMCE)
		return s.enableEntry(noMCE)
	}}
}

// strangers lists kexts that sit in the Kexts folder but not in config.plist.
func (s *Stage) strangers() (out []string) {
	es, _ := os.ReadDir(filepath.Join(s.Dir, "Kexts"))
	for _, e := range es {
		n := e.Name()
		if e.IsDir() && strings.HasSuffix(strings.ToLower(n), ".kext") && !strings.HasPrefix(n, ".") &&
			!slices.ContainsFunc(s.kexts(), func(k dict) bool { return strings.EqualFold(str(k, "BundlePath"), n) }) {
			out = append(out, n)
		}
	}
	return
}

// noMCE claims the devices that Apple's Intel error reporter would crash on.
// It has no code, only a property list.
const noMCE = "HackFixNoMCE.kext"

//go:embed data/HackFixNoMCE.plist
var noMCEPlist []byte

func readRecord(ocDir string) (*Record, error) {
	b, err := os.ReadFile(filepath.Join(ocDir, recordName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r := &Record{}
	return r, json.Unmarshal(b, r)
}
