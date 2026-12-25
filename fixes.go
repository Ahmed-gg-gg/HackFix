package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"howett.net/plist"
)

type Params struct {
	Codec  uint32 `json:"codec"`
	Layout int    `json:"layout"`
}

// Fix either changes the EFI folder (EFI set) or the running system (Live
// set). Test marks fixes that lean on young third-party projects.
type Fix struct {
	Title T
	EFI   func(*Stage, Params) error
	Live  func(*App) error
	Test  bool
	Can   func(*App) bool // whether Live has something to do here; nil means always
	Warn  T               // said before Live runs, which then waits for a yes
	Back  bool            // Live is undone when it did not help
}

//go:embed data/SSDT-GPRW.aml
var gprwAML []byte

//go:embed data/SSDT-UPRW.aml
var uprwAML []byte

//go:embed data/SSDT-USBX.aml
var usbxAML []byte

//go:embed data/SSDT-PMC.aml
var pmcAML []byte

//go:embed data/SSDT-PLUG.aml
var plugAML []byte

func isArg(names ...string) func(string) bool {
	return func(a string) bool {
		for _, n := range names {
			if a == n || strings.HasPrefix(a, n+"=") {
				return true
			}
		}
		return false
	}
}

func kextFix(names ...string) func(*Stage, Params) error {
	return func(s *Stage, _ Params) error {
		for _, n := range names {
			if err := s.addKext(n); err != nil {
				return err
			}
		}
		return nil
	}
}

// argFix sets boot arguments that WhateverGreen understands.
func argFix(add ...string) func(*Stage, Params) error {
	return func(s *Stage, p Params) error {
		if err := s.addGreen(); err != nil {
			return err
		}
		drop := []string{}
		for _, a := range add {
			n, _, _ := strings.Cut(a, "=")
			drop = append(drop, n)
		}
		s.setBootArgs(isArg(drop...), add...)
		return nil
	}
}

func quirkFix(section, name string, v bool) func(*Stage, Params) error {
	return func(s *Stage, _ Params) error { s.quirk(section, name, v); return nil }
}

func ssdtFix(device string, data []byte) func(*Stage, Params) error {
	return func(s *Stage, _ Params) error { return s.addOnce(device, "SSDT-"+device+".aml", data) }
}

func (s *Stage) quirk(section, name string, v bool) {
	q := sub(s.Cfg, section, "Quirks")
	if q[name] != v {
		q[name] = v
		s.say("%s › Quirks › %s = %t", "%s › Quirks › %s = %t", section, name, v)
	}
}

// security sets one value under Misc › Security.
func (s *Stage) security(name string, v any) {
	d := sub(s.Cfg, "Misc", "Security")
	if d[name] != v {
		d[name] = v
		s.say("Misc › Security › %s = %v", "Misc › Security › %s = %v", name, v)
	}
}

// minKernel limits a kext to the macOS versions it was written for.
func (s *Stage) minKernel(bundle, v string) {
	for _, e := range s.kexts() {
		if strings.EqualFold(str(e, "BundlePath"), bundle) && cmpv(parseVer(str(e, "MinKernel")), parseVer(v)) < 0 {
			e["MinKernel"] = v
		}
	}
}

// disable turns off matching kext entries and says why.
func (s *Stage) disable(why T, names ...string) {
	for _, e := range s.kexts() {
		b := str(e, "BundlePath")
		if on(e) && slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(filepath.Base(b), n) }) {
			e["Enabled"] = false
			s.say("تعطيل %s: "+why.Ar, "Disable %s: "+why.En, filepath.Base(b))
		}
	}
}

// restrictEvents adds features to RestrictEvents' revpatch argument.
func restrictEvents(s *Stage, p Params, features ...string) error {
	if err := kextFix("Lilu.kext", "RestrictEvents.kext")(s, p); err != nil {
		return err
	}
	if len(features) == 0 {
		return nil
	}
	have := []string{"auto"}
	for _, a := range s.bootArgs() {
		if v, ok := strings.CutPrefix(a, "revpatch="); ok {
			have = strings.Split(v, ",")
		}
	}
	for _, f := range features {
		if !slices.Contains(have, f) {
			have = append(have, f)
		}
	}
	s.setBootArgs(isArg("revpatch"), "revpatch="+strings.Join(have, ","))
	return nil
}

