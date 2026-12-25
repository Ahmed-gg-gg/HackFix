package main

import (
	"fmt"
	"slices"
	"strings"
)

// Finding is one line of the report. Fix names an entry in fixes.
type Finding struct {
	ID    string `json:"id"`
	Level string `json:"level"` // bad, warn, info, ok
	Area  T      `json:"area"`
	Title T      `json:"title"`
	Text  T      `json:"text"`
	Fix   string `json:"fix,omitempty"`
	Auto  bool   `json:"auto"` // safe to preselect
	Link  string `json:"link,omitempty"`
}

var (
	aSys   = T{"النظام", "System"}
	aGPU   = T{"الشاشة", "Display"}
	aAudio = T{"الصوت", "Audio"}
	aBat   = T{"البطارية", "Battery"}
	aInput = T{"الكيبورد والماوس", "Input"}
	aNet   = T{"الشبكة", "Network"}
	aSleep = T{"النوم", "Sleep"}
	aDisk  = T{"USB والتخزين", "USB & storage"}
)

const (
	gpuGuide  = "https://dortania.github.io/GPU-Buyers-Guide/"
	wifiGuide = "https://dortania.github.io/Wireless-Buyers-Guide/"
	postGuide = "https://dortania.github.io/OpenCore-Post-Install/"
	kextGuide = "https://dortania.github.io/OpenCore-Install-Guide/ktext.html"
	oclpLink  = "https://github.com/dortania/OpenCore-Legacy-Patcher"
)

// Ethernet drivers by PCI device ID, as "vendor:device" prefixes and lists.
var ethernet = []struct {
	Vendor uint16
	Kext   string
	IDs    string
}{
	{0x8086, "IntelMausi", "10EA 10EB 10EF 10F0 1502 1503 153A 153B 155A 1559 15A0 15A1 15A2 15A3 156F 1570 15B7 15B8 15D7 15D8 15E3 15D6 15BD 15BE 15BB 15BC 15DF 15E0 15E1 15E2 15B9 0D4E 0D4F 0D4C 0D4D 0D53 0D55 15FB 15FC 15F9 15FA 15F4 15F5 1A1E 1A1F 1A1C 1A1D 550A 550B 550C 550D"},
	{0x8086, "AppleIGB", "10A7 10A9 10C9 10D6 10E6 10E7 10E8 150A 150D 150E 150F 1510 1511 1516 1518 1521 1522 1523 1524 1526 1527 1533 1534 1535 1536 1537 1538 1539 157B 157C"},
	{0x8086, "AppleIGC", "3102 125B 125C 125D 15F2 15F3 15F8"},
	{0x8086, "IntelLucy", "10F7 10F8 10F9 10FB 10FC 1507 1508 150B 1514 1517 151C 1528 1529 152A 154A 154D 154F 1557 1558 1560 1563 15AA 15AB 15AC 15AD 15AE 15B0 15C2 15C3 15C4 15C6 15C7 15C8 15CE 15E4 15E5"},
	{0x10ec, "RealtekRTL8111", "8168 2502 2600"},
	{0x1186, "RealtekRTL8111", "8168"},
	{0x10ec, "RTL812xLucy", "8125 8126 8162 3000 5000"},
	{0x1186, "RTL812xLucy", "8125"},
	{0x1969, "AtherosE2200", "1090 1091 10A0 10A1 E091 E0A1 E0B1"},
}

// Realtek card readers that RealtekCardReader 0.9.8 supports.
const rtsx = "5209 5227 522A 5229 5249 524A 525A 5260 5286"

const (
	rtw88 = "B822 C822 C821 8812 8813"
	rtw89 = "B851 8852 A85A B852 B85B B520 C852 8922 892B 892D 882D 895D"
)

var brcmBT = []uint16{0x0a5c, 0x413c, 0x105b, 0x04b4, 0x19ff, 0x145f}

func diagnose(f *Facts) []Finding {
	out := []Finding{}
	add := func(level string, area T, id, tAr, tEn, xAr, xEn, fix string, auto bool, link ...string) {
		n := Finding{id, level, area, T{tAr, tEn}, T{xAr, xEn}, fix, auto, ""}
		if len(link) > 0 {
			n.Link = link[0]
		}
		out = append(out, n)
	}
	if f.Apple {
		add("info", aSys, "apple", "ده ماك أصلي بمعالج Apple", "This is a real Apple silicon Mac",
			"التطبيق معمول لأجهزة الكمبيوتر اللي متحوّلة لماك، ومفيش حاجة يصلحها هنا. بس تقدر تفتح منه EFI فلاشة أو هارد بتاع جهاز تاني.",
			"HackFix is for PCs running macOS, so there is nothing to fix here. You can still open the EFI of another machine's disk or USB stick.", "", false)
		return out
	}
	system(f, add)
	display(f, add)
	audio(f, add)
	battery(f, add)
	input(f, add)
	network(f, add)
	sleep(f, add)
	storage(f, add)
	for _, x := range f.solved() {
		if !slices.ContainsFunc(x.R.Kexts, func(k string) bool { return k != "Lilu.kext" && !f.kext(strings.TrimSuffix(k, ".kext")) }) {
			continue // already running
		}
		add("warn", x.R.Area, "new-"+x.R.Key, "نزل تعريف جديد لقطعة في جهازك: "+x.R.Name, "A new driver is out for a part of this machine: "+x.R.Name,
			x.Name+". "+x.R.State.Ar, x.Name+". "+x.R.State.En, "know", false, x.R.Link)
	}
	return out
}

type addFn = func(level string, area T, id, tAr, tEn, xAr, xEn, fix string, auto bool, link ...string)

