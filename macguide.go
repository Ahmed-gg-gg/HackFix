package main

import (
	"fmt"
	"strings"
)

const (
	winISO    = "https://www.microsoft.com/software-download/windows10ISO"
	fusionURL = "https://www.vmware.com/products/desktop-hypervisor/workstation-and-fusion"
	asahiURL  = "https://asahilinux.org/"
	t2URL     = "https://wiki.t2linux.org/"
	bootcamp  = "https://support.apple.com/guide/bootcamp-assistant/bcmp59c41c31/mac"

	reinstall = "https://support.apple.com/HT204904"
)

func st(ar, en string) Step      { return Step{T: T{ar, en}} }
func sto(do, ar, en string) Step { return Step{T: T{ar, en}, Do: do} }
func stc(c, ar, en string) Step  { return Step{T: T{ar, en}, Code: c} }
func (l Latest) title() T {
	if l.Name == "" {
		return T{"آخر نسخة macOS لجهازك", "the newest macOS for this Mac"}
	}
	n := l.ID
	if l.Version != "" {
		n = l.Version
	}
	s := "macOS " + l.Name + " (" + n + ")"
	return T{"\u2066" + s + "\u2069", s}
}

var backup = st("خد نسخة احتياطية من ملفاتك على هارد خارجي الأول. من الماك: System Settings › General › Time Machine.",
	"Back up your files to an external disk first. On macOS: System Settings > General > Time Machine.")

// guide is everything about other systems on this Mac: what fits, how to put
// it on, how to take it off, and how to get back to macOS. l is nil when the
// disk is not known.
func (m *Mac) guide(v Latest, l *layout) []Section {
	return []Section{m.windowsGuide(l), m.linuxGuide(l), m.unWindows(l), m.unLinux(l), m.toMacOS(v)}
}

