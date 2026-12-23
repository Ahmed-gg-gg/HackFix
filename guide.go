package main

import (
	"fmt"
	"slices"
	"strings"
)

// Step is one instruction; Code is something to type or paste.
type Step struct {
	T    T      `json:"t"`
	Code string `json:"code,omitempty"`
	Win  string `json:"win,omitempty"` // a windowsTask that does it, so nothing has to be typed
	Do   string `json:"do,omitempty"`  // the same on a Mac: a window for macOpen, or a task of the page
}

// Section is one chapter of the guide, written for this machine.
type Section struct {
	ID    string `json:"id"`
	Title T      `json:"title"`
	Text  T      `json:"text"`
	Steps []Step `json:"steps"`
	Hard  []Step `json:"hard,omitempty"` // another way, for people at home with commands
	Link  string `json:"link,omitempty"`

	// Apple computers
	State  string `json:"state,omitempty"` // ok, warn, vm (only inside macOS), no
	Limits []T    `json:"limits,omitempty"`
	HardT  T      `json:"hard_t,omitzero"` // heading above Hard
}

// hardWay is the heading above Section.Hard.
var hardWay = T{"الطريقة التانية: على نفس هارد الويندوز (للي متعود على الأوامر بس)", "The other way: on the Windows disk (only if you are at home with commands)"}

const (
	multiboot  = "https://dortania.github.io/OpenCore-Multiboot/"
	usbToolBox = "https://github.com/USBToolBox/tool/releases"
	minMacGB   = 60 // enough for macOS itself, its updates and some apps
)

// biosKeys returns the keys that open the BIOS setup and the boot menu.
func biosKeys(maker, product string) (setup, boot string) {
	m := strings.ToLower(maker)
	has := func(s ...string) bool {
		return slices.ContainsFunc(s, func(x string) bool { return strings.Contains(m, x) })
	}
	switch {
	case strings.HasPrefix(m, "hp"), has("hewlett"):
		return "F10", "F9"
	case has("dell", "alienware"):
		return "F2", "F12"
	case has("lenovo"):
		if strings.Contains(strings.ToLower(product), "think") {
			return "F1", "F12"
		}
		return "F2", "F12"
	case has("asus"):
		return "F2 / Del", "Esc / F8"
	case has("acer"):
		return "F2", "F12"
	case has("micro-star", "msi"):
		return "Del", "F11"
	case has("gigabyte"):
		return "Del", "F12"
	case has("asrock"):
		return "F2 / Del", "F11"
	case has("toshiba", "dynabook", "huawei", "honor", "fujitsu"):
		return "F2", "F12"
	case has("samsung"):
		return "F2", "F10"
	case has("lg electronics"):
		return "F2", "F10"
	case has("razer"):
		return "F1 / Del", "F12"
	case has("intel"):
		return "F2", "F10"
	}
	return "Del / F2", "F12 / F11 / F8 / Esc"
}

// target is where macOS would go on this machine.
func (p *PC) target() (win, other *Disk) {
	for i := range p.Disks {
		d := &p.Disks[i]
		switch {
		case d.Windows:
			win = d
		case d.Bus == "USB" || d.Bus == "SD" || d.Bus == "MMC" || d.GB < minMacGB || badDisk(d.Name):
		case other == nil || d.GB > other.GB:
			other = d
		}
	}
	return
}