func system(f *Facts, add addFn) {
	if f.OpenCore == "" {
		add("warn", aSys, "oc", "OpenCore مش ظاهر", "OpenCore not detected",
			"إصلاحات الـ EFI بتشتغل مع OpenCore بس. لو بتستخدمه، فعّل ExposeSensitiveData في Misc › Security. لو بتستخدم Clover، الأحسن تنقل لـ OpenCore.",
			"EFI fixes only work with OpenCore. If you do use it, enable ExposeSensitiveData in Misc › Security. If you use Clover, consider moving to OpenCore.", "", false,
			"https://github.com/dortania/OpenCore-Install-Guide/tree/master/clover-conversion")
	} else if v := f.ocVersion(); f.Major >= 26 && v != [3]int{} && cmpv(v, [3]int{1, 0, 5}) < 0 {
		add("bad", aSys, "oc", "OpenCore أقدم من macOS 26", "OpenCore is too old for macOS 26",
			f.OpenCore+". لازم 1.0.5 على الأقل عشان الإضافات تتحمّل. تحديث OpenCore نفسه بيتعمل من الدليل لأن شكل config.plist بيتغير.",
			f.OpenCore+". Version 1.0.5 or later is needed for kexts to load. Update OpenCore itself from the guide, since the layout of config.plist changes.", "", false, postGuide+"universal/update.html")
	} else {
		add("ok", aSys, "oc", "OpenCore شغال", "OpenCore detected", f.OpenCore, f.OpenCore, "", false)
	}
	if f.Major >= 26 {
		add("info", aSys, "last-macos", "macOS 26 هو آخر نسخة رسمية لمعالجات Intel و AMD", "macOS 26 is the last official version for Intel and AMD",
			"Apple وقفت دعم Intel في macOS 27، و OpenCore مش بيدعمه. فيه مشروع تجريبي اسمه Liberator قوّمه على كمبيوتر مكتبي واحد، ومحدش جرّبه على لابتوب، فمانصحش بيه على جهازك الأساسي.",
			"Apple dropped Intel in macOS 27 and OpenCore does not support it. An experimental project, Liberator, has started it on one desktop PC and is untested on laptops, so don't use it on your main machine.", "", false,
			"https://github.com/nullmoth/liberator")
	}
	if last := smbiosLast(f.Model); last > 0 && f.Major > last {
		add("warn", aSys, "smbios", "موديل الماك المكتوب أقدم من النظام", "The chosen Mac model is older than the system",
			fmt.Sprintf("%s آخره macOS %d، فالتحديثات مش هتظهر لوحدها. الإصلاح بيظهرها من غير ما تغيّر الموديل.", f.Model, last),
			fmt.Sprintf("%s stops at macOS %d, so updates won't appear by themselves. The fix shows them without changing the model.", f.Model, last), "ota", false,
			"https://dortania.github.io/OpenCore-Install-Guide/extras/smbios-support.html")
	} else if (f.Major >= 15 || f.Major == 14 && f.Minor >= 4) && t2(f.Model) && !f.VMM {
		add("info", aSys, "ota", "التحديثات ممكن ماتظهرش في الإعدادات", "Updates may not appear in Settings",
			"من macOS 14.4 الموديل ده محتاج إعداد زيادة. لو التحديثات بتظهر عندك عادي سيبه.",
			"Since macOS 14.4 this model needs an extra setting. Skip this if updates do appear.", "ota", false)
	}
	if f.Model == "MacPro7,1" && !f.kext("RestrictEvents") {
		add("info", aSys, "memory", "رسالة إن الرامات مش مظبوطة", "\"Memory modules misconfigured\" message",
			"بتظهر مع MacPro7,1 على أي كمبيوتر عادي ومالهاش تأثير. الإصلاح بيخفيها.", "It shows on any PC posing as a MacPro7,1 and is harmless. The fix hides it.", "memory-warning", false)
	}

	if n := len(f.Panics); n > 0 {
		type hint struct{ ar, en, fix string }
		hints := map[string]hint{
			"wifi":     {"السبب غالبًا تعريف الواي فاي.", "The Wi-Fi driver is the likely cause.", "update-kexts"},
			"bt":       {"السبب غالبًا تعريف البلوتوث. حدّث الكيكستات، ولو فضل يحصل عطّل IntelBTPatcher.", "The Bluetooth driver is the likely cause. Update kexts; if it continues, disable IntelBTPatcher.", "update-kexts"},
			"nvme":     {"السبب غالبًا هارد NVMe. NVMeFix بيساعد، بس Samsung PM981 و PM991 و Micron 2200S لازم يتغيروا.", "The NVMe drive is the likely cause. NVMeFix helps, but Samsung PM981 and PM991 and Micron 2200S need replacing.", "nvme"},
			"touchpad": {"السبب غالبًا تعريف التاتش باد أو الكيبورد.", "The touchpad or keyboard driver is the likely cause.", ""},
			"audio":    {"السبب غالبًا تعريف الصوت.", "The audio driver is the likely cause.", "update-kexts"},
			"amdgpu":   {"السبب غالبًا كارت AMD. تحديث Lilu و WhateverGreen بيحل انهيارات macOS 26.", "The AMD graphics driver is the likely cause. Newer Lilu and WhateverGreen fix the macOS 26 panics.", "update-kexts"},
			"igpu":     {"السبب غالبًا إعداد كارت Intel.", "The Intel graphics setup is the likely cause.", "igpu"},
			"sleep":    {"بيحصل وقت النوم. الإصلاح بيمنع الانهيار، وخريطة USB بتمنع السبب.", "It happens while going to sleep. The fix stops the panic; a USB map removes the cause.", "power-panic"},
			"usb":      {"السبب غالبًا USB. اعمل خريطة منافذ.", "USB is the likely cause. Make a port map.", ""},
			"tsc":      {"توقيت أنوية المعالج مش متزامن.", "The processor cores' clocks are out of step.", "tsc-sync"},
			"cpupm":    {"السبب إدارة طاقة المعالج: CFG Lock مقفول أو كيكست قديم.", "CPU power management is the cause: CFG Lock is on, or an old kext is in use.", ""},
			"watchdog": {"النظام هنّج لحد ما اتقفل. غالبًا الهارد أو كارت الشاشة.", "The system hung until it was stopped, usually by the disk or the graphics card.", ""},
		}
		h, kext := hint{"تحديث الكيكستات بيحل جزء كبير من الحالات دي.", "Updating kexts often helps.", "update-kexts"}, ""
		for _, p := range f.Panics {
			if x, ok := hints[p.Cause]; ok {
				h = x
			}
			if p.Kext != "" {
				kext = p.Kext
			}
		}
		if kext != "" {
			h.ar += " المشتبه فيه: " + kext + "."
			h.en += " Suspect: " + kext + "."
		}
		add("bad", aSys, "panics", fmt.Sprintf("النظام انهار %d مرة في آخر أسبوعين", n), fmt.Sprintf("Kernel panics in the last 14 days: %d", n), h.ar, h.en, h.fix, false)
	}
	if f.AMD && !f.kext("AMDRyzenCPUPowerManagement") {
		add("info", aSys, "amd-power", "حرارة وسرعة معالج AMD مش بتتقري", "AMD temperature and speed are not readable",
			"الإصلاح بيضيف تعريفات Ryzen. برامج الآلات الوهمية و Docker وبعض برامج Adobe مش بتشتغل على AMD، ودي مالهاش إصلاح.",
			"The fix adds the Ryzen kexts. Virtual machines, Docker and some Adobe apps do not run on AMD, and that has no fix.", "amd-power", false)
	} else if !f.AMD && !f.kext("SMCProcessor", "smcprocessor", "FakeSMC") {
		add("info", aSys, "sensors", "الحرارة والمراوح مش بتتقري", "Temperatures and fans are not readable",
			"اختياري: لو عايز برامج زي iStat أو Stats تقرا الحرارة.", "Optional, for apps such as iStat or Stats.", "sensors", false)
	}
	if !f.AMD && f.XCPM == 0 && f.Darwin >= 17 && f.Darwin <= 21 {
		add("warn", aSys, "plug", "إدارة طاقة المعالج مش شغالة", "CPU power management is off",
			"المعالج ممكن يفضل على سرعة واحدة. مع Haswell والأحدث، الإصلاح بيضيف SSDT-PLUG. المعالجات الأقدم محتاجة ssdtPRGen.",
			"The processor may stay at one speed. On Haswell and newer, the fix adds SSDT-PLUG. Older processors need ssdtPRGen.", "plug", false, postGuide+"universal/pm.html")
	}
	if f.arg("-v") || f.arg("debug") {
		add("info", aSys, "verbose", "الإقلاع بيعرض كلام أبيض على أسود", "Boot shows debug text",
			"ده وضع تشخيص. لو الجهاز مستقر تقدر تقفله. سيبه لو لسه بتصلّح مشاكل إقلاع.",
			"This is a diagnostic mode. Turn it off once the machine is stable.", "clean-boot", false)
	}
	if f.BusyPct > 80 && f.Busy != "" {
		ar, en := "شوفه في Activity Monitor.", "Look at it in Activity Monitor."
		switch {
		case strings.HasPrefix(f.Busy, "kernel_task"):
			ar, en = "ده بيحصل لما الجهاز يسخن أو كيكست يلف على الفاضي. نضّف المراوح وحدّث الكيكستات.", "This happens when the machine is hot or a kext is stuck. Clean the fans and update kexts."
		case strings.HasPrefix(f.Busy, "mds"), strings.HasPrefix(f.Busy, "photo"):
			ar, en = "ده طبيعي بعد التسطيب أو التحديث، وبيخلص لوحده.", "Normal after an install or update; it ends by itself."
		case strings.HasPrefix(f.Busy, "WindowServer"):
			ar, en = "بيحصل لو كارت الشاشة من غير تسريع.", "This happens when graphics acceleration is missing."
		}
		add("info", aSys, "busy", "برنامج واخد المعالج دلوقتي", "One process is using a lot of CPU",
			fmt.Sprintf("%s: %.0f%%. %s", f.Busy, f.BusyPct, ar), fmt.Sprintf("%s: %.0f%%. %s", f.Busy, f.BusyPct, en), "", false)
	}
}

