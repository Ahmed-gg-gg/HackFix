package main

import (
	"encoding/json"
	"slices"
	"strings"
)

// trouble is something the user can see going wrong, in their words. Both
// editions offer all of them; what they can do about it differs.
type trouble struct {
	ID    string
	Boot  bool   // seen while starting or installing, not in a running macOS
	Kind  string // "laptop" or "desktop" when only those have it
	Area  string
	Title T
	First []T // what to check by hand before changing anything
	More  []T // the rest that is known about it
	Links []string
	Find  string // more words to look it up by
	Words []word
	Live  []string // fixes for the running system, tried before the EFI
	List  func(s *Stage, word string) []remedy
	Home  bool // List is for the EFI on the disk, not for a USB drive
	End   T    // said when nothing is left to try
	Guide bool // from data/symptoms.json
}

// lastBoot is what remains when no setting gets the machine to start.
var lastBoot = T{"حدّث الـ BIOS لآخر نسخة، ورجّع إعداداته للافتراضي، وامشي على خطوة الـ BIOS من الأول. لو لسه، ابني الـ EFI لنسخة ماك أقدم من «للمحترفين».",
	"Update the BIOS to its newest version, load its default settings and go through the BIOS step again. If that does not help, build the EFI for an older version of macOS under For experts."}

var soundEnd = T{"اعمل Shut Down، وافصل الشاحن، ودوس على زرار الباور 15 ثانية، وافتح ماك على طول من غير ما تدخل الويندوز. لو لسه، سماعة USB أو بلوتوث بتشتغل على طول من غير تعريف.",
	"Shut down, unplug the charger, hold the power button for 15 seconds, then start macOS directly without going into Windows. If that does not help, USB and Bluetooth audio work at once without a driver."}