func (m *Mac) windowsGuide(l *layout) Section {
	s := Section{ID: "windows", Title: T{"تثبيت ويندوز", "Installing Windows"}, State: "ok"}
	if m.Kind == "arm" {
		s.State, s.Link = "vm", fusionURL
		s.Text = T{"أجهزة M مش بينزل عليها ويندوز لوحده جنب الماك، ومفيش طريقة لده. اللي ينفع: ويندوز 11 يشتغل جوه الماك في برنامج، زي أي نافذة.",
			"Windows cannot be installed next to macOS on Apple silicon; there is no way to do that. What works: Windows 11 inside macOS, in a program, like any other window."}
		s.Limits = []T{
			{"الألعاب التقيلة، والألعاب اللي فيها حماية ضد الغش، غالبًا مش هتشتغل", "Heavy games, and games with anti-cheat, mostly do not work"},
			{"محتاج 8 جيجا رام على الأقل (16 أحسن) و64 جيجا فاضية", "Takes at least 8 GB of memory (16 is better) and 64 GB of free space"},
			{"مفتاح تفعيل ويندوز بتشتريه إنت من Microsoft", "The Windows licence is yours to buy from Microsoft"},
		}
		if m.RAM > 0 && m.RAM < 16 {
			s.Limits = append(s.Limits, T{fmt.Sprintf("جهازك فيه %d جيجا رام، فاقفل البرامج التانية وويندوز شغال", m.RAM), fmt.Sprintf("This Mac has %d GB of memory, so close other programs while Windows runs", m.RAM)})
		}
		s.Steps = []Step{
			stc(fusionURL, "نزّل VMware Fusion من موقع VMware. مجاني، وممكن يطلب منك تعمل حساب.", "Download VMware Fusion from VMware. It is free, and may ask you to make an account."),
			st("ركّبه وافتحه، ودوس على علامة + ثم New.", "Install and open it, then press + and New."),
			st("اختار Get Windows from Microsoft. البرنامج هينزّل ويندوز 11 المناسب لوحده.", "Choose Get Windows from Microsoft. The program downloads the right Windows 11 by itself."),
			st("كمّل الخطوات لحد ما ويندوز يفتح. لو قالك مفيش نت: من قايمة Virtual Machine اختار Install VMware Tools.", "Follow the steps until Windows opens. If it says there is no internet, choose Virtual Machine > Install VMware Tools."),
		}
		s.HardT = T{"برامج تانية بتعمل نفس الحاجة", "Other programs that do the same"}
		s.Hard = []Step{
			stc("https://www.parallels.com/", "Parallels Desktop: مدفوع، وأسهلهم.", "Parallels Desktop: paid, and the easiest."),
			stc("https://mac.getutm.app/", "UTM: مجاني، بس أبطأ في الرسومات.", "UTM: free, but slower with graphics."),
		}
		return s
	}
	s.Link = bootcamp
	s.Text = T{"بينزل جنب الماك ببرنامج Apple نفسه (Boot Camp Assistant)، وبتختار النظام وانت بتفتح الجهاز.",
		"Goes next to macOS with Apple's own program (Boot Camp Assistant). You choose the system when the Mac starts."}
	s.Limits = []T{
		{"Apple بتدعم ويندوز 10 بس. ويندوز 11 مش مدعوم على أجهزة Intel من Apple.", "Apple supports Windows 10 only. Windows 11 is not supported on Intel Macs."},
		{"ويندوز 10 دعمه العادي خلص، والتحديثات الأمنية الإضافية للأفراد آخرها أكتوبر 2027", "Regular support for Windows 10 has ended; the extra security updates for consumers run until October 2027"},
		{"محتاج 64 جيجا فاضية على الأقل، و128 أحسن", "Takes at least 64 GB of free space, 128 is better"},
		{"بصمة الإصبع وبعض حركات التاتش مش بيشتغلوا في ويندوز", "Touch ID and some trackpad gestures do not work in Windows"},
	}
	if l != nil {
		if l.has("windows") {
			s.State = "warn"
			s.Limits = append([]T{{"ويندوز موجود على الجهاز بالفعل", "Windows is already on this Mac"}}, s.Limits...)
		} else if l.has("linux") {
			s.State = "warn"
			s.Limits = append([]T{{"فيه لينكس على الهارد. Boot Camp بيرفض يشتغل وهو موجود، فامسحه الأول.", "Linux is on the disk. Boot Camp refuses to work while it is there, so remove it first."}}, s.Limits...)
		}
		if l.Free > 0 && l.Free < 75e9 {
			s.State = "no"
			s.Limits = append([]T{{fmt.Sprintf("المساحة الفاضية %d جيجا بس. فضّي لحد 75 على الأقل.", l.Free/1e9), fmt.Sprintf("Only %d GB are free. Make that at least 75.", l.Free/1e9)}}, s.Limits...)
		}
	}
	s.Steps = []Step{
		backup,
		stc(winISO, "نزّل ويندوز 10 من موقع Microsoft: اختار Windows 10 ثم اللغة ثم 64-bit Download.", "Download Windows 10 from Microsoft: choose Windows 10, the language, then 64-bit Download."),
		sto("bootcamp", "افتح Boot Camp Assistant (في Applications › Utilities)، واختار ملف ويندوز اللي نزل.", "Open Boot Camp Assistant (in Applications > Utilities) and choose the Windows file you downloaded."),
		st("اسحب الخط اللي بين الماك وويندوز وحدد مساحة ويندوز. مش هتعرف تكبّرها بعدين، فاختار صح من الأول. دوس Install.", "Drag the line between macOS and Windows to set the size for Windows. It cannot grow later, so choose well now. Press Install."),
		st("الجهاز هيعيد التشغيل ويفتح تثبيت ويندوز. لو سألك على المفتاح ومش معاك، دوس I don't have a product key. لو سألك على القسم، اختار اللي اسمه BOOTCAMP بس.", "The Mac restarts into the Windows setup. Without a key, press I don't have a product key. If it asks for a partition, choose only the one called BOOTCAMP."),
		st("أول ما ويندوز يفتح هتظهر نافذة Boot Camp. دوس Install: دي تعريفات Apple للصوت والواي فاي والكيبورد.", "Once Windows opens, the Boot Camp window appears. Press Install: these are Apple's drivers for sound, Wi-Fi and the keyboard."),
		st("عشان تختار النظام: دوس على Option (Alt) وانت بتفتح الجهاز.", "To choose the system, hold Option (Alt) while the Mac starts."),
	}
	return s
}