var fixes = map[string]Fix{
	// Display
	"igpu":         {Title: T{"ظبط تسريع كارت Intel", "Set up Intel graphics acceleration"}, EFI: fixIGPU},
	"disable-dgpu": {Title: T{"إخفاء كارت الشاشة اللي مالوش تعريف", "Hide the unsupported graphics card"}, EFI: fixDGPU},
	"gpu-spoof":    {Title: T{"تشغيل كارت AMD برقم كارت مدعوم", "Run the AMD card under a supported ID"}, EFI: fixSpoof},
	"navi":         {Title: T{"إصلاح الشاشة السودا مع كروت AMD Navi", "Fix the black screen on AMD Navi cards"}, EFI: argFix("agdpmod=pikera")},
	"igfx-wake":    {Title: T{"تنوير الشاشة بعد النوم (Intel)", "Bring the screen back after sleep (Intel)"}, EFI: argFix("igfxonln=1")},
	"igfx-blr":     {Title: T{"إصلاح إضاءة الشاشة (Intel جيل 7 لـ 10)", "Fix a stuck or black backlight (Intel 7th to 10th gen)"}, EFI: argFix("-igfxblr")},
	"igfx-4k":      {Title: T{"فتح دقة 4K على Intel", "Allow 4K on Intel graphics"}, EFI: argFix("-igfxmpc")},
	"igfx-mlr":     {Title: T{"منع الانهيار مع شاشة لابتوب 4K (Intel)", "Stop panics with a 4K laptop panel (Intel)"}, EFI: argFix("-igfxmlr")},
	"igfx-icl":     {Title: T{"ظبط كارت Ice Lake", "Set up Ice Lake graphics"}, EFI: argFix("-igfxcdc", "-igfxdvmt", "-igfxdbeo")},
	"dvmt": {Title: T{"تخطي نقص ذاكرة كارت Intel في الـ BIOS", "Work around low graphics memory in the BIOS (Intel)"}, EFI: func(s *Stage, p Params) error {
		if s.F.intelGPU() == nil {
			return tErr{"مفيش كارت شاشة Intel ظاهر في الجهاز ده", "No Intel GPU was found in this machine"}
		}
		if err := s.addGreen(); err != nil {
			return err
		}
		s.props(igpuPath, map[string]string{"framebuffer-patch-enable": "01000000", "framebuffer-stolenmem": "00003001", "framebuffer-fbmem": "00009000"})
		return nil
	}},
	"clean-vesa": {Title: T{"رجوع كارت الشاشة من وضع الأمان", "Leave graphics safe mode"}, EFI: func(s *Stage, _ Params) error {
		s.setBootArgs(isArg("-igfxvesa", "-radvesa", "-amd_no_dgpu_accel", "-x"))
		return nil
	}},
	"backlight": {Title: T{"تشغيل التحكم في الإضاءة", "Enable backlight control"}, EFI: func(s *Stage, p Params) error {
		if s.ownGraphics() == "" { // the others control the backlight themselves
			if err := s.addGreen(); err != nil {
				return err
			}
		}
		return s.addOnce("PNLF", "SSDT-PNLF.aml", pnlfAML)
	}},
	"brightness-keys": {Title: T{"تشغيل زراير الإضاءة", "Enable brightness keys"}, EFI: kextFix("Lilu.kext", "BrightnessKeys.kext")},

	// Audio
	"audio": {Title: T{"تشغيل الصوت", "Enable audio"}, EFI: func(s *Stage, p Params) error {
		if !validLayout(p) {
			return tErr{"اختار كارت الصوت والـ layout الأول", "Choose your audio codec and layout first"}
		}
		if err := kextFix("Lilu.kext", "AppleALC.kext")(s, p); err != nil {
			return err
		}
		s.setBootArgs(isArg("alcid"), fmt.Sprintf("alcid=%d", p.Layout))
		return nil
	}},
	"audio-26": {Title: T{"رجوع الصوت على macOS 26", "Bring audio back on macOS 26"}, Test: true, EFI: func(s *Stage, p Params) error {
		if s.Darwin < 25 {
			return tErr{"الإصلاح ده لـ macOS 26 بس", "This fix is only for macOS 26"}
		}
		if err := kextFix("Lilu.kext", "SimpleHDA.kext")(s, p); err != nil {
			return err
		}
		s.minKernel("SimpleHDA.kext", "25.0.0")
		s.disable(T{"بيتعارض مع SimpleHDA", "conflicts with SimpleHDA"}, "VoodooHDA.kext", "AppleHDADisabler.kext")
		s.quirk("Kernel", "DisableLinkeditJettison", true)
		if validLayout(p) {
			s.setBootArgs(isArg("alcid", "-shdavd"), fmt.Sprintf("alcid=%d", p.Layout))
		} else if !s.hasLayout() {
			// An enabled AppleALC forces the native mode, which needs a layout.
			s.disable(T{"الوضع العام مش محتاجه", "the generic mode does not need it"}, "AppleALC.kext")
			s.setBootArgs(isArg("-shdavd"), "-shdavd")
		}
		return nil
	}},

	// Battery and input
	"battery": {Title: T{"إظهار البطارية", "Show the battery"}, EFI: func(s *Stage, p Params) error {
		if !s.F.Laptop && s.F.Model != "" {
			return tErr{"ده كمبيوتر مكتبي من غير بطارية", "This is a desktop and has no battery"}
		}
		if s.hasKext("FakeSMC.kext") {
			return tErr{"عندك FakeSMC، ولازم يتبدل بـ VirtualSMC يدوي الأول", "You use FakeSMC; replace it with VirtualSMC by hand first"}
		}
		return kextFix("Lilu.kext", "VirtualSMC.kext", "SMCBatteryManager.kext", "ECEnabler.kext")(s, p)
	}},
	"keyboard": {Title: T{"تعريف الكيبورد والتاتش PS/2", "PS/2 keyboard and touchpad"}, EFI: addPS2},
	"touchpad-i2c": {Title: T{"تاتش باد I2C", "I2C touchpad"}, EFI: func(s *Stage, _ Params) error {
		if err := addI2C(s); err != nil {
			return err
		}
		return s.addKext("VoodooI2CHID.kext")
	}},
	"touchpad-elan": {Title: T{"تاتش باد ELAN (I2C)", "ELAN touchpad (I2C)"}, EFI: func(s *Stage, _ Params) error {
		if err := addI2C(s); err != nil {
			return err
		}
		return s.addKext("VoodooI2CELAN.kext")
	}},
	"touchpad-synaptics": {Title: T{"تاتش باد Synaptics (I2C)", "Synaptics touchpad (I2C)"}, EFI: func(s *Stage, _ Params) error {
		s.disable(T{"VoodooRMI بيقوم بدوره", "VoodooRMI replaces it"}, "VoodooI2CHID.kext")
		if err := s.addKext("VoodooRMI.kext", "VoodooInput.kext"); err != nil {
			return err
		}
		if err := addI2C(s); err != nil {
			return err
		}
		return s.addKext("VoodooRMI.kext", "RMII2C.kext")
	}},
	"touchpad-smbus": {Title: T{"تاتش باد Synaptics (SMBus)، زي ThinkPad", "Synaptics touchpad (SMBus), such as ThinkPads"}, EFI: func(s *Stage, p Params) error {
		if err := addPS2(s, p); err != nil {
			return err
		}
		if err := s.addKext("VoodooSMBus.kext"); err != nil {
			return err
		}
		return s.addKext("VoodooRMI.kext", "VoodooInput.kext", "RMISMBus.kext")
	}},

	// Network
	"ethernet-intelmausi":     {Title: T{"نت الكابل Intel", "Intel Ethernet"}, EFI: kextFix("IntelMausi.kext")},
	"ethernet-appleigb":       {Title: T{"نت الكابل Intel I210/I211/I350", "Intel I210/I211/I350 Ethernet"}, EFI: kextFix("AppleIGB.kext")},
	"ethernet-appleigc":       {Title: T{"نت الكابل Intel I225/I226", "Intel I225/I226 Ethernet"}, EFI: kextFix("AppleIGC.kext")},
	"ethernet-intellucy":      {Title: T{"نت الكابل Intel 10Gb", "Intel 10Gb Ethernet"}, EFI: kextFix("IntelLucy.kext")},
	"ethernet-realtekrtl8111": {Title: T{"نت الكابل Realtek", "Realtek Ethernet"}, EFI: kextFix("RealtekRTL8111.kext")},
	"ethernet-rtl812xlucy":    {Title: T{"نت الكابل Realtek 2.5Gb/5Gb", "Realtek 2.5Gb/5Gb Ethernet"}, EFI: kextFix("RTL812xLucy.kext")},
	"ethernet-atherose2200":   {Title: T{"نت الكابل Atheros/Killer", "Atheros/Killer Ethernet"}, EFI: kextFix("AtherosE2200Ethernet.kext")},
	"ethernet-aquantia":       {Title: T{"نت الكابل Aquantia 10Gb", "Aquantia 10Gb Ethernet"}, EFI: quirkFix("Kernel", "ForceAquantiaEthernet", true)},
	"en0": {Title: T{"تعريف نت الكابل كجزء من الجهاز", "Mark Ethernet as built-in"}, EFI: func(s *Stage, _ Params) error {
		for _, p := range s.F.pci(0x0200) {
			if p.Path != "" {
				s.props(p.Path, map[string]string{"built-in": "01"})
				return nil
			}
		}
		return errNoPath
	}},
	"wifi-intel":    {Title: T{"واي فاي Intel", "Intel Wi-Fi"}, EFI: kextFix("itlwm.kext")},
	"wifi-broadcom": {Title: T{"واي فاي Broadcom", "Broadcom Wi-Fi"}, Test: true, EFI: fixBroadcom},
	"bt-intel": {Title: T{"بلوتوث Intel", "Intel Bluetooth"}, EFI: func(s *Stage, p Params) error {
		k := []string{"Lilu.kext", "IntelBluetoothFirmware.kext"}
		if s.Darwin >= 21 {
			s.disable(T{"ممنوع مع macOS 12 والأحدث", "must not be used on macOS 12 and later"}, "IntelBluetoothInjector.kext")
			k = append(k, "IntelBTPatcher.kext", "BlueToolFixup.kext")
		} else {
			k = append(k, "IntelBluetoothInjector.kext")
		}
		if err := kextFix(k...)(s, p); err != nil {
			return err
		}
		if s.Darwin >= 25 {
			s.setBootArgs(isArg("-ibtcompatbeta"), "-ibtcompatbeta")
		}
		return nil
	}},
	"bt-broadcom": {Title: T{"بلوتوث Broadcom", "Broadcom Bluetooth"}, EFI: func(s *Stage, p Params) error {
		k := []string{"Lilu.kext", "BrcmFirmwareData.kext"}
		switch {
		case s.Darwin >= 21:
			s.disable(T{"ممنوع مع macOS 12 والأحدث", "must not be used on macOS 12 and later"}, "BrcmBluetoothInjector.kext", "BrcmBluetoothInjectorLegacy.kext")
			k = append(k, "BrcmPatchRAM3.kext", "BlueToolFixup.kext")
		case s.Darwin >= 19:
			k = append(k, "BrcmPatchRAM3.kext", "BrcmBluetoothInjector.kext")
		default:
			k = append(k, "BrcmPatchRAM2.kext")
		}
		return kextFix(k...)(s, p)
	}},

	// Sleep, USB and storage
	"instant-wake": {Title: T{"منع الجهاز يصحى أول ما ينام", "Stop waking right after sleep"}, EFI: fixInstantWake},
	"usbx":         {Title: T{"طاقة منافذ USB", "USB port power"}, EFI: ssdtFix("USBX", usbxAML)},
	"nvme":         {Title: T{"هارد NVMe: طاقة وثبات", "NVMe power and stability"}, EFI: kextFix("Lilu.kext", "NVMeFix.kext")},
	"trim":         {Title: T{"تشغيل TRIM لهارد SATA SSD", "Enable TRIM on SATA SSDs"}, EFI: quirkFix("Kernel", "ThirdPartyDrives", true)},
	"trim-boot": {Title: T{"تسريع الإقلاع مع هارد SSD", "Speed up boot with an SSD"}, EFI: func(s *Stage, _ Params) error {
		sub(s.Cfg, "Kernel", "Quirks")["SetApfsTrimTimeout"] = uint64(0)
		s.say("إلغاء تنضيف TRIM وقت الإقلاع", "Skip the TRIM pass at boot")
		return nil
	}},
	"sata": {Title: T{"إظهار هارد SATA", "Show a missing SATA drive"}, Test: true, EFI: func(s *Stage, _ Params) error {
		if err := s.addKext("CtlnaAHCIPort.kext"); err != nil {
			return err
		}
		s.minKernel("CtlnaAHCIPort.kext", "20.0.0")
		return nil
	}},
	"card-reader": {Title: T{"قارئ كروت Realtek", "Realtek card reader"}, Test: true,
		EFI: kextFix("Lilu.kext", "RealtekCardReader.kext", "RealtekCardReaderFriend.kext")},
	"card-sdhc":  {Title: T{"قارئ كروت SDHC", "SDHC card reader"}, Test: true, EFI: kextFix("EmeraldSDHC.kext")},
	"xhci-limit": {Title: T{"قفل XhciPortLimit", "Turn off XhciPortLimit"}, EFI: quirkFix("Kernel", "XhciPortLimit", false)},

	// System
	"ota": {Title: T{"إظهار تحديثات macOS", "Make macOS updates appear"}, EFI: func(s *Stage, p Params) error {
		if err := restrictEvents(s, p, "sbvmm"); err != nil {
			return err
		}
		s.security("SecureBootModel", "Disabled")
		return nil
	}},
	"memory-warning": {Title: T{"إخفاء رسالة الرامات (MacPro7,1)", "Hide the memory warning (MacPro7,1)"}, EFI: func(s *Stage, p Params) error { return restrictEvents(s, p) }},
	"cpu-name": {Title: T{"اسم المعالج الصحيح في About This Mac", "Real processor name in About This Mac"}, EFI: func(s *Stage, p Params) error {
		if err := restrictEvents(s, p, "cpuname"); err != nil {
			return err
		}
		s.setBootArgs(isArg("revcpu"), "revcpu=1")
		return nil
	}},
	"feature-unlock": {Title: T{"Sidecar و AirPlay على موديلات قديمة", "Sidecar and AirPlay on older models"}, EFI: kextFix("Lilu.kext", "FeatureUnlock.kext")},
	"cryptex":        {Title: T{"دعم معالج من غير AVX2 (macOS 13 والأحدث)", "Support a CPU without AVX2 (macOS 13 and later)"}, EFI: kextFix("Lilu.kext", "CryptexFixup.kext")},
	"sensors": {Title: T{"قراءة الحرارة والمراوح", "Temperature and fan readings"}, EFI: func(s *Stage, p Params) error {
		if s.F.AMD {
			return addAMDPower(s, p)
		}
		k := []string{"Lilu.kext", "VirtualSMC.kext", "SMCProcessor.kext"}
		if strings.HasPrefix(s.F.Machine, "Dell") && s.F.Laptop {
			k = append(k, "SMCDellSensors.kext")
		} else if !s.F.Laptop {
			k = append(k, "SMCSuperIO.kext")
		}
		return kextFix(k...)(s, p)
	}},
	"amd-power":    {Title: T{"طاقة وحرارة معالج Ryzen", "Ryzen power and temperature"}, EFI: addAMDPower},
	"amd-patches":  {Title: T{"تحديث باتشات معالج AMD", "Refresh the AMD processor patches"}, Test: true, EFI: fixAMDPatches},
	"tsc-sync":     {Title: T{"مزامنة توقيت أنوية المعالج", "Synchronise the CPU clocks"}, EFI: kextFix("Lilu.kext", "CpuTscSync.kext")},
	"plug":         {Title: T{"إدارة طاقة معالج Intel", "Intel CPU power management"}, EFI: ssdtFix("PLUG", plugAML)},
	"pmc":          {Title: T{"تشغيل NVRAM على لوحات Intel 300", "Enable NVRAM on Intel 300-series boards"}, EFI: ssdtFix("PMC", pmcAML)},
	"rtc":          {Title: T{"منع الـ BIOS يرجع لإعدادات المصنع", "Stop the BIOS resetting itself"}, EFI: quirkFix("Kernel", "DisableRtcChecksum", true)},
	"shutdown-usb": {Title: T{"قفل كهربا الـ USB وقت الـ Shut Down", "Cut USB power at shutdown"}, EFI: fixShutdown},
	"dell-keys":    {Title: T{"وضع كيبورد Dell", "Keyboard mode for Dell"}, EFI: fixDellKeys},
	"boot-entry": {Title: T{"تسجيل OpenCore في قايمة الـ BIOS", "Register OpenCore in the BIOS boot list"}, EFI: func(s *Stage, _ Params) error {
		b := sub(s.Cfg, "Misc", "Boot")
		b["LauncherOption"], b["LauncherPath"] = "Full", "Default"
		s.say("Misc › Boot › %s = %v", "Misc › Boot › %s = %v", "LauncherOption", "Full")
		return nil
	}},
	"power-panic": {Title: T{"منع الانهيار وقت النوم أو القفل", "Stop panics while sleeping or shutting down"}, EFI: quirkFix("Kernel", "PowerTimeoutKernelPanic", true)},
	"conflicts": {Title: T{"قفل الكيكستات المتعارضة", "Turn off conflicting kexts"}, EFI: func(s *Stage, _ Params) error {
		for _, c := range s.conflicts() {
			s.disable(c.why, c.kext)
		}
		return nil
	}},
	"show-disks": {Title: T{"إظهار كل الأقراص في قايمة الإقلاع", "Show every disk in the boot menu"}, EFI: func(s *Stage, _ Params) error {
		s.security("ScanPolicy", uint64(0))
		return nil
	}},
	"vault": {Title: T{"قفل Vault", "Turn Vault off"}, EFI: func(s *Stage, _ Params) error { s.security("Vault", "Optional"); return nil }},
	"secure-boot-off": {Title: T{"قفل SecureBootModel", "Turn SecureBootModel off"}, EFI: func(s *Stage, _ Params) error {
		s.security("SecureBootModel", "Disabled")
		return nil
	}},
	"npci": {Title: T{"تخطي الوقوف عند PCI configuration", "Get past PCI configuration"}, EFI: func(s *Stage, _ Params) error {
		s.setBootArgs(isArg("npci"), "npci=0x3000")
		return nil
	}},
	"usb-handoff": {Title: T{"تشغيل USB وقت الإقلاع", "Make USB work during boot"}, EFI: quirkFix("UEFI", "ReleaseUsbOwnership", true)},
	"windows-smbios": {Title: T{"إخفاء بيانات الماك عن الويندوز", "Hide the Mac identity from Windows"}, EFI: func(s *Stage, _ Params) error {
		sub(s.Cfg, "PlatformInfo")["UpdateSMBIOSMode"] = "Custom"
		s.quirk("Kernel", "CustomSMBIOSGuid", true)
		s.say("بيانات الماك هتظهر لماك بس", "Mac identity is shown to macOS only")
		return nil
	}},
	"clean-boot": {Title: T{"إقلاع نظيف من غير كلام", "Clean boot screen"}, EFI: func(s *Stage, _ Params) error {
		s.setBootArgs(isArg("-v", "debug", "keepsyms"))
		return nil
	}},
	"verbose": {Title: T{"إظهار كلام الإقلاع عشان نعرف المشكلة", "Show boot text to find the fault"}, EFI: func(s *Stage, _ Params) error {
		s.setBootArgs(isArg("-v", "debug", "keepsyms"), "-v", "keepsyms=1", "debug=0x100")
		return nil
	}},
	"update-kexts": {Title: T{"تحديث الكيكستات", "Update kexts"}, EFI: updateKexts},
	"repair":       {Title: T{"تصليح config.plist", "Repair config.plist"}, EFI: func(*Stage, Params) error { return nil }},
}