var curated = []trouble{
	{ID: "nostart", Boot: true, Area: "Boot", Title: T{"الويندوز بيفتح على طول، أو الجهاز مش شايف الفلاشة", "Windows starts at once, or the machine does not see the drive"},
		First: []T{{"اقفل الجهاز خالص (دوس Shift وانت بتختار Shut down)، وبعدين افتحه وانت بتدوس زرار قايمة الإقلاع كذا مرة ورا بعض.", "Shut down fully (hold Shift while choosing Shut down), then turn the machine on while tapping the boot menu key."},
			{"اختار الفلاشة اللي مكتوب جنبها UEFI.", "Choose the drive marked UEFI."},
			{"مش ظاهرة؟ جرّب مدخل USB تاني في الجهاز نفسه مش في وصلة، واتأكد إن Secure Boot مقفول في الـ BIOS.", "Not listed? Try another USB port on the machine itself, not a hub, and check that Secure Boot is off in the BIOS."}},
		End: T{"المشكلة دي من إعدادات الـ BIOS مش من الـ EFI. ارجع لخطوة الـ BIOS وراجعها سطر سطر.", "This comes from the BIOS settings, not the EFI. Go back to the BIOS step and check it line by line."}},
	{ID: "menu", Boot: true, Area: "Boot", Title: T{"القايمة ظهرت بس مفيهاش ماك أو الهارد", "The menu appears but macOS or the disk is missing"},
		First: []T{{"دوس زرار المسافة وانت في القايمة، لأن فيه اختيارات بتبقى مخفية.", "Press Space in the menu; some entries are hidden."}},
		List: func(s *Stage, _ string) []remedy {
			return []remedy{tryFix("show-disks"), s.flip("q-UEFI-UnblockFsConnect"), s.flip("q-UEFI-ReleaseUsbOwnership"), tryFix("vault"), tryFix("secure-boot-off")}
		}, End: T{"قوم من الفلاشة. لو الماك بيظهر منها ومش بيظهر من غيرها، دوس «انقله للهارد» في نسخة الماك.", "Start from the USB drive. If macOS shows up with it but not without it, press Move it to the disk in the Mac edition."}},
	{ID: "hang", Boot: true, Area: "Boot", Title: T{"وقف عند كلام كتير أو عند التفاحة", "It stops at a lot of text or at the Apple logo"},
		First: []T{{"استنى 10 دقايق الأول. السكوت شوية طبيعي، خصوصًا أول مرة.", "Wait 10 minutes first. Long pauses are normal, above all the first time."}},
		Words: []word{{"exitbs", T{"EXITBS:START", "EXITBS:START"}}, {"pci", T{"PCI configuration begin", "PCI configuration begin"}}, {"root", T{"Waiting for root device", "Waiting for root device"}},
			{"screen", T{"gIOScreenLockState", "gIOScreenLockState"}}, {"", T{"مفيش حاجة من دول", "None of these"}}},
		List: hangs, End: lastBoot},
	{ID: "black", Boot: true, Area: "Boot", Title: T{"الشاشة بتسود وماترجعش", "The screen goes black and stays black"},
		First: []T{{"لو الشاشة خارجية، جرّب كابل أو مخرج تاني (DisplayPort أحسن من HDMI).", "With an external monitor, try another cable or port (DisplayPort rather than HDMI)."},
			{"لو لابتوب، ارفع الإضاءة، وبص كويس: ممكن الصورة موجودة بس ضلمة جدًا.", "On a laptop, turn the brightness up and look closely: the picture may be there but very dark."}},
		List: func(s *Stage, _ string) []remedy { return s.dark() }, End: lastBoot},
	{ID: "unsup", Boot: true, Area: "Boot", Title: T{"مكتوب إن الماك ده مش مدعوم", "It says this Mac is not supported"}, List: models,
		End: T{"ابني EFI جديد من نسخة الويندوز: بتختار موديل ماك مدعوم في النسخة اللي هتسطّبها.", "Build a new EFI in the Windows edition: it picks a Mac model that your version of macOS supports."}},
	{ID: "forbid", Boot: true, Area: "Boot", Title: T{"علامة ممنوع 🚫", "A prohibited sign 🚫"},
		First: []T{{"انقل الفلاشة لمدخل USB تاني. مداخل USB 2.0 (اللي لونها أسود) أحسن.", "Move the drive to another USB port. USB 2.0 ports (the black ones) work best."}},
		List:  func(s *Stage, _ string) []remedy { return s.roots() }, End: lastBoot},
	{ID: "reboot", Area: "Boot", Boot: true, Title: T{"بيعمل إعادة تشغيل لوحده", "It keeps restarting by itself"},
		First: []T{{"وقت التسطيب الجهاز بيعمل إعادة تشغيل 3 أو 4 مرات، وده طبيعي. كل مرة ادخل من الفلاشة واختار macOS Installer.", "While installing, the machine restarts 3 or 4 times, which is normal. Each time start from the drive and choose macOS Installer."}},
		List:  restarts, End: lastBoot},
	{ID: "winfirst", Boot: true, Area: "Windows", Title: T{"الويندوز بقى يفتح على طول والماك اختفى", "Windows starts at once and macOS is gone"},
		First: []T{{"ده بيحصل بعد تحديثات الويندوز، والماك نفسه لسه موجود. HackFix بيرجّع OpenCore أول واحد في قايمة الـ BIOS.", "This happens after Windows updates; macOS itself is still there. HackFix puts OpenCore back on top of the BIOS boot list."},
			{"لو BitLocker مفتوح، احفظ مفتاح الاسترجاع بتاعه الأول.", "If BitLocker is on, save its recovery key first."}},
		Live: []string{"oc-first"}, List: only("boot-entry"), Home: true,
		End: T{"ادخل الـ BIOS وحط OpenCore فوق Windows Boot Manager. لو OpenCore مش في القايمة، قوم من الفلاشة ودوس «انقله للهارد» في نسخة الماك.", "Enter the BIOS and move OpenCore above Windows Boot Manager. If OpenCore is not listed, start from the USB drive and press Move it to the disk in the Mac edition."}},
	{ID: "disk", Boot: true, Area: "Boot", Title: T{"برنامج التسطيب مش شايف الهارد", "The installer does not see the disk"},
		First: []T{{"في Disk Utility اختار View ثم Show All Devices.", "In Disk Utility choose View > Show All Devices."},
			{"في الـ BIOS لازم وضع الهارد يبقى AHCI، مش RAID ولا VMD ولا Optane.", "In the BIOS the disk mode must be AHCI, not RAID, VMD or Optane."}},
		List: only("sata", "nvme"), End: T{"هاردات Samsung PM981 و PM991 و Micron 2200S مش بتشتغل مع ماك. أي هارد SSD تاني، SATA أو NVMe، بيحل الموضوع.", "The Samsung PM981 and PM991 and the Micron 2200S do not work with macOS. Any other SSD, SATA or NVMe, solves it."}},
	{ID: "net", Boot: true, Area: "Boot", Title: T{"التسطيب بيقول مفيش نت", "The installer says there is no connection"},
		First: []T{{"الواي فاي مش بيشتغل وقت التسطيب. استخدم كابل نت، أو آيفون موصّل بكابل USB ومفتوح فيه Personal Hotspot.", "Wi-Fi does not work while installing. Use a network cable, or an iPhone on a USB cable with Personal Hotspot on."},
			{"لو النت موصّل ولسه الرسالة بتظهر، يبقى الساعة غلط. افتح Terminal من قايمة Utilities واكتب: sntp -sS time.apple.com", "If you are connected and still see it, the clock is wrong. Open Terminal from the Utilities menu and type: sntp -sS time.apple.com"}},
		End: T{"لو كارت النت نفسه مش شغال، محوّل USB لنت الكابل (نوعه AX88179 أو RTL8153) بيشتغل من غير تعريف.", "If the network card itself does not work, a USB Ethernet adapter (AX88179 or RTL8153) needs no driver."}},

	{ID: "soundlost", Area: "Audio", Title: T{"الصوت كان شغال وفصل", "The sound worked, then stopped"},
		First: []T{{"اتأكد إن الصوت مش مكتوم، وافصل أي سماعة أو شاشة موصّلة.", "Check that the sound is not muted, and unplug headphones and external monitors."}},
		Live:  []string{"sound-on", "sound-nap", "sound-amp"}, List: amps, End: soundEnd},
	{ID: "sound", Area: "Audio", Title: T{"مفيش صوت", "No sound"},
		First: []T{{"افتح System Settings ثم Sound، واتأكد إن السماعات مختارة والصوت مش مكتوم.", "Open System Settings > Sound and check that the speakers are chosen and not muted."}},
		Live:  []string{"sound-on"}, List: sounds, End: soundEnd},
	{ID: "mic", Area: "Audio", Title: T{"المايك أو السماعة السلك مش شغالين", "The microphone or the headphone jack does not work"}, List: sounds,
		End: T{"مايك اللابتوبات الحديثة غالبًا نوعه مالوش تعريف لماك. مايك USB أو سماعة بلوتوث بيحلوا الموضوع.", "The microphones of recent laptops usually have no macOS driver. A USB microphone or a Bluetooth headset solves it."}},
	{ID: "bright", Area: "Display", Kind: "laptop", Title: T{"الإضاءة مش بتتغيّر", "The brightness does not change"}, List: only("backlight", "brightness-keys", "igfx-blr"),
		End: T{"برنامج BetterDisplay المجاني بيقلل إضاءة الشاشة من غير تعريف: github.com/waydabber/BetterDisplay", "The free app BetterDisplay dims the screen without a driver: github.com/waydabber/BetterDisplay"}},
	{ID: "screen2", Area: "Display", Title: T{"الشاشة الخارجية مش شغالة، أو من غير صوت", "An external monitor stays black or has no sound"},
		First: []T{{"وصّل الشاشة والجهاز شغال، وجرّب كل مخرج في الجهاز، وكابل تاني.", "Connect the monitor while the machine is running, and try every output and another cable."}},
		List:  outputs,
		End:   T{"المخرج ده غالبًا موصّل بكارت مالوش تعريف. محوّل USB من نوع DisplayLink بيشغّل شاشة خارجية من غير كارت الشاشة، مع برنامج DisplayLink Manager المجاني.", "This output is most likely wired to a card without a driver. A USB adapter of the DisplayLink kind runs a monitor without the graphics card, together with the free DisplayLink Manager app."}},
	{ID: "input", Area: "Input", Kind: "laptop", Title: T{"الكيبورد أو التاتش باد مش شغالين", "The keyboard or touchpad does not work"},
		First: []T{{"وصّل كيبورد وماوس USB عشان تكمّل لحد ما المشكلة تتحل.", "Plug in a USB keyboard and mouse to carry on until this is solved."}}, List: inputs,
		End: T{"كيبورد وماوس USB أو بلوتوث بيشتغلوا على طول من غير تعريف.", "A USB or Bluetooth keyboard and mouse always work without a driver."}},
	{ID: "wake", Area: "Sleep", Title: T{"بيصحى لوحده بعد ما ينام", "It wakes up right after going to sleep"}, Live: []string{"sleep"}, List: asleep("instant-wake", "usbx", "power-panic"), End: noSleep},
	{ID: "nosleep", Area: "Sleep", Title: T{"مش بينام خالص، أو بيفضل سخن وهو نايم", "It never goes to sleep, or stays hot while asleep"},
		First: []T{{"اقفل البرامج المفتوحة، وافصل أي حاجة في الـ USB، ومن قايمة التفاحة دوس Sleep. لو نام كده، يبقى برنامج أو جهاز USB هو السبب.", "Close your apps, unplug everything from USB and choose Sleep from the Apple menu. If it sleeps now, an app or a USB device is the cause."}},
		Live:  []string{"sleep"}, List: asleep("usb-ports", "usbx", "power-panic"), End: noSleep},
	{ID: "crash", Area: "Sleep", Title: T{"بيعمل إعادة تشغيل أو بيقفل وهو نايم", "It restarts or shuts down while asleep"}, Live: []string{"sleep"}, List: asleep("power-panic", "nvme", "usb-ports", "igfx-wake"), End: noSleep},
	{ID: "dark", Area: "Display", Title: T{"الشاشة بتفضل سودا بعد النوم", "The screen stays black after sleep"}, List: asleep("igfx-wake", "instant-wake", "power-panic"), End: noSleep},
	{ID: "slow", Area: "Display", Title: T{"كل حاجة بطيئة ومفيش شفافية", "Everything is slow and nothing is transparent"},
		First: []T{{"ده معناه إن تعريف كارت الشاشة مش شغال. خلي فلاشة الإقلاع جنبك: لو الشاشة سودت بعد الحل، قوم من الفلاشة وادوس «رجّع آخر تعديل».", "This means the graphics driver is not running. Keep the boot drive at hand: if the screen goes black after a try, start from the drive and press Undo the last change."}},
		List: func(s *Stage, _ string) []remedy {
			if _, tr := s.F.trial(); tr == routes["xe"] {
				return tryFixes("xe")
			} else if tr != nil {
				return nil
			}
			return append(tryFixes("igpu", "gpu-spoof"), s.dark()...)
		}, End: T{"كارت الشاشة مالوش تعريف في نسخة الماك دي. افتح نسخة الويندوز: بتقولك أنهي نسخة ماك فيها تعريف لكارتك، وبتجهّزها.", "The graphics card has no driver in this version of macOS. Open the Windows edition: it tells which version has one for your card, and prepares it."}},
	{ID: "eth", Area: "Network", Title: T{"نت الكابل مش شغال", "The network cable does not work"}, List: cables,
		End: T{"لو كارت النت نفسه مش شغال، محوّل USB لنت الكابل (نوعه AX88179 أو RTL8153) بيشتغل من غير تعريف.", "If the network card itself does not work, a USB Ethernet adapter (AX88179 or RTL8153) needs no driver."}},
	{ID: "wifi", Area: "Network", Title: T{"الواي فاي مش شغال", "Wi-Fi does not work"},
		First: []T{{"مع كروت Intel لازم تفتح برنامج HeliPort، وهو اللي بيوريك الشبكات.", "With Intel cards, open the HeliPort app; it shows the networks."}},
		List: func(s *Stage, _ string) []remedy {
			l := tryFixes("conflicts")
			for _, w := range s.F.pci(0x0280) {
				l = append(l, tryFix(map[bool]string{true: "wifi-intel", false: "wifi-broadcom"}[w.Vendor == 0x8086]))
			}
			return l
		}, End: T{"لو كارتك مش Intel ولا Broadcom فمالوش تعريف. الحل كارت Intel، أو كابل، أو نت الموبايل بكابل USB.", "A card that is neither Intel nor Broadcom has no driver. Use an Intel card, a cable, or a phone's connection over USB."}},
	{ID: "bt", Area: "Network", Title: T{"البلوتوث مش شغال", "Bluetooth does not work"}, Live: []string{"restart-bluetooth"},
		List: func(s *Stage, _ string) []remedy {
			if f := btFix(s.F); f != "" {
				return tryFixes(f, "usb-ports")
			}
			return nil
		}, End: T{"اقفل الجهاز خالص وافصل الكهربا دقيقة وافتحه. لو لسه، الكارت غالبًا مالوش تعريف، ومحوّل بلوتوث USB رخيص بيحلها.", "Shut down, unplug the power for a minute and start again. If it still fails, the card probably has no driver, and a cheap USB Bluetooth adapter solves it."}},
	{ID: "usb", Area: "USB & storage", Title: T{"مدخل USB مش شغال", "A USB port does not work"}, List: only("usb-ports", "xhci-limit", "usbx"),
		End: T{"وصّل USB hub ليه شاحن في مدخل شغال، وهيديك كل المداخل اللي محتاجها.", "Plug a USB hub with its own power supply into a port that works; it gives you as many ports as you need."}},
	{ID: "store", Area: "Network", Title: T{"App Store أو iMessage مش بيسجّلوا دخول", "The App Store or iMessage refuses to sign in"}, Live: []string{"net-reset"}, List: only("en0"),
		End: T{"ادخل على account.apple.com من المتصفح وسجّل دخولك هناك الأول، وبعدها جرّب من System Settings. لو لسه، السبب غالبًا رقم السيريال اللي في الـ EFI.", "Sign in at account.apple.com in a browser first, then try again in System Settings. If it still refuses, the serial number in the EFI is the usual cause."}},
}

