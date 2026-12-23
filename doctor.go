package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type conflict struct {
	kext string
	why  T
}

// conflicts lists enabled kexts that must not run next to others that are
// enabled too, on this macOS and this kind of machine.
func (s *Stage) conflicts() []conflict {
	var out []conflict
	has := func(n string) bool {
		for _, e := range s.kexts() {
			if s.active(e) && strings.EqualFold(filepath.Base(str(e, "BundlePath")), n) {
				return true
			}
		}
		return false
	}
	bad := func(n, ar, en string) {
		if has(n) {
			out = append(out, conflict{n, T{ar, en}})
		}
	}
	if own := s.ownGraphics(); own != "" {
		bad("WhateverGreen.kext", "ماينفعش مع "+own, "cannot run together with "+own)
	}
	if has("VirtualSMC.kext") {
		bad("FakeSMC.kext", "بيتعارض مع VirtualSMC", "conflicts with VirtualSMC")
	}
	if has("AppleALC.kext") || has("SimpleHDA.kext") {
		bad("VoodooHDA.kext", "بيتعارض مع تعريف الصوت التاني", "conflicts with the other audio driver")
	}
	if s.Darwin >= 21 {
		for _, n := range []string{"IntelBluetoothInjector.kext", "BrcmBluetoothInjector.kext", "BrcmBluetoothInjectorLegacy.kext"} {
			bad(n, "ممنوع مع macOS 12 والأحدث، وبيوقف البلوتوث", "must not be used on macOS 12 and later; it breaks Bluetooth")
		}
	}
	if has("BrcmPatchRAM3.kext") {
		bad("BrcmPatchRAM2.kext", "BrcmPatchRAM3 بيقوم بدوره", "BrcmPatchRAM3 replaces it")
		bad("BrcmPatchRAM.kext", "BrcmPatchRAM3 بيقوم بدوره", "BrcmPatchRAM3 replaces it")
	}
	if has("BrcmFirmwareData.kext") {
		bad("BrcmFirmwareRepo.kext", "BrcmFirmwareData بيقوم بدوره", "BrcmFirmwareData replaces it")
	}
	if has("itlwm.kext") {
		if s.F.kext("AirportItlwm") {
			bad("itlwm.kext", "AirportItlwm هو اللي شغال", "AirportItlwm is the one in use")
		} else {
			bad("AirportItlwm.kext", "بيتعارض مع itlwm", "conflicts with itlwm")
		}
	}
	if s.F.MacOS != "" && !s.F.Laptop {
		bad("SMCBatteryManager.kext", "للابتوب بس، وعلى المكتبي بيعمل مشاكل", "is for laptops only and causes trouble on desktops")
	}
	if s.F.AMD {
		bad("SMCProcessor.kext", "لمعالجات Intel بس", "is for Intel processors only")
	}
	if has("RealtekCardReader.kext") {
		bad("Sinetek-rtsx.kext", "RealtekCardReader بيقوم بدوره", "RealtekCardReader replaces it")
	}
	return out
}