func init() {
	for _, m := range []map[string]Fix{liveFixes, soundFixes} {
		for id, f := range m {
			fixes[id] = f
		}
	}
}

func addPS2(s *Stage, _ Params) error {
	return s.addKext("VoodooPS2Controller.kext", "VoodooPS2Keyboard.kext", "VoodooPS2Mouse.kext", "VoodooPS2Trackpad.kext", "VoodooInput.kext")
}

func addI2C(s *Stage) error {
	return s.addKext("VoodooI2C.kext", "VoodooGPIO.kext", "VoodooI2CServices.kext", "VoodooInput.kext")
}

func addAMDPower(s *Stage, p Params) error {
	if !s.F.AMD {
		return tErr{"الإصلاح ده لمعالجات AMD بس", "This fix is only for AMD processors"}
	}
	return kextFix("Lilu.kext", "VirtualSMC.kext", "AMDRyzenCPUPowerManagement.kext", "SMCAMDProcessor.kext")(s, p)
}

// fixBroadcom follows the instructions of SimpleBCM on macOS 14 and later,
// and of AirportBrcmFixup before that.
func fixBroadcom(s *Stage, p Params) error {
	own := false // cards Apple itself shipped need no ID patching
	for _, w := range s.F.pci(0x0280) {
		own = own || w.Vendor == 0x14e4 && (w.Device == 0x43a0 || w.Device == 0x43ba)
	}
	if s.Darwin >= 23 {
		if err := s.addKext("SimpleBCM.kext"); err != nil {
			return err
		}
		s.minKernel("SimpleBCM.kext", "23.0.0")
		s.disable(T{"موجود جوه SimpleBCM", "SimpleBCM includes it"}, "IOSkywalkFamily.kext", "IO80211FamilyLegacy.kext", "AirPortBrcmNIC.kext")
		for _, e := range entries(sub(s.Cfg, "Kernel"), "Block") {
			if on(e) && str(e, "Identifier") == "com.apple.iokit.IOSkywalkFamily" {
				e["Enabled"] = false
				s.say("إلغاء حظر IOSkywalkFamily", "Stop blocking IOSkywalkFamily")
			}
		}
	}
	if own {
		return nil
	}
	if err := s.addKext("Lilu.kext"); err != nil {
		return err
	}
	return s.addKext("AirportBrcmFixup.kext", "AirPortBrcmNIC_Injector.kext")
}