// troubles is everything the app can be asked about: the ones above, then
// the rest of the list in data/symptoms.json.
var troubles []trouble

// symptom is an entry of that list.
type symptom struct {
	ID, As, Area, On, Link, Find string
	T                            T
	S                            []T
	Fix                          []string
}

// gather joins the two lists. An entry that names one of the troubles above
// only adds what it knows to it.
func gather(raw []json.RawMessage) []trouble {
	out := slices.Clone(curated)
	for _, r := range raw {
		var x symptom
		if json.Unmarshal(r, &x) != nil {
			continue
		}
		if i := slices.IndexFunc(out, func(t trouble) bool { return x.As != "" && t.ID == x.As }); i >= 0 {
			t := &out[i]
			t.More = append(slices.Clip(t.More), x.S...)
			t.Find += " " + x.T.Ar + " " + x.T.En + " " + x.Find
			if x.Link != "" && !slices.Contains(t.Links, x.Link) {
				t.Links = append(slices.Clip(t.Links), x.Link)
			}
			continue
		}
		t := trouble{ID: "s-" + x.ID, Boot: x.Area == "Boot", Area: x.Area, Title: x.T, First: x.S, Find: x.Find, Guide: true}
		if x.On != "all" {
			t.Kind = x.On
		}
		if x.Link != "" {
			t.Links = []string{x.Link}
		}
		var efi []string
		for _, f := range x.Fix {
			if fixes[f].Live != nil {
				t.Live = append(t.Live, f)
			} else if fixes[f].EFI != nil {
				efi = append(efi, f)
			}
		}
		if len(efi) > 0 {
			t.List = only(efi...)
		}
		out = append(out, t)
	}
	return out
}