func (m *Mac) linuxGuide(l *layout) Section {
	s := Section{ID: "linux", Title: T{"تثبيت لينكس", "Installing Linux"}, State: "ok"}
	if l != nil && (l.has("linux") || l.has("stub")) {
		s.Limits = append(s.Limits, T{"لينكس موجود على الجهاز بالفعل", "Linux is already on this Mac"})
		s.State = "warn"
	}
	if m.Kind == "arm" {
		s.Link = asahiURL
		s.Text = T{"بينزل جنب الماك ببرنامج مشروع Asahi Linux الرسمي. الماك بيفضل موجود ولازم يفضل.",
			"Goes next to macOS with the official installer of the Asahi Linux project. macOS stays, and has to stay."}
		s.Limits = append(s.Limits,
			T{"بينزل على M1 وM2 وM3 (ماعدا Mac Studio بمعالج M3 Ultra). M4 والأحدث لسه.", "Works on M1, M2 and M3 (except the Mac Studio with M3 Ultra). M4 and later: not yet."},
			T{"بصمة الإصبع مش شغالة، والشاشة الخارجية عن طريق USB-C لسه تحت التطوير", "Touch ID does not work, and external screens over USB-C are still in development"},
			T{"لازم يفضل 38 جيجا فاضية للماك، فوق المساحة اللي هتديها للينكس", "macOS must keep 38 GB free, on top of the space you give to Linux"})
		if strings.HasPrefix(m.Chip, "M3") {
			s.State = "warn"
			s.Limits = append(s.Limits, T{"على M3 تسريع كارت الشاشة لسه مش جاهز، فالرسومات هتبقى بطيئة", "On M3 the graphics are not accelerated yet, so they are slow"})
		}
		if m.Real && !m.Other {
			if ok, why := m.asahi(); !ok {
				s.State, s.Limits = "no", []T{why}
				return s
			}
		}
		if l != nil && l.Free > 0 && l.Free < 70e9 {
			s.State = "no"
			s.Limits = append([]T{{fmt.Sprintf("المساحة الفاضية %d جيجا بس. فضّي لحد 70 على الأقل.", l.Free/1e9), fmt.Sprintf("Only %d GB are free. Make that at least 70.", l.Free/1e9)}}, s.Limits...)
		}
		s.Steps = []Step{
			backup,
			{T: T{"افتح برنامج Asahi. هيفتح في نافذة Terminal ويطلب الباسورد بتاع الماك (مش هيظهر وانت بتكتبه).", "Open the Asahi installer. It runs in a Terminal window and asks for the password of this Mac (nothing shows while you type)."}, Do: "asahi", Code: "curl https://alx.sh | sh"},
			st("هيسألك تعمل إيه: اكتب r ودوس Enter عشان يصغّر الماك ويفضّي مساحة، واكتب المساحة اللي تسيبها للماك.", "It asks what to do: type r and press Enter to shrink macOS and make room, then type the size macOS keeps."),
			st("بعدها اختار f للتثبيت في المساحة الفاضية، واختار Fedora Asahi Remix، واسم للنظام.", "Then choose f to install into the free space, choose Fedora Asahi Remix, and a name."),
			st("في الآخر هيقولك يقفل الجهاز. اقرا اللي مكتوب على الشاشة، واستنى 25 ثانية والجهاز مقفول.", "At the end it shuts the Mac down. Read what is on the screen, and wait 25 seconds with the Mac off."),
			st("دوس على زرار الباور وفضل دايس لحد ما يظهر Loading startup options، واختار النظام الجديد، وكمّل الخطوات اللي هتظهر.", "Press and keep holding the power button until Loading startup options appears, choose the new system, and follow what it says."),
			st("عشان ترجع للماك: فضل دايس على زرار الباور واختار Macintosh HD.", "To get back to macOS, hold the power button and choose Macintosh HD."),
		}
		return s
	}
	t2 := m.Kind == "t2"
	s.Text = T{"أوبنتو جنب الماك. HackFix بينزّل النسخة المناسبة لجهازك ويجهّز الفلاشة، وإنت بتختار المساحة.",
		"Ubuntu next to macOS. HackFix downloads the version for this Mac and prepares the USB drive; you choose the space."}
	if t2 {
		s.Link, s.State = t2URL, "warn"
		s.Limits = append(s.Limits,
			T{"جهازك فيه شريحة T2، فلازم نسخة أوبنتو بتاعة مشروع t2linux. النسخة العادية الكيبورد والتاتش مش بيشتغلوا فيها.", "This Mac has the T2 chip, so it takes the Ubuntu of the t2linux project. In the regular one the keyboard and trackpad do not work."},
			T{"النوم والبلوتوث بيشتغلوا على بعض الموديلات بس", "Sleep and Bluetooth work on some models only"},
			T{"الواي فاي محتاج خطوة بعد التثبيت (مكتوبة تحت)", "Wi-Fi needs one step after installing (see below)"})
	} else {
		s.Limits = append(s.Limits,
			T{"الواي فاي في أجهزة كتير محتاج نت بسلك أو من الموبايل بالـ USB وقت التثبيت", "On many Macs, Wi-Fi needs a cable or a phone connected by USB while installing"},
			T{"موديلات 2016 و2017: الصوت والنوم فيهم مشاكل", "2016 and 2017 models have trouble with sound and sleep"})
	}
	if m.RAM > 0 && m.RAM < 6 {
		s.Limits = append(s.Limits, T{fmt.Sprintf("جهازك فيه %d جيجا رام وأوبنتو هيبقى بطيء عليه", m.RAM), fmt.Sprintf("With %d GB of memory, Ubuntu will be slow", m.RAM)})
	}
	if l != nil && l.Free > 0 && l.Free < 50e9 {
		s.State = "no"
		s.Limits = append([]T{{fmt.Sprintf("المساحة الفاضية %d جيجا بس. فضّي لحد 50 على الأقل.", l.Free/1e9), fmt.Sprintf("Only %d GB are free. Make that at least 50.", l.Free/1e9)}}, s.Limits...)
	}
	s.Steps = []Step{
		backup,
		sto("linuxusb", "جهّز فلاشة 8 جيجا أو أكتر. كل اللي عليها هيتمسح.", "Prepare a USB drive of 8 GB or more. Everything on it is erased."),
		sto("disks", "فضّي مساحة: افتح Disk Utility، واختار هارد الماك، ودوس Partition ثم +، ولو سألك اختار Add Partition (مش Add Volume). سمّيه LINUX، ونوعه ExFAT، وحدد المساحة (40 جيجا أو أكتر).",
			"Make room: open Disk Utility, choose the disk of the Mac, press Partition, then +, and if asked choose Add Partition (not Add Volume). Name it LINUX, format ExFAT, and set the size (40 GB or more)."),
	}
	if t2 {
		s.Steps = append(s.Steps, st("اسمح بالإقلاع من فلاشة: اقفل الجهاز، وافتحه وانت دايس Command-R. من فوق: Utilities › Startup Security Utility. اختار No Security و Allow booting from external media.",
			"Allow starting from a drive: shut down, then start while holding Command-R. In the menu: Utilities > Startup Security Utility. Choose No Security and Allow booting from external media."))
	}
	s.Steps = append(s.Steps,
		st("وصّل الفلاشة، واعمل إعادة تشغيل وانت دايس على Option (Alt). اختار EFI Boot البرتقاني. لو فيه اتنين، اللي على اليمين.", "Plug in the drive and restart while holding Option (Alt). Choose the orange EFI Boot; if there are two, the one on the right."),
		st("ابدأ تثبيت أوبنتو. لو ظهر اختيار البرامج الإضافية (third-party software) علّم عليه.", "Start installing Ubuntu. If it offers third-party software, tick it."),
		st("أهم خطوة: لما يسأل عن طريقة التثبيت اختار Manual installation. ماتختارش Erase disk أبدًا، ده بيمسح الماك.", "The most important step: when asked how to install, choose Manual installation. Never choose Erase disk; that wipes macOS."),
		st("اختار القسم اللي عملته (هتعرفه من المساحة ونوعه exfat)، دوس Change، وخليه Ext4 و Mount point يبقى /. سيب الباقي زي ما هو وكمّل.", "Choose the partition you made (you know it by its size and the type exfat), press Change, set Ext4 and mount point /. Leave the rest as it is and go on."))
	if t2 {
		s.Steps = append(s.Steps, stc("get-apple-firmware get_from_macos", "الواي فاي: بعد ما أوبنتو يفتح، افتح Terminal واكتب السطر ده، وبعدها إعادة تشغيل.", "Wi-Fi: once Ubuntu runs, open Terminal, type this line, then restart."))
	}
	s.Steps = append(s.Steps, st("عشان تختار النظام: دوس على Option (Alt) وانت بتفتح الجهاز. Macintosh HD هو الماك، و EFI Boot هو لينكس.", "To choose the system, hold Option (Alt) while the Mac starts. Macintosh HD is macOS, EFI Boot is Linux."))
	return s
}