// wakeMethod returns the DSDT method that announces USB wake events, with
// the exact bytes to rename. The two never both change: they share a name.
func (f *Facts) wakeMethod() (name string, find []byte) {
	if bytes.Contains(f.DSDT, []byte("XPRW")) {
		return "", nil // already renamed
	}
	for _, m := range []string{"GPRW\x02", "UPRW\x02\x70\x12"} {
		if bytes.Contains(f.DSDT, []byte(m)) {
			return m[:4], []byte(m)
		}
	}
	return "", nil
}

func fixInstantWake(s *Stage, _ Params) error {
	name, find := s.F.wakeMethod()
	data := gprwAML
	switch name {
	case "":
		return tErr{"الجهاز ده مش من النوع اللي الإصلاح ده بيشتغل معاه، أو الإصلاح موجود بالفعل", "This firmware doesn't use the method this fix changes, or the fix is already in place"}
	case "UPRW":
		data = uprwAML
	}
	if err := s.addSSDT("SSDT-"+name+".aml", data); err != nil {
		return err
	}
	acpi := sub(s.Cfg, "ACPI")
	l := entries(acpi, "Patch")
	for _, e := range l {
		if b, _ := e["Find"].([]byte); bytes.Equal(b, find) {
			e["Enabled"] = true
			return nil
		}
	}
	to := append([]byte("X"), find[1:]...)
	setEntries(acpi, "Patch", append(l, dict{"Base": "", "BaseSkip": uint64(0), "Comment": "HackFix: " + name + " to XPRW", "Count": uint64(0),
		"Enabled": true, "Find": find, "Limit": uint64(0), "Mask": []byte{}, "OemTableId": []byte{}, "Replace": to, "ReplaceMask": []byte{},
		"Skip": uint64(0), "TableLength": uint64(0), "TableSignature": []byte("DSDT")}))
	s.say("تغيير اسم %s إلى XPRW", "Rename %s to XPRW", name)
	return nil
}