func troubleOf(id string) (trouble, bool) {
	i := slices.IndexFunc(troubles, func(t trouble) bool { return t.ID == id })
	if i < 0 {
		return trouble{}, false
	}
	return troubles[i], true
}

// TroubleView is what the page needs to offer a trouble.
type TroubleView struct {
	ID    string   `json:"id"`
	Boot  bool     `json:"boot,omitempty"`
	Guide bool     `json:"guide,omitempty"`
	Area  string   `json:"area"`
	Title T        `json:"title"`
	First []T      `json:"first,omitempty"`
	More  []T      `json:"more,omitempty"`
	Links []string `json:"links,omitempty"`
	Find  string   `json:"find,omitempty"`
	Words []word   `json:"words,omitempty"`
	Can   bool     `json:"can"` // this edition has something to try
	End   *T       `json:"end,omitempty"`
	Mac   bool     `json:"mac,omitempty"` // the Mac edition can do more about it
}

// troublesFor lists what to offer; busy names the apps that keep the machine
// from sleeping right now, and out where the sound goes if not to the speakers.
func troublesFor(win, laptop bool, busy []string, out string) (l []TroubleView) {
	for _, t := range troubles {
		if t.Kind == "laptop" && !laptop || t.Kind == "desktop" && laptop {
			continue
		}
		if t.ID == "nosleep" && len(busy) > 0 {
			x := "\u2066" + strings.Join(busy, ", ") + "\u2069"
			t.First = append([]T{{"دول مانعين النوم دلوقتي، اقفلهم: " + x, "These keep the machine awake right now, so close them: " + x}}, t.First...)
		}
		if (t.ID == "sound" || t.ID == "soundlost") && out != "" {
			x := "\u2068" + out + "\u2069"
			t.First = append([]T{{"الصوت خارج دلوقتي من " + x + " مش من السماعات. HackFix هيرجّعه.", "The sound goes to " + x + " right now, not to the speakers. HackFix brings it back."}}, t.First...)
		}
		v := TroubleView{ID: t.ID, Boot: t.Boot, Guide: t.Guide, Area: t.Area, Title: t.Title, First: t.First, More: t.More, Links: t.Links, Find: strings.TrimSpace(t.Find), Words: t.Words, Can: t.List != nil && !(t.Home && win)}
		for _, x := range t.Live {
			_, w := winFixes[x]
			v.Can, v.Mac = v.Can || w == win, v.Mac || win && !w
		}
		if !v.Can && t.End.En != "" {
			v.End = &t.End
		}
		l = append(l, v)
	}
	return
}