func display(f *Facts, add addFn) {
	igpu, ext := f.intelGPU(), f.external()
	var dead, good []PCI
	for _, g := range ext {
		if usable(g, f.Darwin) {
			good = append(good, g)
		} else {
			dead = append(dead, g)
		}
	}
	tg, tr := f.trial()
	spoof := slices.ContainsFunc(good, func(g PCI) bool { k, _, _ := gpuKind(g); return k == "spoof" })
	switch {
	case f.Accel:
		add("ok", aGPU, "accel", "تسريع الرسوميات شغال", "Graphics acceleration works", "", "", "", false)
	case tr == routes["xe"] && f.kext("WhateverXe"):
		add("bad", aGPU, "accel", "ناقص آخر حتة في تعريف الشاشة", "The last piece of the graphics driver is missing",
			"الجزء اللي في الـ EFI شغال، وناقص الجزء اللي جوه ماك. الزرار ده بينزّله من صفحة مشروع WhateverXe (حوالي 95 ميجا) ويتأكد منه ويركّبه، وبعدها اعمل إعادة تشغيل. تقدر تشيله في أي وقت من «إرجاع إعدادات النظام».",
			"The part in the EFI is running; the part inside macOS is missing. This button downloads it from the WhateverXe project's page (about 95 MB), checks it and installs it. Restart afterwards. You can remove it at any time under Undo system changes.",
			"xe-graphics", false, know.Packages["xe-graphics"].Link)
	case tr == routes["xe"]:
		add("bad", aGPU, "accel", "كارت Intel Xe محتاج تعريف تجريبي", "Intel Xe graphics need an experimental driver", tr.State.Ar, tr.State.En, "xe", false, tr.Link)
	case tr != nil:
		add("bad", aGPU, "accel", "الكارت محتاج تعريف تجريبي: "+tr.Name, "The card needs an experimental driver: "+tr.Name,
			tg.Name+" ("+tg.ID()+"). "+tr.State.Ar, tg.Name+" ("+tg.ID()+"). "+tr.State.En, map[bool]string{true: "know"}[len(tr.Kexts) > 0], false, tr.Link)
	case spoof:
		add("bad", aGPU, "accel", "كارت AMD محتاج يتعرّف برقم تاني", "The AMD card needs a different ID",
			"الكارت نفس عيلة كارت مدعوم بس رقمه مختلف. الإصلاح بيخلي ماك يشوفه بالرقم المدعوم.",
			"It belongs to a supported family but has another ID. The fix presents it under the supported one.", "gpu-spoof", false, gpuGuide)
	case igpu != nil && usable(*igpu, f.Darwin) && len(good) == 0:
		gen, _, _ := intelGPU(igpu.Device)
		add("bad", aGPU, "accel", "مفيش تسريع رسوميات", "No graphics acceleration",
			"الشاشة هتبقى بطيئة ومن غير شفافية. الإصلاح بيكتب إعدادات "+gen+" المناسبة لكارتك ("+igpu.ID()+"). لو الشاشة سودت بعدها، رجّع النسخة الاحتياطية من فلاشة الإقلاع.",
			"The desktop will be slow and have no transparency. The fix writes the "+gen+" settings for your GPU ("+igpu.ID()+"). If the screen goes black afterwards, boot from your USB stick and restore the backup.", "igpu", false,
			postGuide+"gpu-patching/")
	case len(good) > 0:
		add("bad", aGPU, "accel", "كارت الشاشة مدعوم بس التسريع مش شغال", "The card is supported but not accelerated",
			good[0].Name+". اتأكد إن WhateverGreen موجود وإن CSM مقفول و Above 4G مفتوح في الـ BIOS.",
			good[0].Name+". Check that WhateverGreen is present, and that CSM is off and Above 4G Decoding is on in the BIOS.", "navi", false, gpuGuide)
	case dropped(f):
		add("bad", aGPU, "accel", "Apple شالت تعريف كارتك من النسخة دي", "This macOS dropped the driver for your card",
			"الحل الأضمن نسخة macOS أقدم. OpenCore Legacy Patcher بيرجّع تعريفات كروت كتير، بس مش بيدعم الهاكنتوش رسميًا، ومحتاج SIP مقفول جزئيًا، وبيتعاد بعد كل تحديث. اتأكد من صفحته إنه بيدعم نسختك.",
			"An older macOS is the safest answer. OpenCore Legacy Patcher restores many drivers, but it does not officially support Hackintoshes, needs SIP partly off, and must be run again after each update. Check on its page that it covers your version.", "", false, oclpLink)
	default:
		add("bad", aGPU, "accel", "مفيش كارت شاشة مدعوم", "No supported graphics card",
			"الكارت الموجود مالوش تعريف في نسخة macOS دي. على الكمبيوتر المكتبي، كارت زي RX 580 أو RX 6600 بيشتغل على طول. على اللابتوب مفيش حل رسمي.",
			"This macOS has no driver for the card you have. On a desktop, a card such as an RX 580 or RX 6600 works out of the box. On a laptop there is no official solution.", "", false, gpuGuide)
	}
	if f.Major >= 13 && igpu != nil && isID(igpu.Device, intelGens[4].IDs) && f.Accel {
		add("info", aGPU, "skylake", "كارت Skylake شغال بحيلة", "Skylake graphics run on a workaround",
			"Apple شالت دعمه من macOS 13، وشغال على إنه Kaby Lake. أي تحديث كبير ممكن يوقفه.", "Apple dropped it in macOS 13, and it runs as if it were Kaby Lake. A major update could break it.", "", false)
	}
	for _, g := range dead {
		if f.arg("-wegnoegpu") || tr != nil || f.kext("WhateverXe") || !f.Accel && len(good) == 0 && igpu == nil {
			break
		}
		xAr, xEn := "", ""
		if f.Laptop {
			xAr, xEn = " بيسحب بطارية ويسخّن. مخرج HDMI اللي طالع منه مش هيشتغل في ماك.", " It drains the battery and makes heat. An HDMI port wired to it will not work in macOS."
		}
		add("warn", aGPU, "dgpu", "كارت شاشة شغال من غير فايدة", "A graphics card is powered but unusable",
			g.Name+" ("+g.ID()+") مالوش تعريف في نسخة macOS دي."+xAr+" الإصلاح بيخفيه عن ماك بس، والويندوز مش هيتأثر.",
			g.Name+" ("+g.ID()+") has no driver in this macOS."+xEn+" The fix hides it from macOS only; Windows is unaffected.", "disable-dgpu", false)
		break
	}

	if !f.Laptop {
		add("info", aGPU, "backlight", "إضاءة وصوت الشاشة الخارجية", "Brightness and volume of an external monitor",
			"ماك مش بيتحكم فيهم لوحده. برنامج MonitorControl المجاني بيشغّل زراير الكيبورد معاهم.",
			"macOS does not control these by itself. The free MonitorControl app connects your keyboard's keys to them.", "", false, "https://github.com/MonitorControl/MonitorControl/releases")
		return
	}
	if f.Backlight && f.PNLF {
		add("ok", aGPU, "backlight", "التحكم في الإضاءة شغال", "Backlight control works", "", "", "", false)
	} else if f.PNLF && tr != nil {
		add("info", aGPU, "backlight", "الإضاءة مستنية تعريف الشاشة", "Backlight waits for the graphics driver",
			"SSDT-PNLF موجود. التحكم هيشتغل بعد ما تعريف الكارت يشتغل.", "SSDT-PNLF is present. Control starts working once the graphics driver does.", "", false)
	} else if f.PNLF {
		add("warn", aGPU, "backlight", "الإضاءة متعرّفة بس مش شغالة", "Backlight is defined but inactive",
			"SSDT-PNLF موجود، فالمشكلة غالبًا في تعريف كارت الشاشة. لو التسريع شغال جرّب الإصلاح ده.",
			"SSDT-PNLF is present, so the graphics setup is the likely cause. If acceleration works, try this fix.", "igfx-blr", false, postGuide+"gpu-patching/")
	} else {
		add("bad", aGPU, "backlight", "التحكم في إضاءة الشاشة مش شغال", "Backlight control is missing",
			"الإصلاح بيضيف SSDT-PNLF و WhateverGreen.", "The fix adds SSDT-PNLF and WhateverGreen.", "backlight", true)
	}
	if !f.kext("BrightnessKeys") {
		add("info", aGPU, "bright-keys", "زراير الإضاءة محتاجة إضافة", "Brightness keys need a helper",
			"لو زراير الإضاءة عندك شغالة سيبها. لو مش شغالة، BrightnessKeys بيحلها في أغلب الأجهزة.",
			"Skip this if your brightness keys work. If not, BrightnessKeys fixes most laptops.", "brightness-keys", false)
	}
}