// diagnoseEFI looks for trouble inside the opened config.plist.
func diagnoseEFI(s *Stage) []Finding {
	out := []Finding{}
	add := func(level string, area T, id, tAr, tEn, xAr, xEn, fix string, link ...string) {
		n := Finding{ID: "efi-" + id, Level: level, Area: area, Title: T{tAr, tEn}, Text: T{xAr, xEn}, Fix: fix}
		if len(link) > 0 {
			n.Link = link[0]
		}
		out = append(out, n)
	}
	q := sub(s.Cfg, "Kernel", "Quirks")
	args := s.bootArgs()
	arg := func(names ...string) bool {
		m := isArg(names...)
		for _, a := range args {
			if m(a) {
				return true
			}
		}
		return false
	}
	version := func(bundle string) [3]int {
		p, err := readPlist(filepath.Join(s.Dir, "Kexts", bundle, "Contents/Info.plist"))
		if err != nil {
			return [3]int{}
		}
		a, b := parseVer(str(p, "CFBundleShortVersionString")), parseVer(str(p, "CFBundleVersion"))
		if cmpv(b, a) > 0 {
			return b
		}
		return a
	}
	oc := s.F.ocVersion()

	if c := s.conflicts(); len(c) > 0 {
		var ar, en []string
		for _, x := range c {
			ar, en = append(ar, x.kext+": "+x.why.Ar), append(en, x.kext+" "+x.why.En)
		}
		add("bad", aSys, "conflicts", "كيكستات بتتعارض مع بعض", "Kexts that conflict with each other", strings.Join(ar, "، ")+".", strings.Join(en, "; ")+".", "conflicts")
	}
	if !s.hasKext("Lilu.kext") || !s.hasKext("VirtualSMC.kext") && !s.hasKext("FakeSMC.kext") {
		add("bad", aSys, "essentials", "كيكست أساسي ناقص", "An essential kext is missing",
			"Lilu و VirtualSMC لازم يكونوا موجودين ومتفعّلين، ومن غيرهم ماك مش بيقوم أو أغلب الإضافات بتقف.",
			"Lilu and VirtualSMC must be there and enabled; without them macOS does not start, or most plug-ins stay off.", "base")
	}
	if l := s.strangers(); len(l) > 0 {
		add("info", aSys, "strangers", "كيكستات في الفولدر ومش متسجلة", "Kexts in the folder that are not registered",
			"موجودة في EFI/OC/Kexts بس OpenCore مش بيحمّلها: "+strings.Join(l, "، ")+". لو انت اللي ضفتها، سجّلها.",
			"They are in EFI/OC/Kexts, but OpenCore does not load them: "+strings.Join(l, ", ")+". If you added them, register them.", "add-local")
	}
	if v := version("Lilu.kext"); s.hasKext("Lilu.kext") && s.Darwin >= 25 && v != [3]int{} && cmpv(v, [3]int{1, 7, 1}) < 0 {
		add("bad", aSys, "lilu", "نسخة Lilu أقدم من macOS 26", "Lilu is too old for macOS 26",
			fmt.Sprintf("عندك %d.%d.%d والمطلوب 1.7.1 على الأقل، وإلا كل الإضافات اللي معتمدة عليه مش هتشتغل.", v[0], v[1], v[2]),
			fmt.Sprintf("You have %d.%d.%d; 1.7.1 or newer is needed, or every plug-in that relies on it stays off.", v[0], v[1], v[2]), "update-kexts")
	}
	if on, _ := q["XhciPortLimit"].(bool); on && s.Darwin >= 20 && !(s.Darwin >= 25 && cmpv(oc, [3]int{1, 0, 7}) >= 0) {
		add("warn", aDisk, "xhci", "XhciPortLimit مفتوح", "XhciPortLimit is on",
			"من macOS 11.3 الإعداد ده بيعمل إعادة تشغيل متكررة ومشاكل USB. اقفله واعمل خريطة منافذ بدل منه.",
			"Since macOS 11.3 this quirk causes boot loops and USB trouble. Turn it off and use a port map instead.", "xhci-limit",
			"https://dortania.github.io/OpenCore-Post-Install/usb/")
	}
	if arg("-igfxvesa", "-radvesa", "-amd_no_dgpu_accel", "-x") {
		add("bad", aGPU, "vesa", "كارت الشاشة متشغّل في وضع الأمان", "Graphics are held in safe mode",
			"فيه boot-arg بيقفل تسريع الرسوميات. ده للتشخيص بس.", "A boot argument turns acceleration off. It is meant for diagnosis only.", "clean-vesa")
	}
	if arg("-wegnoegpu") {
		for _, g := range s.F.external() {
			// On a laptop the panel hangs off the processor's graphics, so hiding the other card is normal.
			if drives(g, s.F.Darwin) && !s.F.Laptop {
				add("warn", aGPU, "hidden", "كارت شاشة مدعوم ومتخفي", "A supported card is being hidden",
					g.Name+" ("+g.ID()+") ماك بيدعمه، بس -wegnoegpu مخفيه. شيله من boot-args لو عايز الكارت يشتغل.",
					g.Name+" ("+g.ID()+") is supported, but -wegnoegpu hides it. Remove that argument to use the card.", "")
				break
			}
		}
	}

	// SMBIOS identity
	gen := sub(s.Cfg, "PlatformInfo", "Generic")
	model := str(gen, "SystemProductName")
	if last := smbiosLast(model); last > 0 && s.F.Major > last {
		add("warn", aSys, "smbios", "موديل الماك ده أقدم من نسخة النظام", "This Mac model is older than the system",
			fmt.Sprintf("%s آخره macOS %d، فالتحديثات مش هتظهر. يا إما تختار موديل أحدث بسيريال جديد من الدليل، يا إما تستخدم الإصلاح ده.", model, last),
			fmt.Sprintf("%s stops at macOS %d, so updates won't appear. Either pick a newer model with a new serial from the guide, or use this fix.", model, last), "ota",
			"https://dortania.github.io/OpenCore-Install-Guide/extras/smbios-support.html")
	} else if s.F.Major >= 15 || s.F.Major == 14 && s.F.Minor >= 4 {
		if t2(model) && (!s.hasKext("RestrictEvents.kext") || !strings.Contains(strings.Join(args, " "), "sbvmm")) && !s.hasKext("iBridged.kext") {
			add("info", aSys, "ota", "التحديثات ممكن ماتظهرش", "Updates may not appear",
				"موديل "+model+" من ساعة 14.4 محتاج RestrictEvents و SecureBootModel مقفول عشان التحديثات توصل.",
				model+" needs RestrictEvents and SecureBootModel off since 14.4 to be offered updates.", "ota")
		}
	}
	serial, mlb := str(gen, "SystemSerialNumber"), str(gen, "MLB")
	if strings.HasPrefix(serial, "W0000000") || strings.HasPrefix(mlb, "M00000000") || serial == "" {
		add("warn", aSys, "serial", "السيريال لسه الافتراضي", "The serial number is still the sample one",
			"iMessage و FaceTime و iCloud مش هيشتغلوا بيه. اعمل سيريال خاص بجهازك من الدليل. التطبيق مش بيولّد سيريالات.",
			"iMessage, FaceTime and iCloud will not work. Make your own from the guide; HackFix does not generate serials.", "",
			"https://dortania.github.io/OpenCore-Post-Install/universal/iservices.html")
	}
	if rom, _ := gen["ROM"].([]byte); bytes.Equal(rom, []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66}) || bytes.Equal(rom, []byte{0x11, 0x22, 0x33, 0, 0, 0}) {
		add("info", aSys, "rom", "قيمة ROM لسه الافتراضية", "ROM is still the sample value",
			"حط فيها عنوان MAC بتاع كارت الشبكة عشان iMessage.", "Put your network card's MAC address there for iMessage.", "",
			"https://dortania.github.io/OpenCore-Post-Install/universal/iservices.html")
	}
	if pi := sub(s.Cfg, "PlatformInfo"); str(pi, "UpdateSMBIOSMode") == "Custom" {
		if v, _ := q["CustomSMBIOSGuid"].(bool); !v {
			add("bad", aSys, "smbios-mode", "إعداد SMBIOS ناقص نصه", "The SMBIOS setting is only half done",
				"UpdateSMBIOSMode على Custom لازم معاه CustomSMBIOSGuid.", "UpdateSMBIOSMode = Custom needs CustomSMBIOSGuid as well.", "windows-smbios")
		}
	}
	if s.F.Laptop && model != "" && !strings.HasPrefix(model, "MacBook") {
		add("info", aSys, "smbios-kind", "لابتوب متعرّف على إنه ماك مكتبي", "A laptop posing as a desktop Mac",
			"موديل "+model+" ممكن يأثر على توفير الطاقة. الدليل فيه الموديل الأنسب لمعالجك.",
			model+" can hurt power management. The guide lists the best match for your processor.", "",
			"https://dortania.github.io/OpenCore-Install-Guide/extras/smbios-support.html")
	}

	// Security and boot
	if b, ok := sub(s.Cfg, "NVRAM", "Add", bootGUID)["csr-active-config"].([]byte); ok && len(b) == 4 {
		if v := binary.LittleEndian.Uint32(b); v != 0 {
			add("info", aSys, "sip", "حماية النظام SIP مقفولة جزئيًا", "System Integrity Protection is partly off",
				fmt.Sprintf("القيمة 0x%X. ده طبيعي لو بتستخدم OpenCore Legacy Patcher، غير كده الأحسن 00000000.", v),
				fmt.Sprintf("Value 0x%X. Normal if you use OpenCore Legacy Patcher; otherwise 00000000 is safer.", v), "")
		}
	}
	if n := num(sub(s.Cfg, "Misc", "Security"), "ScanPolicy"); n != 0 {
		add("info", aDisk, "scan", "OpenCore مش بيعرض كل الأقراص", "OpenCore does not show every disk",
			"لو قرص أو فلاشة مش ظاهرين في قايمة الإقلاع، الإصلاح بيظهر الكل.", "If a disk or USB stick is missing from the boot menu, the fix shows them all.", "show-disks")
	}
	drv := map[string]bool{}
	for _, e := range entries(sub(s.Cfg, "UEFI"), "Drivers") {
		if on(e) {
			drv[strings.ToLower(filepath.Base(str(e, "Path")))] = true
		}
	}
	if !drv["openruntime.efi"] {
		add("bad", aSys, "runtime", "OpenRuntime.efi مش متفعّل", "OpenRuntime.efi is not enabled",
			"أغلب الأجهزة مابتقومش من غيره. ضيفه من نفس نسخة OpenCore بتاعتك.", "Most machines will not boot without it. Add the one from your own OpenCore version.", "",
			"https://dortania.github.io/OpenCore-Install-Guide/ktext.html")
	}
	if !drv["hfsplus.efi"] && !drv["openhfsplus.efi"] && !drv["hfspluslegacy.efi"] && !drv["vboxhfs.efi"] {
		add("info", aSys, "hfs", "مفيش درايفر HFS+", "There is no HFS+ driver",
			"من غيره مش هتقدر تقوم من فلاشة تسطيب ماك.", "Without it you can't boot a macOS installer USB.", "",
			"https://dortania.github.io/OpenCore-Install-Guide/ktext.html")
	}
	n := 0
	for _, e := range entries(sub(s.Cfg, "ACPI"), "Add") {
		if on(e) && strings.Contains(strings.ToUpper(str(e, "Path")), "PNLF") {
			n++
		}
	}
	if n > 1 {
		add("warn", aGPU, "pnlf", "أكتر من ملف SSDT-PNLF", "More than one SSDT-PNLF",
			"سيب واحد بس متفعّل، وإلا الإضاءة ممكن ماتشتغلش.", "Keep only one enabled, or backlight control can fail.", "")
	}
	if v, ok := q["PowerTimeoutKernelPanic"].(bool); ok && !v && s.Darwin >= 19 && len(s.F.Panics) > 0 {
		add("info", aSleep, "power-panic", "حماية انهيار النوم مقفولة", "Protection from sleep panics is off",
			"لو الانهيار بيحصل وقت النوم أو القفل، فعّلها.", "Turn it on if panics happen while sleeping or shutting down.", "power-panic")
	}
	if s.F.AMD && s.F.Cores > 0 {
		for _, e := range entries(sub(s.Cfg, "Kernel"), "Patch") {
			r, _ := e["Replace"].([]byte)
			if on(e) && strings.Contains(str(e, "Comment"), "cpuid_cores_per_package") && len(r) > 1 && int(r[1]) != s.F.Cores {
				add("warn", aSys, "cores", "عدد أنوية المعالج مكتوب غلط", "The core count is wrong",
					fmt.Sprintf("المكتوب %d والحقيقي %d.", r[1], s.F.Cores), fmt.Sprintf("The patches say %d; the processor has %d.", r[1], s.F.Cores), "amd-patches")
				break
			}
		}
	}
	if es, err := os.ReadDir(filepath.Join(s.Dir, "Kexts")); err == nil {
		listed := map[string]bool{}
		for _, e := range s.kexts() {
			listed[strings.ToLower(strings.Split(str(e, "BundlePath"), "/")[0])] = true
		}
		var extra []string
		for _, e := range es {
			if strings.HasSuffix(e.Name(), ".kext") && !strings.HasPrefix(e.Name(), ".") && !listed[strings.ToLower(e.Name())] {
				extra = append(extra, e.Name())
			}
		}
		if len(extra) > 0 {
			x := strings.Join(extra, ", ")
			add("info", aSys, "unlisted", "كيكستات في الفولدر ومش مسجلة", "Kexts in the folder that are not listed",
				x+". موجودة كملفات بس OpenCore مش بيحمّلها.", x+". The files are there, but OpenCore does not load them.", "")
		}
	}
	return out
}