func (m *Mac) unWindows(l *layout) Section {
	s := Section{ID: "unwindows", Title: T{"شيل ويندوز", "Removing Windows"}}
	if m.Kind == "arm" {
		s.Text = T{"ويندوز عندك ملف جوه برنامج، فشيله سهل ومش بيلمس الماك.", "Windows is a file inside a program here, so removing it is easy and does not touch macOS."}
		s.Steps = []Step{
			st("انسخ أي ملفات محتاجها من ويندوز للماك.", "Copy the files you need from Windows to macOS."),
			st("اقفل ويندوز من جوه (Shut down).", "Shut Windows down from inside."),
			st("VMware Fusion: من Window › Virtual Machine Library، كليك يمين على ويندوز ثم Delete ثم Move to Trash.", "VMware Fusion: in Window > Virtual Machine Library, right-click Windows, then Delete, then Move to Trash."),
			st("Parallels: من Control Center، كليك يمين على ويندوز ثم Remove ثم Move to Trash. وUTM: كليك يمين ثم Delete.", "Parallels: in the Control Center, right-click Windows, then Remove, then Move to Trash. UTM: right-click, then Delete."),
			st("فضّي سلة المهملات عشان المساحة ترجع. لو مش محتاج البرنامج نفسه، اسحبه من Applications للسلة.", "Empty the Trash to get the space back. If you do not need the program either, drag it from Applications to the Trash."),
		}
		return s
	}
	s.Link = bootcamp
	s.Text = T{"بيتشال ببرنامج Apple نفسه، والمساحة بترجع للماك. كل اللي على ويندوز بيتمسح.",
		"Apple's own program removes it and gives the space back to macOS. Everything on Windows is erased."}
	if l != nil && l.has("linux") {
		s.Limits = []T{{"فيه لينكس كمان. امسحه الأول، عشان برنامج Apple بيرفض يشتغل وهو موجود.", "Linux is there too. Remove it first, because Apple's program refuses to work while it is there."}}
	}
	if m.Windows != "" {
		s.Steps = append(s.Steps, st("إنت في ويندوز دلوقتي. انسخ ملفاتك المهمة على هارد خارجي، واعمل إعادة تشغيل وانت دايس على Option (Alt)، واختار Macintosh HD.",
			"You are in Windows now. Copy your files to an external disk, restart while holding Option (Alt), and choose Macintosh HD."))
	} else {
		s.Steps = append(s.Steps, st("انسخ أي ملفات محتاجها من ويندوز.", "Copy the files you need from Windows."))
	}
	s.Steps = append(s.Steps,
		sto("bootcamp", "افتح Boot Camp Assistant (في Applications › Utilities).", "Open Boot Camp Assistant (in Applications > Utilities)."),
		st("دوس Continue. لو ظهرت اختيارات، علّم على Remove Windows 10 or later version بس.", "Press Continue. If there are choices, tick only Remove Windows 10 or later version."),
		st("دوس Restore واستنى لحد ما يخلص. ماتقفلش الجهاز.", "Press Restore and wait until it is done. Do not switch the Mac off."),
	)
	s.HardT = T{"لو Boot Camp Assistant رفض", "If Boot Camp Assistant refuses"}
	s.Hard = []Step{
		st("اتأكد إن معاك نسخة احتياطية. Apple بتنصح ببرنامجها بس، فاستخدم الطريقة دي لو رفض.", "Make sure you have a backup. Apple advises its own program only, so use this way when that one refuses."),
		sto("disks", "افتح Disk Utility، واختار هارد الماك من الشمال، ودوس Partition.", "Open Disk Utility, choose the disk of the Mac on the left, and press Partition."),
		st("اختار BOOTCAMP من الدايرة ودوس − ثم Apply. ماتلمسش أي قسم تاني.", "Choose BOOTCAMP in the circle, press −, then Apply. Do not touch any other partition."),
	}
	return s
}