// dropped reports whether an older macOS had a driver for one of the GPUs.
func dropped(f *Facts) bool {
	return slices.ContainsFunc(f.gpus(), func(g PCI) bool {
		if g.Vendor == 0x8086 {
			_, last, ok := intelGPU(g.Device)
			return ok && last < f.Darwin
		}
		_, last, _ := gpuKind(g)
		return last > 0 && last < f.Darwin
	})
}

func audio(f *Facts, add addFn) {
	if f.OutTo != "" && f.BuiltinOut {
		x := "\u2068" + f.OutTo + "\u2069"
		add("info", aAudio, "sound-out", "الصوت رايح لجهاز تاني", "Sound goes to another device",
			"الصوت خارج دلوقتي من "+x+" مش من السماعات. HackFix هيرجّعه.", "The sound goes to "+x+" right now, not to the speakers. HackFix brings it back.", "sound-on", false)
	}
	sst := false
	for _, p := range append(f.pci(0x0401), f.pci(0x0480)...) {
		sst = sst || p.Vendor == 0x8086 && p.Class>>8 == 0x0401
	}
	switch {
	case f.BuiltinOut && (f.BuiltinIn || !f.Laptop):
		add("ok", aAudio, "audio", "الصوت الداخلي ظاهر", "Built-in audio detected",
			"لو الصوت بيختفي بعد ما ترجع من الويندوز، اقفل الويندوز من Shift + Shut down وبعدها افتح ماك.",
			"If sound vanishes after using Windows, shut Windows down with Shift held, then boot macOS.", "restart-audio", false)
	case f.Major >= 26 && !f.AppleHDA && !f.BuiltinOut:
		add("bad", aAudio, "audio", "Apple شالت تعريف الصوت من macOS 26", "macOS 26 no longer ships the audio driver",
			"الإصلاح بيضيف SimpleHDA، وده مشروع جديد بيرجّع التعريف وقت الإقلاع من غير تعديل ملفات النظام. لو لسه مفيش صوت بعده، دوس «مفيش صوت» والتطبيق هيجرّب إعداد تاني.",
			"The fix adds SimpleHDA, a young project that brings the driver back at boot without touching system files. If there is still no sound, press No sound and the app tries another setting.", "audio-26", f.codec() != nil,
			"https://github.com/laobamac/SimpleHDA")
	case f.BuiltinOut:
		x, y := "", ""
		if sst {
			x, y = " جهازك فيه Intel Smart Sound، ومايكه الداخلي مالوش تعريف لماك، فغالبًا هتحتاج مايك خارجي.", " This laptop uses Intel Smart Sound, whose built-in microphone has no macOS driver, so you will probably need an external one."
		}
		add("warn", aAudio, "audio", "السماعات ظاهرة بس المايك لأ", "Speakers found, microphone missing",
			"غالبًا الكارت محتاج إعداد تاني. دوس «المايك أو السماعة السلك مش شغالين» والتطبيق هيجرّب الإعدادات واحد ورا التاني."+x, "Usually the codec needs another setting. Press The microphone or the headphone jack does not work, and the app tries them one after another."+y, "", false)
	default:
		add("bad", aAudio, "audio", "مفيش صوت داخلي", "No built-in audio",
			"الإصلاح بيضيف AppleALC بالإعداد الأقرب لجهازك. لو لسه مفيش صوت بعده، دوس «مفيش صوت» والتطبيق هيجرّب إعداد تاني.",
			"The fix adds AppleALC with the setting closest to your machine. If there is still no sound, press No sound and the app tries another one.", "audio", f.codec() != nil, postGuide+"universal/audio.html")
	}
}