const (
	amdURL = "https://raw.githubusercontent.com/AMD-OSX/AMD_Vanilla/eaf52ef292abf4ebec899df6d48626569ba50cc6/patches.plist"
	amdSHA = "4bc820109b3d020c3c547fa23c49e0098e4f4a2c625ed6184dd54e390e84e1ab"
)

func amdPatch(e dict) bool {
	c := str(e, "Comment")
	for _, a := range []string{"algrey", "Goldfish64", "XLNC", "CaseySJ", "Shaneee", "Visual |", "Zormeister"} {
		if strings.Contains(c, a) {
			return true
		}
	}
	return false
}

// fixAMDPatches swaps the AMD kernel patches for the current set, keeping
// which optional ones the user had on, and fills in the core count.
func fixAMDPatches(s *Stage, _ Params) error {
	if !s.F.AMD {
		return tErr{"الإصلاح ده لمعالجات AMD بس", "This fix is only for AMD processors"}
	}
	if s.F.Cores < 1 || s.F.Cores > 128 {
		return tErr{"معرفتش عدد أنوية المعالج", "The number of processor cores is unknown"}
	}
	b, err := s.Store.file(amdURL, amdSHA)
	if err != nil {
		return err
	}
	var fresh dict
	if _, err := plist.Unmarshal(b, &fresh); err != nil {
		return err
	}
	k := sub(s.Cfg, "Kernel")
	was := map[string]bool{}
	key := func(e dict) string { return fmt.Sprintf("%x|%x", e["Find"], e["Replace"]) }
	keep := []dict{}
	for _, e := range entries(k, "Patch") {
		if amdPatch(e) {
			was[key(e)] = on(e)
		} else {
			keep = append(keep, e)
		}
	}
	add := entries(sub(fresh, "Kernel"), "Patch")
	for _, e := range add {
		if v, ok := was[key(e)]; ok {
			e["Enabled"] = v
		}
		if r, _ := e["Replace"].([]byte); strings.Contains(str(e, "Comment"), "cpuid_cores_per_package") && len(r) > 1 {
			r[1] = byte(s.F.Cores)
		}
	}
	setEntries(k, "Patch", append(add, keep...))
	s.quirk("Kernel", "ProvideCurrentCpuInfo", true)
	s.say("باتشات AMD الجديدة: %d، وعدد الأنوية %d", "New AMD patches: %d, core count %d", len(add), s.F.Cores)
	return nil
}