func (m *Mac) unLinux(l *layout) Section {
	s := Section{ID: "unlinux", Title: T{"مسح لينكس", "Removing Linux"},
		Text: T{"HackFix بيمسح أقسام لينكس بس ويرجّع مساحتها للماك. الماك وملفاتك عليه مش بيتلمسوا، وكل اللي على لينكس بيتمسح.",
			"HackFix removes only the Linux partitions and gives their space back to macOS. macOS and your files there are not touched; everything on Linux is erased."}}
	s.Steps = []Step{backup}
	if m.Windows != "" {
		s.Steps = append(s.Steps, st("المسح بيتعمل من الماك: اعمل إعادة تشغيل وانت دايس على Option (Alt)، واختار Macintosh HD، وافتح نسخة الماك من HackFix.",
			"This is done from macOS: restart while holding Option (Alt), choose Macintosh HD, and open the Mac edition of HackFix."))
	}
	if m.Kind == "arm" {
		s.Link = asahiURL
		s.Steps = append(s.Steps, sto("startup", "خلي الماك هو الأساسي: System Settings › General › Startup Disk واختار Macintosh HD.", "Make macOS the default: System Settings > General > Startup Disk, and choose Macintosh HD."))
	}
	s.Steps = append(s.Steps,
		sto("erase", "وصّل الشاحن، وافتح HackFix ودوس «امسح لينكس».", "Plug in the charger, open HackFix and press Remove Linux."),
		st("استنى لحد ما يقولك خلص. ممكن الجهاز يقف شوية وهو بيكبّر الماك، وده طبيعي.", "Wait until it says it is done. The Mac may freeze for a while as macOS grows; that is normal."))
	if m.Kind == "t2" {
		s.Steps = append(s.Steps, st("رجّع الحماية: افتح الجهاز وانت دايس Command-R، ومن Utilities › Startup Security Utility اختار Full Security.", "Turn the protection back on: start while holding Command-R, then Utilities > Startup Security Utility > Full Security."))
	}
	s.HardT = T{"بإيدك من Terminal (للي متعود على الأوامر بس)", "By hand in Terminal (only if you are at home with commands)"}
	s.Hard = []Step{
		stc("diskutil list internal", "اعرف الأقسام. بتاعة لينكس اسمها Linux Filesystem.", "See the partitions. The Linux ones are called Linux Filesystem."),
		stc("diskutil eraseVolume free free diskXsY", "لكل قسم لينكس، حط رقمه مكان diskXsY.", "For each Linux partition, with its number in place of diskXsY."),
	}
	if m.Kind == "arm" {
		s.Hard = append(s.Hard,
			stc("diskutil apfs deleteContainer diskXsY", "قسم Apple_APFS الصغير (حوالي 2.5 جيجا) بتاع لينكس، وبعده قسم EFI اللي بعده على طول بالأمر اللي فوق.", "The small Apple_APFS partition of Linux (about 2.5 GB), then the EFI partition right after it with the command above."),
			st("ماتلمسش أبدًا Apple_APFS_ISC ولا Apple_APFS_Recovery ولا القسم الكبير. مسحهم بيوقف الجهاز.", "Never touch Apple_APFS_ISC, Apple_APFS_Recovery or the big partition. Without them the Mac does not start."))
	} else {
		s.Hard = append(s.Hard, st("ماتلمسش قسم EFI الأول ولا قسم Apple_APFS.", "Do not touch the first EFI partition or the Apple_APFS one."))
	}
	s.Hard = append(s.Hard, stc("diskutil apfs resizeContainer diskXsY 0", "رجّع المساحة، برقم قسم Apple_APFS الكبير.", "Give the space back, with the number of the big Apple_APFS partition."))
	return s
}