func battery(f *Facts, add addFn) {
	if !f.Laptop {
		return
	}
	if !f.Battery {
		add("bad", aBat, "battery", "البطارية مش ظاهرة", "Battery not detected",
			"الإصلاح بيضيف SMCBatteryManager و ECEnabler. لو البطارية متشالة أو تالفة، تجاهله.", "The fix adds SMCBatteryManager and ECEnabler. Ignore this if the battery is removed or dead.", "battery", true)
		return
	}
	x := fmt.Sprintf("%d", f.BatCycles)
	ar, en := "عدد دورات الشحن: "+x+".", "Charge cycles: "+x+"."
	lvl := "ok"
	if f.BatHealth > 0 {
		ar += fmt.Sprintf(" صحة البطارية: %d%%.", f.BatHealth)
		en += fmt.Sprintf(" Battery health: %d%%.", f.BatHealth)
		if f.BatHealth < 60 {
			lvl = "warn"
			ar += " البطارية نفسها ضعفت ومحتاجة تتغيّر."
			en += " The battery itself is worn out."
		}
	}
	add(lvl, aBat, "battery", "البطارية ظاهرة", "Battery detected", ar, en, "", false)
}

func input(f *Facts, add addFn) {
	if !f.Laptop {
		return
	}
	if !f.kext("VoodooPS2", "ApplePS2") {
		add("warn", aInput, "keyboard", "تعريف الكيبورد مش محمّل", "Laptop keyboard driver not loaded",
			"لو كيبورد اللابتوب مش بيكتب، الإصلاح بيضيف VoodooPS2. لو بيكتب عادي سيبه.",
			"If the built-in keyboard doesn't type, the fix adds VoodooPS2. Skip it if typing works.", "keyboard", false)
	} else {
		add("ok", aInput, "keyboard", "تعريف الكيبورد شغال", "Keyboard driver loaded", "", "", "", false)
	}
	fix, kind := padFix(f)
	switch {
	case kind != "" && !f.kext("VoodooI2C", "VoodooRMI"):
		add("warn", aInput, "touchpad", "فيه جهاز لمس "+kind+" من غير تعريف", kind+" touch device without a driver",
			"لو التاتش باد شغال بالإيماءات، يبقى ده غالبًا شاشة اللمس. لو مش شغال، الإصلاح بيضيف تعريفه. بعض الأجهزة محتاجة كمان SSDT-GPIO من الدليل.",
			"If touchpad gestures work this is probably the touchscreen. Otherwise the fix adds its driver. Some machines also need SSDT-GPIO from the guide.", fix, false,
			"https://dortania.github.io/Getting-Started-With-ACPI/Laptops/trackpad.html")
	case f.kext("VoodooI2C", "VoodooRMI", "VoodooInput", "VoodooPS2Trackpad"):
		add("ok", aInput, "touchpad", "تعريف التاتش باد شغال", "Touchpad driver loaded", "", "", "", false)
	default:
		add("info", aInput, "touchpad", "نوع التاتش باد مش معروف", "Touchpad type unknown",
			"أغلب الأجهزة القديمة بتشتغل بـ VoodooPS2. لو جهازك ThinkPad شوف إصلاح SMBus في دليل الأعراض.",
			"Most older laptops work with VoodooPS2. For a ThinkPad, see the SMBus fix in the symptom guide.", "keyboard", false)
	}
	if !f.TapClick {
		add("info", aInput, "tap", "اللمس للضغط مقفول", "Tap to click is off",
			"عشان كده لازم تدوس الزراير بدل ما تلمس التاتش باد مرتين.", "That is why double-tapping the touchpad doesn't open things.", "tap-click", true)
	}
	for _, u := range f.USB {
		if fingerprint(u) {
			ar, en, link := "مفيش تعريف ليه في ماك، ومفيش إصلاح.", "macOS has no driver for it, and there is no fix.", ""
			if u.Vendor == 0x27c6 && u.Product == 0x533c {
				ar, en, link = "نوع Goodix ده بالذات ليه مشروع تجريبي اسمه NativeTouchID.", "This exact Goodix model has an experimental project, NativeTouchID.", "https://github.com/lzhoang2801/NativeTouchID"
			}
			add("info", aInput, "finger", "قارئ البصمة", "Fingerprint reader", ar, en, "", false, link)
			break
		}
	}
	if !f.Camera {
		add("info", aInput, "camera", "الكاميرا مش ظاهرة", "Camera not detected",
			"أغلب كاميرات اللابتوب USB وبتشتغل لوحدها. لو كاميرتك مش ظاهرة، السبب غالبًا خريطة منافذ USB ناقصة أو زرار قفل الكاميرا.",
			"Most laptop cameras are USB and work by themselves. If yours is missing, the usual causes are an incomplete USB port map or a camera kill switch.", "", false, postGuide+"usb/")
	}
}