// hasLayout reports whether the EFI already names an audio layout.
func (s *Stage) hasLayout() bool {
	for _, a := range s.bootArgs() {
		if v, ok := strings.CutPrefix(a, "alcid="); ok && v != "0" && v != "" {
			return true
		}
	}
	// OpenCore's sample file carries a layout for a path that many machines
	// don't have, so only the real sound device counts.
	for _, p := range s.F.pci(0x0403) {
		d, _ := sub(s.Cfg, "DeviceProperties", "Add")[p.Path].(dict)
		b, _ := d["layout-id"].([]byte)
		if len(bytes.Trim(b, "\x00")) > 0 {
			return true
		}
	}
	return false
}

func validLayout(p Params) bool {
	for _, c := range codecs {
		if c.ID == p.Codec {
			for _, l := range c.Layouts {
				if l.ID == p.Layout {
					return true
				}
			}
		}
	}
	return false
}

func updateKexts(s *Stage, _ Params) error {
	idx, err := s.Store.index()
	if err != nil {
		return err
	}
	n := 0
	for _, e := range s.kexts() {
		b := str(e, "BundlePath")
		src, ok := catalog[b]
		if !ok || !on(e) || noUpdate[b] {
			continue
		}
		info, err := readPlist(filepath.Join(s.Dir, "Kexts", b, "Contents/Info.plist"))
		if err != nil {
			continue
		}
		have, latest := str(info, "CFBundleShortVersionString"), idx[src.Product].Version
		if v := str(info, "CFBundleVersion"); cmpv(parseVer(v), parseVer(have)) > 0 {
			have = v
		}
		if cmpv(parseVer(latest), parseVer(have)) <= 0 {
			continue
		}
		if err := s.Store.Fetch(b, filepath.Join(s.Dir, "Kexts")); err != nil {
			return err
		}
		s.Changed["Kexts/"+b] = true
		s.say("تحديث %s من %s إلى %s", "Update %s from %s to %s", b, have, latest)
		n++
	}
	if n == 0 {
		s.say("كل الكيكستات المعروفة على آخر نسخة", "All known kexts are up to date")
	}
	return nil
}

// addOnce adds an SSDT unless an enabled one already covers the same device.
func (s *Stage) addOnce(device, name string, data []byte) error {
	for _, e := range entries(sub(s.Cfg, "ACPI"), "Add") {
		if n := str(e, "Path"); on(e) && strings.Contains(strings.ToUpper(n), device) {
			if _, err := os.Stat(filepath.Join(s.Dir, "ACPI", n)); err == nil {
				s.say("%s موجود بالفعل", "%s is already there", n)
				return nil
			}
		}
	}
	return s.addSSDT(name, data)
}