func (m *Mac) toMacOS(v Latest) Section {
	n := v.title()
	s := Section{ID: "macos", Title: T{"الرجوع للماك وتثبيت آخر نسخة", "Back to macOS, with the newest version"}, Link: reinstall}
	switch {
	case v.Name == "":
		s.Text = T{"Apple نفسها بتختار النسخة المناسبة لجهازك في الطريقة التانية تحت.", "With the second way below, Apple itself chooses the version that fits this Mac."}
	case m.Kind != "arm" && v.ID != "26":
		s.Text = T{"آخر نسخة Apple نزّلتها لجهازك: " + n.Ar + ". مفيش أحدث منها للموديل ده.", "The last version Apple made for this Mac: " + n.En + ". There is nothing newer for this model."}
	case m.Kind != "arm":
		s.Text = T{"آخر نسخة لأجهزة Intel: " + n.Ar + ". النسخ اللي بعدها لأجهزة M بس.", "The last version for Intel Macs: " + n.En + ". Later ones are for Apple silicon only."}
	default:
		s.Text = T{"آخر نسخة نزلت لجهازك: " + n.Ar + ".", "The newest version for this Mac: " + n.En + "."}
	}
	if m.Other && m.Kind != "arm" {
		s.Text = T{"أجهزة Intel آخر نسخة ليها macOS 26 Tahoe، والأقدم منها آخره نسخة أقدم. الطريقة التانية تحت بتنزّل المناسب لوحدها.",
			"The last version for Intel Macs is macOS 26 Tahoe, and older models end earlier. The second way below picks the right one by itself."}
	}
	s.Steps = []Step{
		backup,
		sto("update", "لو الماك شغال وعايز آخر نسخة بس: System Settings › General › Software Update. ملفاتك وبرامجك بتفضل.", "If macOS runs and you only want the newest version: System Settings > General > Software Update. Your files and apps stay."),
	}
	if v.Version != "" || v.Asking || !m.Real || m.Windows != "" { // Apple has a full installer for this Mac, or may have
		s.Steps = append(s.Steps,
			sto("macos", "عايز ملف التثبيت الكامل: HackFix على الماك بينزّله من Apple على Applications.", "For the full installer: on the Mac, HackFix downloads it from Apple into Applications."),
			sto("installer", "افتحه ودوس Continue. بيتثبت فوق الموجود من غير ما يمسح ملفاتك.", "Open it and press Continue. It installs over what is there without erasing your files."),
			sto("macusb", "أو اعمل فلاشة ماك (32 جيجا) عشان جهاز مش بيفتح أو تثبيت نضيف.", "Or make a macOS drive (32 GB) for a Mac that does not start, or for a clean install."))
	}
	s.HardT = T{"الماك اتمسح خالص أو مش بيفتح؟", "macOS is gone or does not start?"}
	if m.Kind == "arm" {
		s.Hard = []Step{
			st("اقفل الجهاز. فضل دايس على زرار الباور لحد ما تظهر Loading startup options، واختار Options ثم Continue.", "Shut down. Hold the power button until Loading startup options appears, then choose Options and Continue."),
			st("اتصل بالواي فاي، واختار Reinstall macOS وكمّل. ملفاتك بتفضل لو مامسحتش الهارد.", "Connect to Wi-Fi, choose Reinstall macOS and follow the steps. Your files stay unless you erase the disk."),
			stc("https://support.apple.com/108900", "لو الشاشة دي مش بتظهر أصلًا: الجهاز محتاج ماك تاني وسلك USB-C يرجّعه (Revive، ولو مانفعش Restore وده بيمسح كل حاجة).", "If that screen does not appear at all, the Mac needs another Mac and a USB-C cable to bring it back (Revive, or if that fails Restore, which erases everything)."),
		}
	} else {
		s.Hard = []Step{
			st("وصّل الشاحن. افتح الجهاز وانت دايس Option-Command-R مع بعض لحد ما تظهر الكرة الأرضية. من كيبورد ويندوز: Alt-Windows-R.", "Plug in the charger. Start the Mac while holding Option-Command-R until the globe appears. On a Windows keyboard: Alt-Windows-R."),
			st("اختار الواي فاي واكتب الباسورد. Apple هتنزّل آخر نسخة مناسبة لجهازك.", "Choose your Wi-Fi and type its password. Apple downloads the newest version that fits this Mac."),
			st("لو عايز تمسح كل حاجة (ويندوز ولينكس كمان): Disk Utility › View › Show All Devices، اختار أول سطر فوق، ودوس Erase: الاسم Macintosh HD، والنوع APFS، والـ Scheme يبقى GUID Partition Map.", "To erase everything (Windows and Linux too): Disk Utility > View > Show All Devices, choose the topmost line, press Erase: name Macintosh HD, format APFS, scheme GUID Partition Map."),
			st("اقفل Disk Utility واختار Reinstall macOS وكمّل. الجهاز لازم يفضل على النت.", "Close Disk Utility, choose Reinstall macOS and follow the steps. Keep the Mac online."),
			st("لو نزّل نسخة أقدم: بعد ما يفتح، حدّث من Software Update.", "If it installs an older version, update from Software Update once it runs."),
		}
	}
	account := st("قبل ما تمسح الهارد اتأكد إنك فاكر الـ Apple ID والباسورد بتاعه، عشان الجهاز ممكن يطلبهم.", "Before erasing the disk, make sure you know the Apple ID and its password; the Mac may ask for them.")
	s.Hard = append(s.Hard, account)
	if m.Windows != "" && !m.Keeps { // only Windows is left, so there is just one way
		s.Steps = append([]Step{account, st("إنت في ويندوز دلوقتي. انسخ ملفاتك المهمة على هارد خارجي.", "You are in Windows now. Copy your files to an external disk.")}, s.Hard[:len(s.Hard)-1]...)
		s.HardT, s.Hard = T{}, nil
	}
	return s
}