func network(f *Facts, add addFn) {
	for _, p := range f.pci(0x0200) {
		k := ethKext(p)
		fix := "ethernet-" + strings.ToLower(k)
		switch {
		case p.Vendor == 0x1d6a:
			add("info", aNet, "ethernet", "كارت شبكة Aquantia", "Aquantia network card",
				"أنواع AQC-107 و AQC-113 بتشتغل بتعريف Apple. لو مش شغال، الإصلاح بيفعّل دعمه، ولازم VT-d يبقى مفتوح في الـ BIOS.",
				"AQC-107 and AQC-113 types use Apple's own driver. If yours doesn't work, the fix enables support; VT-d must be on in the BIOS.", "ethernet-aquantia", false)
		case k == "" && p.Vendor != 0x106b && p.Vendor != 0x8086:
			add("warn", aNet, "ethernet", "كارت الشبكة ده مش معروف للتطبيق", "HackFix does not know this network card",
				p.Name+" ("+p.ID()+"). دوّر على تعريفه في الدليل. محوّل USB لنت الكابل بيشتغل من غير تعريف.",
				p.Name+" ("+p.ID()+"). Look for its driver in the guide. A USB Ethernet adapter works without one.", "", false, kextGuide)
		case k != "" && !ethLoaded(f, k):
			add("warn", aNet, "ethernet", "نت الكابل من غير تعريف", "Ethernet has no driver", "الإصلاح بيضيف "+k+" لكارت "+p.ID()+".", "The fix adds "+k+" for "+p.ID()+".", fix, true)
		}
	}
	if len(f.Nets) > 0 {
		i := slices.IndexFunc(f.Nets, func(n Net) bool { return n.Name == "en0" })
		if i < 0 || !f.Nets[i].Builtin {
			add("warn", aNet, "en0", "كارت الشبكة en0 مش متعرّف كجزء من الجهاز", "Network interface en0 is not built-in",
				"ده بيوقف App Store و iMessage و FaceTime. الإصلاح بيعلّم على كارت الكابل. لو الترتيب نفسه غلط، صفّر إعدادات الشبكة من دليل الأعراض.",
				"This stops the App Store, iMessage and FaceTime. The fix marks your Ethernet card. If the order itself is wrong, reset the interfaces from the symptom guide.", "en0", false, postGuide+"universal/iservices.html")
		}
	}

	for _, p := range f.pci(0x0280) {
		switch {
		case p.Vendor == 0x8086:
			if f.kext("itlwm") {
				add("ok", aNet, "wifi", "واي فاي Intel شغال", "Intel Wi-Fi driver loaded", "", "", "", false)
			} else {
				add("bad", aNet, "wifi", "واي فاي Intel من غير تعريف", "Intel Wi-Fi has no driver",
					"الإصلاح بيضيف itlwm. بعدها نزّل برنامج HeliPort عشان تختار الشبكة. على macOS 26 التجارب مختلفة من جهاز للتاني، و AirDrop مش هيشتغل.",
					"The fix adds itlwm. Then install HeliPort to pick a network. Results on macOS 26 vary, and AirDrop won't work.", "wifi-intel", true,
					"https://github.com/OpenIntelWireless/HeliPort/releases")
			}
		case p.Vendor == 0x14e4 && isID(p.Device, "4331 4353 4357 43A0 43A3 43B1 43B2 43BA"):
			if f.kext("SimpleBCM") || f.Major < 14 && (f.kext("AirportBrcmFixup") || p.Device == 0x43a0 || p.Device == 0x43ba) {
				add("ok", aNet, "wifi", "واي فاي Broadcom متعرّف", "Broadcom Wi-Fi is set up", "", "", "", false)
			} else if f.Major >= 14 {
				add("warn", aNet, "wifi", "واي فاي Broadcom اتشال من macOS 14", "Broadcom Wi-Fi was dropped in macOS 14",
					"لو شغال عندك (بـ OpenCore Legacy Patcher مثلًا) سيبه. لو لأ، الإصلاح بيضيف SimpleBCM، وده مشروع جديد بيشغّله من غير تعديل ملفات النظام.",
					"Skip this if it works for you, for example through OpenCore Legacy Patcher. If not, the fix adds SimpleBCM, a young project that runs it without touching system files.", "wifi-broadcom", false,
					"https://github.com/laobamac/SimpleBCM")
			} else {
				add("info", aNet, "wifi", "واي فاي Broadcom", "Broadcom Wi-Fi",
					"الكارت مدعوم. لو مش شغال، الإصلاح بيضيف AirportBrcmFixup.", "The card is supported. If it doesn't work, the fix adds AirportBrcmFixup.", "wifi-broadcom", false)
			}
		case p.Vendor == 0x10ec && isID(p.Device, rtw88):
			add("warn", aNet, "wifi", "واي فاي Realtek ليه تعريف تجريبي", "This Realtek Wi-Fi has an experimental driver",
				p.ID()+". مشروع Feixiao بيدعم العيلة دي، وبيتركّب يدوي من صفحته. الأضمن تغيّر الكارت بـ Intel.",
				p.ID()+". The Feixiao project covers this family and is installed by hand from its page. Swapping in an Intel card is safer.", "", false, "https://github.com/JoMei9019-real/Feixiao")
		case p.Vendor == 0x10ec && isID(p.Device, rtw89):
			add("warn", aNet, "wifi", "واي فاي Realtek ليه تعريف تجريبي", "This Realtek Wi-Fi has an experimental driver",
				p.ID()+". مشروع AirPort_RTW89 بيدعم الكارت ده وبيشغّل AirDrop على بعض الموديلات، بس لسه نسخة تجريبية وبيتركّب يدوي من صفحته.",
				p.ID()+". The AirPort_RTW89 project covers this card, with AirDrop on some models. It is a preview and is installed by hand from its page.", "", false, "https://github.com/FranciumOS-org/AirPort_RTW89")
		case p.Vendor != 0x106b:
			ar, en := "الحل تغيّر الكارت بـ Intel، أو تستخدم كابل أو نت الموبايل بـ USB.", "Swap in an Intel card, or use Ethernet or USB tethering."
			if p.Vendor == 0x168c && f.Major >= 11 {
				ar, en = "كروت Atheros القديمة كانت شغالة لحد macOS 10.15. "+ar, "Older Atheros cards worked up to macOS 10.15. "+en
			}
			add("warn", aNet, "wifi", "كارت الواي فاي ده مالوش تعريف لماك", "This Wi-Fi card has no macOS driver", p.ID()+". "+ar, p.ID()+". "+en, "", false, wifiGuide)
		}
	}

	intelBT, other, bt := len(f.usb(0x8087)) > 0, "", btFix(f)
	for _, u := range f.USB {
		if u.Vendor == 0x0cf3 || u.Vendor == 0x0e8d || u.Vendor == 0x0bda && strings.Contains(strings.ToLower(u.Name), "bluetooth") {
			other = fmt.Sprintf("%s (%04x:%04x)", u.Name, u.Vendor, u.Product)
		}
	}
	switch {
	case f.BTOn:
		add("ok", aNet, "bt", "البلوتوث شغال", "Bluetooth works", "", "", "", false)
	case bt == "bt-intel":
		ar, en := "", ""
		if f.Major >= 26 && !f.arg("-ibtcompatbeta") {
			ar, en = " macOS 26 محتاج كمان ‎-ibtcompatbeta، والإصلاح بيضيفه.", " macOS 26 also needs -ibtcompatbeta, which the fix adds."
		}
		if !intelBT {
			ar += " البلوتوث نفسه مش ظاهر على USB، فلو الإصلاح مانفعش يبقى منفذه ناقص من خريطة USB."
			en += " The Bluetooth module itself is not visible on USB, so if the fix doesn't help its port is missing from your USB map."
		}
		add("warn", aNet, "bt", "البلوتوث مش شغال", "Bluetooth is not working",
			"الإصلاح بيضيف تعريف Intel و BlueToolFixup."+ar, "The fix adds the Intel firmware kext and BlueToolFixup."+en, "bt-intel", true)
	case bt == "bt-broadcom":
		add("warn", aNet, "bt", "بلوتوث Broadcom مش شغال", "Broadcom Bluetooth is not working",
			"الإصلاح بيضيف BrcmPatchRAM والملفات اللي معاه.", "The fix adds BrcmPatchRAM and its companions.", "bt-broadcom", true)
	case other != "":
		add("warn", aNet, "bt", "بلوتوث مالوش تعريف لماك", "This Bluetooth has no macOS driver",
			other+". الحل كارت أو دنجل تاني من الدليل.", other+". Use another card or a dongle from the guide.", "", false, wifiGuide)
	default:
		add("info", aNet, "bt", "البلوتوث مش ظاهر", "Bluetooth not detected",
			"لو الجهاز فيه بلوتوث، غالبًا منفذ USB بتاعه مش في الخريطة.", "If this machine has Bluetooth, its USB port is probably missing from the port map.", "", false, postGuide+"usb/")
	}
}