// preflight checks what has to change in Windows and the BIOS first.
func (p *PC) preflight() []Part {
	var out []Part
	add := func(id string, area T, status, ar, en string, link string, steps ...Step) {
		out = append(out, Part{ID: id, Area: area, Status: status, Text: T{ar, en}, Link: link, Steps: steps})
	}
	setup, _ := biosKeys(p.Maker, p.Product)
	win, other := p.target()

	if len(p.Tables) == 0 {
		add("acpi", T{"جداول ACPI", "ACPI tables"}, "bad", "معرفتش أقراها من الويندوز، ومن غيرها مش هقدر أبني EFI مظبوط. اقفل البرنامج وافتحه تاني.",
			"They could not be read from Windows, and a correct EFI cannot be built without them. Close the app and open it again.", "")
	}
	aUEFI := T{"وضع الإقلاع", "Boot mode"}
	if p.UEFI {
		add("uefi", aUEFI, "ok", "الويندوز شغال UEFI.", "Windows runs in UEFI mode.", "")
	} else {
		add("uefi", aUEFI, "warn", "الويندوز متسطب بالوضع القديم (Legacy). ماك مع OpenCore محتاج UEFI. لو هتسطّب على نفس الهارد لازم تحوّله الأول، والبيانات بتفضل مكانها.",
			"Windows is installed in the old Legacy mode. OpenCore needs UEFI. To install on the same disk, convert it first; your files stay.", multiboot+"exist/data.html",
			Step{T: T{"خد نسخة من ملفاتك المهمة الأول.", "Back up your important files first."}},
			Step{T: T{"افتح Command Prompt كمسؤول (Run as administrator)، واكتب ده للتأكد إن الهارد ينفع يتحوّل:", "Open Command Prompt as administrator and check that the disk can be converted:"}, Code: "mbr2gpt /validate /allowFullOS"},
			Step{T: T{"لو قال Validation completed successfully، حوّله:", "If it says Validation completed successfully, convert it:"}, Code: "mbr2gpt /convert /allowFullOS"},
			Step{T: T{"ادخل الـ BIOS (" + setup + ") وغيّر وضع الإقلاع لـ UEFI واقفل CSM.", "Enter the BIOS (" + setup + "), set the boot mode to UEFI and turn CSM off."}})
	}
	aLock := T{"تشفير BitLocker", "BitLocker encryption"}
	switch p.BitLocker {
	case 1:
		add("bitlocker", aLock, "warn", "هارد الويندوز متشفّر. أي تغيير في الـ BIOS ممكن يخلي الويندوز يطلب مفتاح طويل، ومن غيره ملفاتك مش هتفتح.",
			"The Windows drive is encrypted. A BIOS change can make Windows ask for a long key, and without it your files stay locked.", "https://aka.ms/myrecoverykey",
			Step{T: T{"افتح الدليل اللي تحت، وصوّر مفتاح الاسترداد أو اكتبه على ورقة.", "Open the guide below and photograph or write down your recovery key."}},
			Step{T: T{"افتح Command Prompt كمسؤول واقفل التشفير، واستنى لحد ما يخلص (ممكن ياخد ساعة أو أكتر):", "Open Command Prompt as administrator, turn encryption off, and wait until it finishes (it can take an hour or more):"}, Code: "manage-bde -off " + "C:"},
			Step{T: T{"الأمر ده بيوريك وصل لفين. كمّل لما يبقى 0%:", "This shows its progress. Go on when it reads 0%:"}, Code: "manage-bde -status C:"})
	case 0:
		add("bitlocker", aLock, "ok", "مقفول.", "Off.", "")
	default:
		add("bitlocker", aLock, "warn", "معرفتش أقرا حالته. من إعدادات الويندوز دوّر على Device encryption أو BitLocker، ولو مفتوح اقفله.",
			"Its state could not be read. Search Windows Settings for Device encryption or BitLocker, and turn it off if it is on.", "https://aka.ms/myrecoverykey")
	}
	aFast := T{"Fast Startup", "Fast Startup"}
	if p.FastStart == 1 {
		add("faststart", aFast, "warn", "مفتوح. الويندوز بيقفل نص قفلة، وده بيلخبط الواي فاي والبلوتوث وأقسام الهارد بينه وبين ماك.",
			"On. Windows then only half shuts down, which upsets Wi-Fi, Bluetooth and shared disks when you switch to macOS.", "",
			Step{T: T{"افتح Command Prompt كمسؤول واكتب:", "Open Command Prompt as administrator and type:"}, Code: "powercfg /h off"})
	} else if p.FastStart == 0 {
		add("faststart", aFast, "ok", "مقفول.", "Off.", "")
	}
	switch p.SecureBoot {
	case 1:
		add("secureboot", T{"Secure Boot", "Secure Boot"}, "warn", "مفتوح، ولازم يتقفل من الـ BIOS عشان OpenCore يقوم. اقفل BitLocker قبله.",
			"On. It must be turned off in the BIOS for OpenCore to start. Turn BitLocker off before it.", "")
	case 0:
		add("secureboot", T{"Secure Boot", "Secure Boot"}, "ok", "مقفول.", "Off.", "")
	}
	if p.raid() {
		add("ahci", T{"وضع الهارد", "Disk mode"}, "warn", "الهارد شغال بوضع RAID أو VMD، وماك مش هيشوفه. حوّله لـ AHCI بالترتيب ده عشان الويندوز يفضل يقوم:",
			"The disk controller is in RAID or VMD mode, which macOS cannot see. Switch to AHCI in this order so that Windows keeps starting:", "",
			Step{T: T{"افتح Command Prompt كمسؤول واكتب:", "Open Command Prompt as administrator and type:"}, Code: "bcdedit /set {current} safeboot minimal"},
			Step{T: T{"اعمل إعادة تشغيل وادخل الـ BIOS (" + setup + ")، وغيّر SATA Mode لـ AHCI أو اقفل Intel VMD / RST.", "Restart into the BIOS (" + setup + ") and set SATA Mode to AHCI, or turn Intel VMD / RST off."}},
			Step{T: T{"الويندوز هيفتح في Safe Mode. افتح Command Prompt كمسؤول، واكتب ده وبعده اعمل إعادة تشغيل:", "Windows starts in Safe Mode. Open Command Prompt as administrator, type this, then restart:"}, Code: "bcdedit /deletevalue {current} safeboot"})
	}
	aRAM := T{"الرامات", "Memory"}
	switch {
	case p.RAM == 0:
	case p.RAM < 4:
		add("ram", aRAM, "bad", fmt.Sprintf("%d جيجا. ماك محتاج 4 على الأقل.", p.RAM), fmt.Sprintf("%d GB. macOS needs at least 4.", p.RAM), "")
	case p.RAM < 8:
		add("ram", aRAM, "warn", fmt.Sprintf("%d جيجا. هيشتغل، بس 8 أو أكتر أريح بكتير.", p.RAM), fmt.Sprintf("%d GB. It will run, but 8 or more is far more comfortable.", p.RAM), "")
	default:
		add("ram", aRAM, "ok", fmt.Sprintf("%d جيجا.", p.RAM), fmt.Sprintf("%d GB.", p.RAM), "")
	}
	aDisk := T{"مكان لماك", "Room for macOS"}
	switch {
	case other != nil:
		add("room", aDisk, "ok", "عندك هارد تاني غير بتاع الويندوز ("+other.Name+"، "+fmt.Sprint(other.GB)+" جيجا). ده أسهل وأأمن مكان لماك.",
			"There is a second disk besides the Windows one ("+other.Name+", "+fmt.Sprint(other.GB)+" GB). That is the easiest and safest place for macOS.", "")
	case win == nil:
		add("room", aDisk, "warn", fmt.Sprintf("معرفتش أقرا الأقراص. محتاج %d جيجا فاضية على الأقل.", minMacGB), fmt.Sprintf("The disks could not be read. At least %d GB is needed.", minMacGB), "")
	case win.Free+win.WinFree < minMacGB:
		add("room", aDisk, "warn", fmt.Sprintf("الفاضي على هارد الويندوز %d جيجا بس، وماك محتاج %d على الأقل. فضّي مكان أو ركّب هارد تاني.", win.Free+win.WinFree, minMacGB),
			fmt.Sprintf("Only %d GB is free on the Windows disk, and macOS needs at least %d. Free some space or add a disk.", win.Free+win.WinFree, minMacGB), "")
	case win.GPT && win.ESP > 0 && win.ESP < 200:
		add("room", aDisk, "warn", fmt.Sprintf("فيه مكان على هارد الويندوز، بس قسم الـ EFI فيه %d ميجا وماك محتاج 200. خطوات تكبيره في «ماك جنب الويندوز».", win.ESP),
			fmt.Sprintf("There is room on the Windows disk, but its EFI partition is %d MB and macOS needs 200. The steps to enlarge it are under macOS next to Windows.", win.ESP), "")
	default:
		add("room", aDisk, "ok", fmt.Sprintf("فيه مكان على هارد الويندوز (%d جيجا فاضية).", win.Free+win.WinFree), fmt.Sprintf("There is room on the Windows disk (%d GB free).", win.Free+win.WinFree), "")
	}
	return out
}