// ocVersion reads "REL-105-2025-09-08" as 1.0.5.
func (f *Facts) ocVersion() [3]int {
	p := strings.Split(f.OpenCore, "-")
	if len(p) < 2 || len(p[1]) != 3 {
		return [3]int{}
	}
	var o [3]int
	for i, c := range p[1] {
		o[i] = int(c - '0')
	}
	return o
}

// smbiosLast is the last macOS each Mac model can install; 0 is unknown.
func smbiosLast(m string) int {
	name := strings.TrimRight(m, "0123456789,")
	v := parseVer(strings.Replace(strings.TrimPrefix(m, name), ",", ".", 1))
	n, r := v[0], v[1]
	steps := func(l ...[2]int) int { // {first generation, last macOS}
		o := 0
		for _, x := range l {
			if n >= x[0] {
				o = x[1]
			}
		}
		return o
	}
	switch name {
	case "MacBook":
		return steps([2]int{8, 11}, [2]int{9, 12}, [2]int{10, 13})
	case "MacBookAir":
		return steps([2]int{5, 10}, [2]int{6, 11}, [2]int{7, 12}, [2]int{8, 14}, [2]int{9, 15})
	case "MacBookPro":
		switch {
		case n == 11 && r > 3:
			return 12
		case n == 16 && r != 3:
			return 26
		}
		return steps([2]int{9, 10}, [2]int{11, 11}, [2]int{12, 12}, [2]int{14, 13}, [2]int{15, 15})
	case "Macmini":
		return steps([2]int{6, 10}, [2]int{7, 12}, [2]int{8, 15})
	case "iMac":
		if n == 14 && r == 4 {
			return 11
		}
		return steps([2]int{13, 10}, [2]int{15, 11}, [2]int{16, 12}, [2]int{18, 13}, [2]int{19, 15}, [2]int{20, 26})
	case "MacPro":
		return steps([2]int{6, 12}, [2]int{7, 26})
	case "iMacPro":
		return 15
	}
	return 0
}

// t2 lists models whose updates are signed for Apple's security chip.
func t2(m string) bool {
	for _, p := range []string{"iMacPro1,", "MacPro7,", "Macmini8,", "iMac20,", "MacBookPro15,", "MacBookPro16,", "MacBookAir8,", "MacBookAir9,"} {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}