// ethKext names the driver kext for an Ethernet card, without ".kext".
func ethKext(p PCI) string {
	for _, e := range ethernet {
		if e.Vendor == p.Vendor && isID(p.Device, e.IDs) {
			return e.Kext
		}
	}
	return ""
}

// btFix picks the Bluetooth fix for this machine, or none.
func btFix(f *Facts) string {
	intelWifi := slices.ContainsFunc(f.pci(0x0280), func(p PCI) bool { return p.Vendor == 0x8086 })
	brcm := slices.ContainsFunc(f.USB, func(u USB) bool {
		n := strings.ToLower(u.Name)
		return !(u.Vendor == 0x0a5c && u.Product>>8 == 0x58) && (strings.Contains(n, "bcm") || slices.Contains(brcmBT, u.Vendor) && strings.Contains(n, "bluetooth"))
	})
	switch {
	case len(f.usb(0x8087)) > 0 || intelWifi && !brcm:
		return "bt-intel"
	case brcm:
		return "bt-broadcom"
	}
	return ""
}

// padFix picks the driver for an I2C touchpad, or none.
func padFix(f *Facts) (fix, kind string) {
	switch {
	case !strings.Contains(f.ACPI, "PNP0C50"):
		return "", ""
	case strings.Contains(f.ACPI, "SYNA"), strings.Contains(f.ACPI, "SYN1"), strings.Contains(f.ACPI, "SYN3"):
		return "touchpad-synaptics", "Synaptics"
	case strings.Contains(f.ACPI, "ELAN"):
		return "touchpad-elan", "ELAN"
	}
	return "touchpad-i2c", "I2C"
}

func fingerprint(u USB) bool {
	return u.Vendor == 0x138a || u.Vendor == 0x27c6 || u.Vendor == 0x1c7a || strings.Contains(strings.ToLower(u.Name), "fingerprint")
}

// ethLoaded also accepts other drivers people use for the same chips.
func ethLoaded(f *Facts, k string) bool {
	alt := map[string][]string{
		"IntelMausi": {"IntelMausi", "AppleIntelE1000", "IntelSnowMausi"}, "AppleIGB": {"AppleIGB", "SmallTree", "IntelIGB"}, "AppleIGC": {"AppleIGC"},
		"RealtekRTL8111": {"RealtekRTL8111", "RealtekR1000"}, "RTL812xLucy": {"RTL812xLucy", "LucyRTL8125"}, "AtherosE2200": {"AtherosE2200"}, "IntelLucy": {"IntelLucy", "SmallTree"},
	}
	return f.kext(alt[k]...)
}