// guide writes the instructions for this machine and macOS version.
func (p *PC) guide(v macVer) []Section {
	setup, boot := biosKeys(p.Maker, p.Product)
	c, _, _ := p.chip()
	win, other := p.target()
	_, tr := p.facts(v).trial()
	st := func(ar, en string, code ...string) Step { return Step{T: T{ar, en}, Code: strings.Join(code, "\n")} }
	var out []Section

	// Where macOS goes
	dual := Section{ID: "dual", Title: T{"ماك جنب الويندوز", "macOS next to Windows"}, Link: multiboot}
	add := func(s ...Step) { dual.Steps = append(dual.Steps, s...) }
	switch {
	case other != nil:
		dual.Text = T{"عندك هارد تاني، فماك هيبقى عليه لوحده والويندوز مش هيتلمس.", "You have a second disk, so macOS gets it to itself and Windows is not touched."}
		add(st("انقل أي ملفات مهمة من "+other.Name+" ("+fmt.Sprint(other.GB)+" جيجا)، لأنه هيتمسح كله.", "Move anything important off "+other.Name+" ("+fmt.Sprint(other.GB)+" GB); it will be erased completely."),
			st("وقت التسطيب، في Disk Utility اختار الهارد ده بالاسم والحجم، واعمله Erase: النوع APFS و Scheme يبقى GUID Partition Map.", "While installing, pick this disk by name and size in Disk Utility and Erase it: APFS, with the GUID Partition Map scheme."),
			st("لو قلقان تمسح الهارد الغلط، افصل هارد الويندوز لحد ما التسطيب يخلص.", "If you worry about erasing the wrong disk, unplug the Windows one until the installation is over."))
	default:
		dual.Text = T{"الاتنين هيبقوا على نفس الهارد. اعمل الخطوات دي من الويندوز قبل التسطيب، وخد نسخة من ملفاتك المهمة على هارد خارجي الأول.",
			"Both systems will share one disk. Do these steps in Windows before installing, and first back up your important files to an external drive."}
		n := "N"
		if win != nil {
			n = fmt.Sprint(win.Number)
		}
		easy := add
		small := win == nil || win.ESP < 200
		if small {
			size := "100"
			if win != nil && win.ESP > 0 {
				size = fmt.Sprint(win.ESP)
			}
			dual.Text = T{"الأسهل والأأمن إن ماك يبقى على هارد لوحده. على نفس هارد الويندوز محتاج أوامر صعبة، لأن قسم الـ EFI فيه " + size + " ميجا وماك بيطلب 200.",
				"The easiest and safest way is to give macOS a disk of its own. Sharing the Windows disk takes difficult commands, because its EFI partition is " + size + " MB and macOS asks for 200."}
			add(st(fmt.Sprintf("ركّب هارد تاني (%d جيجا أو أكتر، والأحسن SSD). لو الجهاز مفيهوش مكان، SSD خارجي بكابل USB 3 ينفع.", max(minMacGB, 120)),
				fmt.Sprintf("Add a second disk (%d GB or more, ideally an SSD). If there is no room inside the machine, an external SSD on a USB 3 cable will do.", max(minMacGB, 120))),
				st("وقت التسطيب، في Disk Utility اختار الهارد ده بالاسم والحجم، واعمله Erase: النوع APFS و Scheme يبقى GUID Partition Map. ماتلمسش هارد الويندوز.",
					"While installing, pick this disk by name and size in Disk Utility and Erase it: APFS, with the GUID Partition Map scheme. Leave the Windows disk alone."))
			add = func(s ...Step) { dual.Hard = append(dual.Hard, s...) }
			add(st("خد نسخة من ملفاتك المهمة على هارد خارجي الأول.", "Back up your important files to an external drive first."))
		}
		if win != nil && !win.GPT {
			add(st("الهارد نوعه MBR. حوّله لـ GPT الأول (الخطوات في فحص الجهاز، عند «وضع الإقلاع»).", "This disk is MBR. Convert it to GPT first (see Boot mode in the machine check)."))
		}
		open := st("افتح Disk Management (زرار الويندوز + X).", "Open Disk Management (Windows + X).")
		open.Win = "disks"
		add(open,
			st(fmt.Sprintf("كليك يمين على C: واختار Shrink Volume، واكتب المساحة اللي عايزها لماك بالميجا (%d جيجا = %d). الأحسن 100 جيجا أو أكتر.", minMacGB, minMacGB*1024),
				fmt.Sprintf("Right-click C:, choose Shrink Volume and type the space for macOS in MB (%d GB = %d). 100 GB or more is better.", minMacGB, minMacGB*1024)))
		if small {
			add(st("اعمل قسم EFI أكبر في المساحة اللي فضيت. افتح Command Prompt كمسؤول، واكتب الأوامر دي سطر سطر:",
				"Make a larger EFI partition in the space you just freed. Open Command Prompt as administrator and type these lines one by one:",
				"diskpart", "list disk", "select disk "+n, "create partition efi size=300", "format quick fs=fat32 label=EFI", "assign letter=S", "exit"),
				st("انقل إقلاع الويندوز للقسم الجديد:", "Move the Windows boot files to the new partition:", "bcdboot C:\\Windows /s S: /f UEFI"),
				st("اتأكد إن السطر device بقى partition=S:", "Check that the device line now reads partition=S:", "bcdedit /enum {bootmgr}"),
				st("اعمل إعادة تشغيل. لو الويندوز فتح عادي، امسح القسم القديم بس (نوعه System)، لأن وجود اتنين بيعمل مشاكل. X هو رقمه اللي هيظهر في القايمة، وراجع الحجم مرتين. دي أخطر خطوة هنا: لو مش متأكد، ماتعملهاش واسأل حد فاهم.",
					"Restart. If Windows starts normally, delete only the old one (type System), because two of them cause trouble. X is its number in the list; check the size twice. This is the riskiest step here: if you are not sure, leave it and ask someone who knows.",
					"diskpart", "select disk "+n, "list partition", "select partition X", "delete partition override", "exit"))
		}
		add(st("في Disk Management، كليك يمين على المساحة الفاضية واعمل New Simple Volume. اختار exFAT وسمّيه MAC عشان تعرفه وقت التسطيب.",
			"In Disk Management, right-click the free space and make a New Simple Volume. Choose exFAT and name it MAC so you can recognise it while installing."),
			st("وقت التسطيب، في Disk Utility اختار MAC بس من تحت الهارد، واعمله Erase كـ APFS. ماتعملش Erase للهارد كله، لأن ده بيمسح الويندوز.",
				"While installing, select only MAC under the disk in Disk Utility and Erase it as APFS. Never erase the whole disk; that would wipe Windows."))
		add = easy
	}
	clock := st("لو الساعة بتتلخبط بين النظامين بعد كده، ارجع هنا واظبطها.", "If the clock is wrong after switching systems later on, come back here and fix it.",
		`reg add "HKLM\SYSTEM\CurrentControlSet\Control\TimeZoneInformation" /v RealTimeIsUniversal /t REG_DWORD /d 1 /f`)
	clock.Win = "clock"
	add(st("بعد التسطيب، قايمة OpenCore هتوريك ماك والويندوز كل ما تفتح الجهاز. لو الويندوز فتح لوحده، ادخل الـ BIOS وخلي OpenCore أول واحد في ترتيب الإقلاع.",
		"After installing, the OpenCore menu offers macOS and Windows at every start. If Windows starts by itself, put OpenCore first in the BIOS boot order."),
		clock)
	out = append(out, dual)

	// BIOS
	bios := Section{ID: "bios", Title: T{"إعدادات الـ BIOS", "BIOS settings"},
		Text: T{"اقفل الجهاز وافتحه وانت بتدوس " + setup + " كذا مرة. الأسماء بتختلف من جهاز للتاني، ولو مالقيتش اختيار منهم عدّيه عادي.",
			"Turn the machine on while tapping " + setup + ". Names vary between machines; skip any option you cannot find."},
		Steps: []Step{
			st("اقفل: Secure Boot", "Turn off: Secure Boot"),
			st("اقفل: Fast Boot", "Turn off: Fast Boot"),
			st("اقفل: CSM أو Legacy Boot، وخلي الوضع UEFI بس", "Turn off: CSM or Legacy Boot, and use UEFI only"),
		}, Link: installGuide}
	bs := &bios.Steps
	if p.AMD {
		*bs = append(*bs, st("اقفل: IOMMU", "Turn off: IOMMU"))
	} else {
		*bs = append(*bs, st("اقفل: VT-d (لو كارت شبكتك Aquantia سيبه مفتوح)", "Turn off: VT-d (leave it on if your network card is an Aquantia)"),
			st("اقفل: CFG Lock لو موجود", "Turn off: CFG Lock, if it is there"), st("اقفل: Intel SGX و Platform Trust", "Turn off: Intel SGX and Platform Trust"))
	}
	if tr == routes["nvidia"] {
		*bs = append(*bs, st("افتح: Above 4G Decoding و Resizable BAR", "Turn on: Above 4G Decoding and Resizable BAR"))
	} else {
		*bs = append(*bs, st("افتح: Above 4G Decoding، ومعاه اقفل Resizable BAR", "Turn on: Above 4G Decoding, and turn Resizable BAR off"))
	}
	*bs = append(*bs, st("خلي SATA Mode على AHCI"+raidNote(p).Ar, "Set SATA Mode to AHCI"+raidNote(p).En))
	if tr != nil {
		*bs = append(*bs, tr.Before...)
	}
	if tr != routes["xe"] && !p.AMD && slices.ContainsFunc(p.gpus(), func(g PCI) bool { return g.Vendor == 0x8086 }) {
		*bs = append(*bs, st("خلي DVMT Pre-Allocated على 64MB أو أكتر لو موجود", "Set DVMT Pre-Allocated to 64MB or more, if it is there"))
	}
	if strings.EqualFold(p.Maker, "Acer") {
		*bs = append(*bs, st("في Acer: اعمل Supervisor Password الأول عشان Secure Boot يتفتح للتعديل، وافتح F12 Boot Menu", "On Acer: set a Supervisor Password first so Secure Boot can be changed, and turn on the F12 Boot Menu"))
	}
	*bs = append(*bs, st("احفظ واخرج (غالبًا F10).", "Save and exit (usually F10)."))
	out = append(out, bios)

	// Installing
	install := Section{ID: "install", Title: T{"تسطيب ماك", "Installing macOS"},
		Text: T{"من هنا انت برّه الويندوز. افتح الصفحة دي من موبايلك، أو صوّرها: نفس الدليل محفوظ على الفلاشة في ملف HackFix-Guide.html.",
			"From here you are outside Windows. Keep this page on your phone or photograph it: the same guide is saved on the drive as HackFix-Guide.html."},
		Steps: []Step{
			st("وصّل النت بكابل، أو آيفون مشارك النت بكابل USB. التسطيب بينزّل حوالي 13 جيجا من Apple.", "Connect a network cable, or an iPhone sharing its connection over USB. The installer downloads about 13 GB from Apple."),
			st("سيب الفلاشة في الجهاز وافتحه وانت بتدوس "+boot+" كذا مرة، واختار الفلاشة (اللي جنبها كلمة UEFI).", "Leave the drive plugged in, turn the machine on while tapping "+boot+", and choose the drive (the entry marked UEFI)."),
			st("هتظهر قايمة OpenCore. اختار macOS Base System، أو اللي اسمه آخره (dmg).", "The OpenCore menu appears. Choose macOS Base System, or the entry ending in (dmg)."),
			st("هيظهر كلام كتير على الشاشة. ده طبيعي وممكن ياخد 10 دقايق. لو وقف أكتر من كده، صوّر الشاشة، وارجع للويندوز وافتح HackFix ودوس «وقفت؟».", "A lot of text appears. That is normal and can take 10 minutes. If it stops for longer, photograph the screen, go back to Windows, open HackFix and press Stuck?"),
			st("افتح Disk Utility، ومن View اختار Show All Devices، وجهّز المكان زي ما مكتوب في «ماك جنب الويندوز». اقفلها بعد ما تخلص.", "Open Disk Utility, choose View > Show All Devices, and prepare the space as described under macOS next to Windows. Quit it when done."),
			st("اختار Reinstall macOS "+v.Name+" وكمّل.", "Choose Reinstall macOS "+v.Name+" and continue."),
			st("الجهاز هيعمل إعادة تشغيل 3 أو 4 مرات. كل مرة ادخل من الفلاشة، واختار macOS Installer، ولما يختفي اختار اسم الهارد بتاع ماك.", "The machine restarts 3 or 4 times. Each time start from the drive and choose macOS Installer; once that is gone, choose the name of your macOS disk."),
			st("في أول تشغيل، عدّي خطوة Apple ID واعملها بعدين.", "On the first start, skip the Apple ID step and do it later."),
		}, Link: installGuide + "installation/installation-process.html"}
	out = append(out, install)

	after := Section{ID: "after", Title: T{"بعد التسطيب", "After installing"},
		Text: T{"نسخة الماك من HackFix موجودة على الفلاشة جاهزة. هي اللي هتكمّل معاك من جوه ماك.", "The Mac edition of HackFix is waiting on the drive. It takes over from inside macOS."},
		Steps: []Step{
			st("افتح الفلاشة من Finder، ودوس مرتين على HackFix-Mac.zip، وانقل HackFix لفولدر Applications وافتحه.", "Open the drive in Finder, double-click HackFix-Mac.zip, move HackFix to Applications and open it."),
			st("هيقولك إن الجهاز قام من الفلاشة. دوس «انقله للهارد» عشان يقوم من غيرها بعد كده. سيب الفلاشة عندك للطوارئ.", "It tells you that the machine started from the drive. Press Move it to the disk, so it starts without the drive from then on. Keep the drive for emergencies."),
			st("دوس «صلّح كل حاجة» لو ظهر. ولو لقيت حاجة مش شغالة (الصوت، الإضاءة، التاتش باد)، دوس عليها من القايمة، والتطبيق هيجرّب الحلول واحد ورا التاني.", "Press Fix everything if it is there. If something does not work (sound, brightness, touchpad), press it in the list and the app tries one solution after another."),
			st("اختياري: لو مدخل USB بطيء أو مش شغال، اعمل خريطة للمنافذ بأداة USBToolBox من الويندوز. اللي بيطلع منها ملف اسمه UTBMap.kext: حطه في EFI/OC/Kexts على الفلاشة، وافتح HackFix، ومن «للمحترفين» اختار «تسجيل الكيكستات اللي ضفتها بنفسك».", "Optional: if a USB port is slow or dead, map the ports with the USBToolBox tool in Windows. It produces UTBMap.kext: put that in EFI/OC/Kexts on the drive, open HackFix and, under For experts, choose Register kexts you added yourself.", usbToolBox),
			st("iMessage و FaceTime محتاجين رقم سيريال خاص بيك. HackFix مش بيعمل أرقام، والدليل بيشرحها.", "iMessage and FaceTime need a serial number of your own. HackFix does not make them; the guide explains how."),
		}, Link: "https://dortania.github.io/OpenCore-Post-Install/universal/iservices.html"}
	if tr != nil { // right after HackFix is in place
		after.Steps = slices.Insert(after.Steps, 2, tr.After...)
	}
	if slices.ContainsFunc(p.PCI, func(x PCI) bool { return x.Class>>8 == 0x0280 && x.Vendor == 0x8086 }) {
		after.Steps = append(after.Steps, st("للواي فاي نزّل HeliPort على ماك، وهو اللي هيوريك الشبكات.", "For Wi-Fi, get HeliPort on the Mac; it lists the networks.", "https://github.com/OpenIntelWireless/HeliPort/releases"))
	}
	if c.Key == "zen" || c.Key == "fx" {
		after.Steps = append(after.Steps, st("مع AMD، قبل أي تحديث كبير لماك حدّث باتشات AMD من التطبيق الأول.", "On AMD, refresh the AMD patches from the app before any major macOS update."))
	}
	return append(out, after)
}

func raidNote(p *PC) T {
	if p.raid() {
		return T{" (اعمل خطوات «وضع الهارد» في فحص الجهاز الأول، وإلا الويندوز مش هيقوم)", " (first follow Disk mode in the machine check, or Windows will not start)"}
	}
	return T{}
}