func sleep(f *Facts, add addFn) {
	var pm []string
	for _, k := range pmKeys {
		if v := f.PM[k]; v != "" && v != "0" {
			pm = append(pm, k+"="+v)
		}
	}
	if len(pm) > 0 {
		add("warn", aSleep, "sleep", "إعدادات النوم بتصحّي الجهاز لوحده", "Sleep settings can wake the machine",
			"الإعدادات: "+strings.Join(pm, "، ")+". الإصلاح بيقفلها، وتقدر ترجّعها من آخر الصفحة.",
			"Settings: "+strings.Join(pm, ", ")+". The fix turns them off; you can undo it.", "sleep", false)
	} else if len(f.PM) > 0 {
		add("ok", aSleep, "sleep", "إعدادات النوم مظبوطة", "Sleep settings look right", "", "", "", false)
	}
	if len(f.SleepBlockers) > 0 {
		x := strings.Join(f.SleepBlockers, ", ")
		add("info", aSleep, "blockers", "برامج بتمنع النوم دلوقتي", "Apps blocking sleep right now", x, x, "", false)
	}
	if len(f.WakeReasons) > 0 {
		x := strings.Join(f.WakeReasons[max(0, len(f.WakeReasons)-6):], ", ")
		fix, ar, en := "", "", ""
		up := strings.ToUpper(x)
		usb := strings.Contains(up, "XHC") || strings.Contains(up, "XDCI") || strings.Contains(up, "EHC") || strings.Contains(up, "GLAN")
		if name, _ := f.wakeMethod(); usb && name != "" {
			fix = "instant-wake"
			ar, en = " لو الجهاز بيصحى في ثواني بعد ما ينام، الإصلاح بيحلها في الجهاز ده.", " If the machine wakes seconds after sleeping, the fix covers this firmware."
		}
		add("info", aSleep, "wake", "الجهاز صحي بسبب", "Recent wake reasons",
			x+". لو ظهر XHC أو EHC يبقى جهاز USB هو اللي بيصحّيه، والحل خريطة منافذ USB."+ar,
			x+". XHC or EHC means a USB device woke it; a USB port map fixes that."+en, fix, false)
	}
}

func storage(f *Facts, add addFn) {
	if f.SmartBad {
		add("bad", aDisk, "smart", "الهارد بيقول إنه بيخرب", "The disk reports it is failing",
			"انسخ ملفاتك المهمة على هارد تاني دلوقتي، وغيّر الهارد.", "Copy your important files to another disk now, and replace this one.", "", false)
	}
	if f.FreeGB >= 0 && f.FreeGB < 15 {
		add("warn", aDisk, "space", fmt.Sprintf("المساحة الفاضية %d جيجا بس", f.FreeGB), fmt.Sprintf("Only %d GB free", f.FreeGB),
			"ده بيبطّأ النظام وبيمنع التحديثات. فضّي مساحة من الإعدادات › عام › التخزين.", "This slows the system and blocks updates. Free some space from Settings › General › Storage.", "", false)
	}
	if f.USBMax > 15 {
		add("warn", aDisk, "usb", "منافذ USB أكتر من الحد", "Too many USB ports",
			fmt.Sprintf("فيه %d منفذ على متحكم واحد، وماك بيسمح بـ 15. ده سبب مشهور لمشاكل النوم والبلوتوث. الخريطة لازم تتعمل بتوصيل فلاشة في كل منفذ، فاعملها بـ USBToolBox من الويندوز.", f.USBMax),
			fmt.Sprintf("%d ports on one controller; macOS allows 15. This often breaks sleep and Bluetooth. Mapping needs you to plug into every port: use USBToolBox on Windows.", f.USBMax), "", false,
			"https://github.com/USBToolBox/tool")
	}
	if !f.USBX && f.Darwin >= 19 && len(f.USB) > 0 {
		add("info", aDisk, "usbx", "منافذ USB ممكن تشحن ببطء", "USB ports may charge slowly",
			"اختياري: لو الموبايل بيشحن ببطء أو هارد USB بيفصل، الإصلاح بيعرّف ماك قدرة المنافذ.",
			"Optional: if phones charge slowly or USB drives disconnect, the fix tells macOS how much power the ports can give.", "usbx", false)
	}
	if f.NoTrim {
		add("warn", aDisk, "trim", "TRIM مقفول على هارد SATA SSD", "TRIM is off on a SATA SSD",
			"من غيره الهارد بيبطأ مع الوقت. الإصلاح بيفعّله.", "Without it the drive slows down over time. The fix turns it on.", "trim", false)
	}
	if len(f.pci(0x0104)) > 0 {
		add("warn", aDisk, "raid", "التخزين على وضع RAID أو VMD", "Storage is in RAID or VMD mode",
			"ماك مش بيشوف الأقراص اللي وراه. غيّره في الـ BIOS لـ AHCI. لو عليه ويندوز، جهّزه للتغيير الأول وإلا مش هيقوم.",
			"macOS cannot see disks behind it. Switch it to AHCI in the BIOS. If Windows is installed on it, prepare Windows first or it will stop booting.", "", false)
	}
	for _, p := range f.pci(0x0108) {
		if p.Vendor == 0x106b || f.kext("NVMeFix") {
			continue
		}
		if p.Vendor == 0x144d && (p.Device == 0xa808 || p.Device == 0xa809) {
			add("info", aDisk, "nvme", "هارد Samsung NVMe", "Samsung NVMe drive",
				"بعض موديلات الشركات (PM981 و PM991) بتسبب انهيار النظام. لو عندك انهيارات، الإصلاح بيضيف NVMeFix، ولو كملت يبقى غيّر الهارد.",
				"Some OEM models (PM981, PM991) cause panics. If you see panics, the fix adds NVMeFix; if they continue, replace the drive.", "nvme", false)
		} else {
			add("info", aDisk, "nvme", "توفير طاقة هارد NVMe", "NVMe power saving",
				"اختياري: NVMeFix بيحسّن الحرارة واستهلاك الطاقة.", "Optional: NVMeFix lowers heat and power use.", "nvme", false)
		}
		break
	}
	for _, p := range f.PCI {
		if p.Vendor == 0x10ec && p.Class>>16 != 0x02 && isID(p.Device, rtsx) && !f.kext("RealtekCardReader", "rtsx") {
			add("info", aDisk, "card", "قارئ الكروت من غير تعريف", "The card reader has no driver",
				"لو بتستخدم كروت SD، الإصلاح بيضيف تعريف Realtek.", "If you use SD cards, the fix adds the Realtek driver.", "card-reader", false)
			break
		}
	}
}
