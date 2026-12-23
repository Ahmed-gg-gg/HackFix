package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"howett.net/plist"
)

// People who use this app should not have to know what an audio layout or a
// framebuffer is. The code here makes those choices, and when one turns out
// wrong the user only says what they see: the app takes that try back and
// moves on to the next one.

// families maps a model family to its maker, and marks the ones only
// laptops use.
var families = map[string]string{
	"lenovo": "lenovo", "thinkpad": "lenovo*", "ideapad": "lenovo*", "thinkbook": "lenovo*", "yoga": "lenovo*", "legion": "lenovo*", "xiaoxin": "lenovo*", "thinkcentre": "lenovo",
	"dell": "dell", "latitude": "dell*", "inspiron": "dell*", "xps": "dell*", "vostro": "dell*", "precision": "dell", "optiplex": "dell", "alienware": "dell",
	"hp": "hp", "hewlett": "hp", "elitebook": "hp*", "probook": "hp*", "zbook": "hp*", "pavilion": "hp", "envy": "hp", "spectre": "hp*", "omen": "hp", "elitedesk": "hp", "prodesk": "hp",
	"asus": "asus", "asustek": "asus", "vivobook": "asus*", "zenbook": "asus*", "rog": "asus", "tuf": "asus", "strix": "asus", "prime": "asus",
	"acer": "acer", "aspire": "acer*", "swift": "acer*", "nitro": "acer*", "predator": "acer", "travelmate": "acer*",
	"msi": "msi", "gigabyte": "gigabyte", "aorus": "gigabyte", "aero": "gigabyte*", "asrock": "asrock",
	"huawei": "huawei*", "matebook": "huawei*", "honor": "huawei*", "magicbook": "huawei*", "xiaomi": "xiaomi*", "redmi": "xiaomi*", "redmibook": "xiaomi*",
	"razer": "razer*", "samsung": "samsung", "toshiba": "toshiba*", "sony": "sony*", "fujitsu": "fujitsu", "lg": "lg", "chuwi": "chuwi*", "hasee": "hasee*", "clevo": "clevo*",
	"notebook": "*", "laptop": "*",
}

var boardRe = regexp.MustCompile(`^(z|b|h|x|w|q)\d{2,3}m?$`)

// plainWords never tell two machines apart.
var plainWords = []string{"inc", "pc", "the", "co", "ltd", "system", "product", "name", "all", "series", "gen", "for", "by", "and", "with", "custom", "realtek", "conexant", "generation", "computer", "desktop",
	"pro", "plus", "air", "max", "mini", "ultra", "gaming", "wifi", "edition", "advanced", "slim", "lite", "touch", "elite", "convertible"}

func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
}

// rankLayouts orders a codec's audio layouts by how likely each is to suit
// this machine: made for this very model, then for the same maker, then for
// nobody in particular, then for the same kind of computer.
func rankLayouts(c *Codec, machine string, laptop bool) []int {
	mine, makers := map[string]bool{}, map[string]bool{}
	for _, w := range nameWords(machine) {
		if m, ok := families[w]; ok {
			makers[strings.TrimSuffix(m, "*")] = true
		}
		short := len(w) < 4 && strings.Trim(w, "0123456789") == "" // screen sizes and the like
		if len(w) > 1 && !short && !slices.Contains(plainWords, w) {
			mine[w] = true
		}
	}
	type entry struct{ id, score int }
	var l []entry
	for _, x := range c.Layouts {
		n, book, board, same, other := 0, false, false, false, false
		seen := map[string]bool{}
		for _, w := range nameWords(x.C) {
			if seen[w] {
				continue
			}
			seen[w] = true
			m, family := families[w]
			book = book || strings.HasSuffix(m, "*")
			board = board || boardRe.MatchString(w)
			if m = strings.TrimSuffix(m, "*"); m != "" {
				same, other = same || makers[m], other || !makers[m]
			}
			switch {
			case !mine[w]:
			case !family:
				n += 20 // the model itself
			case families[w] != w:
				n += 6 // its family, such as ThinkPad
			}
		}
		if same {
			n += 5
		} else if other {
			n -= 5
		}
		if laptop && board || !laptop && book {
			n -= 8
		}
		l = append(l, entry{x.ID, n})
	}
	slices.SortStableFunc(l, func(a, b entry) int { return b.score - a.score })
	var out []int
	for _, e := range l {
		if !slices.Contains(out, e.id) {
			out = append(out, e.id)
		}
	}
	return out
}

// sound returns the layouts for this machine's codec, best first.
func (f *Facts) sound(board string) (*Codec, []int) {
	c := f.codec()
	if c == nil {
		return nil, nil
	}
	return c, rankLayouts(c, f.Machine+" "+board, f.Laptop)
}

// installerLang matches the language Windows runs in to one the installer
// offers.
func installerLang(windows string) string {
	if l := matchLang([]string{windows}); l.Mac != "" {
		return l.Mac
	}
	return languages[0].Mac
}

// remedy is one thing to try for a trouble.
type remedy struct {
	ID string
	Do func(*Stage) error
}

func tryFix(id string) remedy {
	return remedy{id, func(s *Stage) error { return fixes[id].EFI(s, Params{}) }}
}

func tryOpts(id string, opts map[string]string) remedy {
	return remedy{id, func(s *Stage) error { return s.setOptions(opts) }}
}

// flip turns the named switches the other way round, where they apply.
func (s *Stage) flip(ids ...string) remedy {
	m := map[string]string{}
	for _, id := range ids {
		if v := s.option(id); v != "" {
			m[id] = onOff(v != "on")
		}
	}
	return tryOpts("flip "+strings.Join(ids, " "), m)
}

// tryArg adds a boot argument, replacing one of the same name.
func tryArg(arg string) remedy {
	name, _, _ := strings.Cut(arg, "=")
	return remedy{arg, func(s *Stage) error { s.setBootArgs(isArg(name), arg); return nil }}
}

func tryFixes(ids ...string) (out []remedy) {
	for _, id := range ids {
		out = append(out, tryFix(id))
	}
	return
}

// trouble is something the user can see going wrong, in their words.
type trouble struct {
	ID    string
	Where string // "win", "mac", or "" for both editions
	Kind  string // "laptop" when only laptops have it
	Title T
	First []T // what to check by hand before changing anything
	Words []word
	Live  []string // fixes for the running system, tried before the EFI
	List  func(s *Stage, word string) []remedy
	End   T // said when nothing is left to try
}

// word is something the user may recognise on the screen.
type word struct {
	ID string `json:"id"`
	T  T      `json:"t"`
}

func hangs(s *Stage, w string) (l []remedy) {
	const svm, dev, prot = "q-Booter-SetupVirtualMap", "q-Booter-DevirtualiseMmio", "q-Booter-ProtectUefiServices"
	early := []remedy{s.flip(svm), s.flip(dev), s.flip(svm, dev), s.flip(prot), s.flip(svm, prot),
		s.flip("q-Booter-EnableWriteUnprotector", "q-Booter-RebuildAppleMemoryMap", "q-Booter-SyncRuntimePermissions")}
	if s.F.AMD {
		early = append([]remedy{tryFix("amd-patches")}, early...)
	}
	pci := []remedy{tryArg("npci=0x3000"), tryArg("npci=0x2000"), s.flip("q-Kernel-DisableIoMapper")}
	switch w {
	case "exitbs":
		return early
	case "pci":
		return append(pci, early...)
	case "root":
		return s.roots()
	case "screen":
		return s.dark()
	}
	l = append(l, pci[0])
	l = append(l, early...)
	return append(l, tryFix("tsc-sync"), pci[1], pci[2])
}

// roots helps an installer that lost the USB drive it runs from.
func (s *Stage) roots() []remedy {
	l := []remedy{s.flip("q-UEFI-ReleaseUsbOwnership")}
	if s.Darwin >= 20 {
		l = append(l, tryFix("xhci-limit"))
	}
	return append(l, tryFixes("usb-ports", "sata")...)
}

// dark lists what brings back a picture, most likely first.
func (s *Stage) dark() (l []remedy) {
	if s.ownGraphics() == "WhateverXe.kext" {
		return []remedy{s.flip("xe-edp"), s.flip("xe-dvmt"), s.flip("xe-edp", "xe-dvmt")}
	}
	if s.ownGraphics() != "" {
		return nil
	}
	work, _ := s.F.screens()
	for _, g := range work {
		if navi(g) {
			l = append(l, tryFix("navi"))
		}
	}
	if o := option("igpu"); o.show(s) {
		if s.F.Laptop {
			l = append(l, tryFix("igfx-blr"), tryFix("igfx-mlr"))
		}
		now := o.get(s)
		for _, c := range o.list(s) {
			if c.V != now {
				l = append(l, tryOpts("igpu "+c.V, map[string]string{"igpu": c.V}))
			}
		}
		l = append(l, tryFix("dvmt"))
	}
	// Without acceleration the picture is slow but there, which is enough to
	// finish the installation and look further.
	if s.F.intelGPU() != nil {
		l = append(l, tryArg("-igfxvesa"))
	}
	if slices.ContainsFunc(work, func(g PCI) bool { return g.Vendor == 0x1002 }) {
		l = append(l, tryArg("-radvesa"))
	}
	return l
}

func restarts(s *Stage, _ string) (l []remedy) {
	if s.F.AMD {
		l = append(l, tryFix("amd-patches"), tryFix("mce"))
	}
	if !s.F.AVX2 && s.Darwin >= 22 {
		l = append(l, tryFix("cryptex"))
	}
	if s.Darwin >= 20 {
		l = append(l, tryFix("xhci-limit"))
	}
	if !s.F.AMD {
		l = append(l, tryOpts("cfg-lock", map[string]string{"q-Kernel-AppleXcpmCfgLock": "on"}))
	}
	l = append(l, tryFixes("tsc-sync", "power-panic", "nvme")...)
	if o := option("smbios"); o.show == nil || o.show(s) {
		now, n := o.get(s), 0
		for _, c := range slices.Backward(o.list(s)) { // newest first
			if c.V != now && n < 2 {
				l = append(l, tryOpts("smbios "+c.V, map[string]string{"smbios": c.V}))
				n++
			}
		}
	}
	return append(l, s.flip("q-Booter-SetupVirtualMap"))
}

func inputs(s *Stage, _ string) []remedy {
	var l []remedy
	if s.F.Laptop {
		l = append(l, tryFix("keyboard"))
		if fix, _ := padFix(s.F); fix != "" {
			l = append(l, tryFix(fix))
			for _, x := range []string{"touchpad-i2c", "touchpad-elan", "touchpad-synaptics"} {
				if x != fix {
					l = append(l, tryFix(x))
				}
			}
		}
		l = append(l, tryFix("touchpad-smbus"))
	}
	return append(l, s.flip("q-UEFI-ReleaseUsbOwnership"))
}

func sounds(s *Stage, _ string) (l []remedy) {
	c, ids := s.F.sound("")
	if c == nil {
		return nil
	}
	fix := "audio"
	if s.Darwin >= 25 {
		fix = "audio-26"
	}
	if s.hasLayout() { // the driver may simply be missing
		if n := argValue(s, "alcid"); n != "" {
			for i, id := range ids {
				if n == strconv.Itoa(id) {
					ids = slices.Insert(slices.Delete(slices.Clone(ids), i, i+1), 0, id)
					break
				}
			}
		}
	}
	for _, id := range ids {
		l = append(l, remedy{"layout " + strconv.Itoa(id), func(s *Stage) error { return fixes[fix].EFI(s, Params{Codec: c.ID, Layout: id}) }})
	}
	if s.Darwin >= 25 {
		l = append(l, remedy{"generic", func(s *Stage) error {
			s.setBootArgs(isArg("alcid"))
			return fixes[fix].EFI(s, Params{})
		}})
	}
	return
}

func only(ids ...string) func(*Stage, string) []remedy {
	return func(*Stage, string) []remedy { return tryFixes(ids...) }
}

// noSleep is what remains when the EFI already holds every fix for sleep.
var noSleep = T{"كل الحلول الجاهزة للنوم متركّبة عندك. السبب الباقي غالبًا إن منافذ USB محتاجة خريطة، ودي لازم تتعمل بإيدك مرة واحدة: افتح أداة USBToolBox من الويندوز، ووصّل فلاشة في كل مدخل واحد ورا التاني، وهتطلّعلك ملف UTBMap.kext. حطه في EFI/OC/Kexts، وافتح HackFix، ومن «للمحترفين» اختار «تسجيل الكيكستات اللي ضفتها بنفسك». الأداة: github.com/USBToolBox/tool",
	"Every ready fix for sleep is in place. What is left is most often the USB ports, which need a map that only you can make, once: open the USBToolBox tool in Windows, plug a drive into each port in turn, and it gives you UTBMap.kext. Put that in EFI/OC/Kexts, open HackFix and, under For experts, choose Register kexts you added yourself. The tool: github.com/USBToolBox/tool"}

// asleep is only, plus hiding a graphics card that macOS cannot drive: such a
// card often gets in the way of sleep. Never the one that shows the picture.
func asleep(ids ...string) func(*Stage, string) []remedy {
	return func(s *Stage, _ string) []remedy {
		if work, _ := s.F.screens(); len(work) > 0 && slices.ContainsFunc(s.F.external(), func(g PCI) bool { return !usable(g, s.F.Darwin) }) {
			return tryFixes(slices.Insert(slices.Clone(ids), 1, "disable-dgpu")...)
		}
		return tryFixes(ids...)
	}
}

var troubles = []trouble{
	{ID: "nostart", Where: "win", Title: T{"الويندوز بيفتح على طول، أو الجهاز مش شايف الفلاشة", "Windows starts at once, or the machine does not see the drive"},
		First: []T{{"اقفل الجهاز خالص (دوس Shift وانت بتختار Shut down)، وبعدين افتحه وانت بتدوس زرار قايمة الإقلاع كذا مرة ورا بعض.", "Shut down fully (hold Shift while choosing Shut down), then turn the machine on while tapping the boot menu key."},
			{"اختار الفلاشة اللي مكتوب جنبها UEFI.", "Choose the drive marked UEFI."},
			{"مش ظاهرة؟ جرّب مدخل USB تاني في الجهاز نفسه مش في وصلة، واتأكد إن Secure Boot مقفول في الـ BIOS.", "Not listed? Try another USB port on the machine itself, not a hub, and check that Secure Boot is off in the BIOS."}},
		End: T{"المشكلة دي من إعدادات الـ BIOS مش من الـ EFI. ارجع لخطوة الـ BIOS وراجعها سطر سطر.", "This comes from the BIOS settings, not the EFI. Go back to the BIOS step and check it line by line."}},
	{ID: "menu", Where: "win", Title: T{"القايمة ظهرت بس مفيهاش ماك أو الهارد", "The menu appears but macOS or the disk is missing"},
		First: []T{{"دوس زرار المسافة وانت في القايمة، لأن فيه اختيارات بتبقى مخفية.", "Press Space in the menu; some entries are hidden."}},
		List: func(s *Stage, _ string) []remedy {
			return []remedy{tryFix("show-disks"), s.flip("q-UEFI-UnblockFsConnect"), s.flip("q-UEFI-ReleaseUsbOwnership"), tryFix("vault"), tryFix("secure-boot-off")}
		}},
	{ID: "hang", Where: "win", Title: T{"وقف عند كلام كتير أو عند التفاحة", "It stops at a lot of text or at the Apple logo"},
		First: []T{{"استنى 10 دقايق الأول. السكوت شوية طبيعي، خصوصًا أول مرة.", "Wait 10 minutes first. Long pauses are normal, above all the first time."}},
		Words: []word{{"exitbs", T{"EXITBS:START", "EXITBS:START"}}, {"pci", T{"PCI configuration begin", "PCI configuration begin"}}, {"root", T{"Waiting for root device", "Waiting for root device"}},
			{"screen", T{"gIOScreenLockState", "gIOScreenLockState"}}, {"", T{"مفيش حاجة من دول", "None of these"}}},
		List: hangs},
	{ID: "black", Where: "win", Title: T{"الشاشة بتسود وماترجعش", "The screen goes black and stays black"},
		First: []T{{"لو الشاشة خارجية، جرّب كابل أو مخرج تاني (DisplayPort أحسن من HDMI).", "With an external monitor, try another cable or port (DisplayPort rather than HDMI)."},
			{"لو لابتوب، ارفع الإضاءة، وبص كويس: ممكن الصورة موجودة بس ضلمة جدًا.", "On a laptop, turn the brightness up and look closely: the picture may be there but very dark."}},
		List: func(s *Stage, _ string) []remedy { return s.dark() }},
	{ID: "forbid", Where: "win", Title: T{"علامة ممنوع 🚫", "A prohibited sign 🚫"},
		First: []T{{"انقل الفلاشة لمدخل USB تاني. مداخل USB 2.0 (اللي لونها أسود) أحسن.", "Move the drive to another USB port. USB 2.0 ports (the black ones) work best."}},
		List:  func(s *Stage, _ string) []remedy { return s.roots() }},
	{ID: "reboot", Title: T{"بيعمل إعادة تشغيل لوحده", "It keeps restarting by itself"},
		First: []T{{"وقت التسطيب الجهاز بيعمل إعادة تشغيل 3 أو 4 مرات، وده طبيعي. كل مرة ادخل من الفلاشة واختار macOS Installer.", "While installing, the machine restarts 3 or 4 times, which is normal. Each time start from the drive and choose macOS Installer."}},
		List:  restarts},
	{ID: "disk", Where: "win", Title: T{"برنامج التسطيب مش شايف الهارد", "The installer does not see the disk"},
		First: []T{{"في Disk Utility اختار View ثم Show All Devices.", "In Disk Utility choose View > Show All Devices."},
			{"في الـ BIOS لازم وضع الهارد يبقى AHCI، مش RAID ولا VMD ولا Optane.", "In the BIOS the disk mode must be AHCI, not RAID, VMD or Optane."}},
		List: only("sata", "nvme")},
	{ID: "net", Where: "win", Title: T{"التسطيب بيقول مفيش نت", "The installer says there is no connection"},
		First: []T{{"الواي فاي مش بيشتغل وقت التسطيب. استخدم كابل نت، أو آيفون موصّل بكابل USB ومفتوح فيه Personal Hotspot.", "Wi-Fi does not work while installing. Use a network cable, or an iPhone on a USB cable with Personal Hotspot on."},
			{"لو النت موصّل ولسه الرسالة بتظهر، يبقى الساعة غلط. افتح Terminal من قايمة Utilities واكتب: sntp -sS time.apple.com", "If you are connected and still see it, the clock is wrong. Open Terminal from the Utilities menu and type: sntp -sS time.apple.com"}},
		End: T{"لو كارت النت نفسه مش شغال، محوّل USB لنت الكابل (نوعه AX88179 أو RTL8153) بيشتغل من غير تعريف.", "If the network card itself does not work, a USB Ethernet adapter (AX88179 or RTL8153) needs no driver."}},

	{ID: "sound", Where: "mac", Title: T{"مفيش صوت", "No sound"},
		First: []T{{"افتح System Settings ثم Sound، واتأكد إن السماعات مختارة والصوت مش مكتوم.", "Open System Settings > Sound and check that the speakers are chosen and not muted."}},
		List:  sounds,
		End:   T{"كارت الصوت بتاعك مالوش تعريف شغال دلوقتي. سماعة USB أو بلوتوث بتشتغل على طول من غير تعريف.", "Your audio chip has no working driver for now. USB and Bluetooth audio work at once without one."}},
	{ID: "mic", Where: "mac", Title: T{"المايك أو السماعة السلك مش شغالين", "The microphone or the headphone jack does not work"}, List: sounds,
		End: T{"مايك اللابتوبات الحديثة غالبًا نوعه مالوش تعريف لماك. مايك USB أو سماعة بلوتوث بيحلوا الموضوع.", "The microphones of recent laptops usually have no macOS driver. A USB microphone or a Bluetooth headset solves it."}},
	{ID: "bright", Where: "mac", Kind: "laptop", Title: T{"الإضاءة مش بتتغيّر", "The brightness does not change"}, List: only("backlight", "brightness-keys", "igfx-blr")},
	{ID: "input", Kind: "laptop", Title: T{"الكيبورد أو التاتش باد مش شغالين", "The keyboard or touchpad does not work"},
		First: []T{{"وصّل كيبورد وماوس USB عشان تكمّل لحد ما المشكلة تتحل.", "Plug in a USB keyboard and mouse to carry on until this is solved."}}, List: inputs},
	{ID: "wake", Where: "mac", Title: T{"بيصحى لوحده بعد ما ينام", "It wakes up right after going to sleep"}, Live: []string{"sleep"}, List: asleep("instant-wake", "usbx", "power-panic"), End: noSleep},
	{ID: "nosleep", Where: "mac", Title: T{"مش بينام خالص، أو بيفضل سخن وهو نايم", "It never goes to sleep, or stays hot while asleep"},
		First: []T{{"اقفل البرامج المفتوحة، وافصل أي حاجة في الـ USB، ومن قايمة التفاحة دوس Sleep. لو نام كده، يبقى برنامج أو جهاز USB هو السبب.", "Close your apps, unplug everything from USB and choose Sleep from the Apple menu. If it sleeps now, an app or a USB device is the cause."}},
		Live:  []string{"sleep"}, List: asleep("usb-ports", "usbx", "power-panic"), End: noSleep},
	{ID: "crash", Where: "mac", Title: T{"بيعمل إعادة تشغيل أو بيقفل وهو نايم", "It restarts or shuts down while asleep"}, Live: []string{"sleep"}, List: asleep("power-panic", "nvme", "usb-ports", "igfx-wake"), End: noSleep},
	{ID: "dark", Where: "mac", Title: T{"الشاشة بتفضل سودا بعد النوم", "The screen stays black after sleep"}, List: asleep("igfx-wake", "instant-wake", "power-panic"), End: noSleep},
	{ID: "slow", Where: "mac", Title: T{"كل حاجة بطيئة ومفيش شفافية", "Everything is slow and nothing is transparent"},
		First: []T{{"ده معناه إن تعريف كارت الشاشة مش شغال. خلي فلاشة الإقلاع جنبك: لو الشاشة سودت بعد الحل، قوم من الفلاشة وادوس «رجّع آخر تعديل».", "This means the graphics driver is not running. Keep the boot drive at hand: if the screen goes black after a try, start from the drive and press Undo the last change."}},
		List: func(s *Stage, _ string) []remedy {
			if _, tr := s.F.trial(); tr == routes["xe"] {
				return tryFixes("xe")
			} else if tr != nil {
				return nil
			}
			return append(tryFixes("igpu", "gpu-spoof"), s.dark()...)
		}},
	{ID: "wifi", Where: "mac", Title: T{"الواي فاي مش شغال", "Wi-Fi does not work"},
		First: []T{{"مع كروت Intel لازم تفتح برنامج HeliPort، وهو اللي بيوريك الشبكات.", "With Intel cards, open the HeliPort app; it shows the networks."}},
		List: func(s *Stage, _ string) []remedy {
			l := tryFixes("conflicts")
			for _, w := range s.F.pci(0x0280) {
				l = append(l, tryFix(map[bool]string{true: "wifi-intel", false: "wifi-broadcom"}[w.Vendor == 0x8086]))
			}
			return l
		}, End: T{"لو كارتك مش Intel ولا Broadcom فمالوش تعريف. الحل كارت Intel، أو كابل، أو نت الموبايل بكابل USB.", "A card that is neither Intel nor Broadcom has no driver. Use an Intel card, a cable, or a phone's connection over USB."}},
	{ID: "bt", Where: "mac", Title: T{"البلوتوث مش شغال", "Bluetooth does not work"}, Live: []string{"restart-bluetooth"},
		List: func(s *Stage, _ string) []remedy {
			if f := btFix(s.F); f != "" {
				return tryFixes(f, "usb-ports")
			}
			return nil
		}, End: T{"اقفل الجهاز خالص وافصل الكهربا دقيقة وافتحه. لو لسه، الكارت غالبًا مالوش تعريف، ومحوّل بلوتوث USB رخيص بيحلها.", "Shut down, unplug the power for a minute and start again. If it still fails, the card probably has no driver, and a cheap USB Bluetooth adapter solves it."}},
	{ID: "usb", Where: "mac", Title: T{"مدخل USB مش شغال", "A USB port does not work"}, List: only("usb-ports", "xhci-limit", "usbx")},
	{ID: "store", Where: "mac", Title: T{"App Store أو iMessage مش بيسجّلوا دخول", "The App Store or iMessage refuses to sign in"}, Live: []string{"net-reset"}, List: only("en0")},
}

// TroubleView is what the page needs to offer a trouble.
type TroubleView struct {
	ID    string `json:"id"`
	Title T      `json:"title"`
	First []T    `json:"first,omitempty"`
	Words []word `json:"words,omitempty"`
}

// troublesFor lists what to offer; busy names the apps that keep the machine
// from sleeping right now.
func troublesFor(win, laptop bool, busy []string) (out []TroubleView) {
	for _, t := range troubles {
		if (t.Where == "" || (t.Where == "win") == win) && (t.Kind == "" || laptop) {
			if t.ID == "nosleep" && len(busy) > 0 {
				x := "\u2066" + strings.Join(busy, ", ") + "\u2069"
				t.First = append([]T{{"دول مانعين النوم دلوقتي، اقفلهم: " + x, "These keep the machine awake right now, so close them: " + x}}, t.First...)
			}
			out = append(out, TroubleView{t.ID, t.Title, t.First, t.Words})
		}
	}
	return
}

// attempt remembers how far the app got with one trouble.
type attempt struct {
	ID     string   `json:"id"`
	Word   string   `json:"word,omitempty"`
	Done   []string `json:"done"`
	Backup string   `json:"backup,omitempty"` // the EFI before the first try
	Wrote  string   `json:"wrote,omitempty"`  // hash of the config.plist the last try left
	What   []T      `json:"what,omitempty"`
	Time   int64    `json:"time"`
	Open   bool     `json:"open"` // still waiting to hear whether it helped
}

func (a *App) triesPath() string { return filepath.Join(a.Data, "tries.json") }

func (a *App) tries() map[string]*attempt {
	m := map[string]*attempt{}
	b, _ := os.ReadFile(a.triesPath())
	json.Unmarshal(b, &m)
	return m
}

func (a *App) saveTries(m map[string]*attempt) error {
	b, _ := json.Marshal(m)
	return os.WriteFile(a.triesPath(), b, 0o600)
}

// pending is the last try nobody has judged yet.
func (a *App) pending() (last *attempt) {
	for _, x := range a.tries() {
		if x.Open && (last == nil || x.Time > last.Time) {
			last = x
		}
	}
	return
}

// settle records that a trouble is over (or starts it from the beginning).
func (a *App) settle(id string) error {
	m := a.tries()
	for k, x := range m {
		if x.ID == id {
			delete(m, k)
		}
	}
	return a.saveTries(m)
}

func fileHash(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// own finds the EFI this machine starts from, without asking.
func (a *App) own() (string, error) {
	parts := a.stickParts
	if !a.win {
		parts = func() []EFIPart { return listEFI(a.Run) }
	}
	var all []EFIPart
	for _, p := range parts() {
		if p.Booted {
			return p.Dev, nil
		}
		all = append(all, p)
	}
	if a.win {
		switch len(all) {
		case 0:
			return "", tErr{"وصّل فلاشة الإقلاع في الجهاز ده وجرّب تاني.", "Plug the boot drive into this machine and try again."}
		case 1:
			return all[0].Dev, nil
		}
		return "", tErr{"فيه أكتر من فلاشة عليها OpenCore. سيب فلاشة الإقلاع بس وشيل الباقي.", "More than one drive with OpenCore is plugged in. Leave only the boot drive."}
	}
	if len(all) == 1 {
		return all[0].Dev, nil
	}
	return "", tErr{"مش عارف الجهاز قام من أنهي قسم EFI. افتحه بنفسك من «للمحترفين».", "It is not clear which EFI partition the machine started from. Open it yourself under For experts."}
}

// HelpView is the answer to "it still does not work".
type HelpView struct {
	ID   string `json:"id"`
	What []T    `json:"what"`           // what changed
	Now  bool   `json:"now,omitempty"`  // took effect without a restart
	Left int    `json:"left,omitempty"` // how many more there are to try
	End  *T     `json:"end,omitempty"`  // nothing is left
}

// help takes the last try for this trouble back and makes the next one.
func (a *App) help(id, w string) (*HelpView, error) {
	i := slices.IndexFunc(troubles, func(t trouble) bool { return t.ID == id })
	if i < 0 {
		return nil, errors.New("unknown trouble")
	}
	t, m := troubles[i], a.tries()
	at := func(key string) *attempt {
		if m[key] == nil {
			m[key] = &attempt{ID: id}
		}
		x := m[key]
		x.Word, x.Time = w, time.Now().Unix()
		return x
	}
	if !a.win {
		for _, l := range t.Live {
			x := at(id)
			if slices.Contains(x.Done, l) {
				continue
			}
			x.Done = append(x.Done, l)
			if err := fixes[l].Live(a); errors.Is(err, errCancelled) {
				return nil, err
			} else if err != nil {
				continue // nothing for it to do here
			}
			x.What, x.Open = []T{fixes[l].Title}, true
			return &HelpView{ID: id, What: x.What, Now: l != "net-reset", Left: 1}, a.saveTries(m)
		}
	}
	end := func(x *attempt) (*HelpView, error) {
		x.Open, x.Backup, x.Wrote = false, "", ""
		e := t.End
		if e.En == "" {
			e = T{"جرّبت كل الحلول اللي عندي للمشكلة دي. اكتب رسالة الذكاء الاصطناعي من تحت: فيها كل تفاصيل جهازك وكل اللي اتجرّب.",
				"Every solution I have for this has been tried. Write the AI message below: it holds every detail of your machine and everything that was tried."}
		}
		return &HelpView{ID: id, What: []T{}, End: &e}, a.saveTries(m)
	}
	if t.List == nil {
		return end(at(id))
	}

	dev, err := a.own()
	if err != nil {
		return nil, err
	}
	if err := a.load(dev); err != nil {
		return nil, err
	}
	defer a.dropWork()
	here := filepath.Join(a.work, "base")
	key := id
	if len(t.Words) > 0 {
		if w == "" {
			b, _ := os.ReadFile(filepath.Join(here, "oc.log"))
			if l := tail(string(b), 6, 2000); strings.Contains(l, "EXITBS:START") {
				w = "exitbs"
			}
		}
		key += ":" + w
	}
	x, start := at(key), here
	if saved := filepath.Join(a.Data, "backups", x.Backup, "EFI"); x.Backup != "" && x.Wrote == fileHash(filepath.Join(here, "OC", "config.plist")) && exists(filepath.Join(saved, "OC")) {
		start = saved
	} else {
		x.Backup = "" // the EFI has changed since; go on from what is there now
	}
	plain, err := a.planWith(start, func(*Stage) error { return nil })
	if err != nil {
		return nil, err
	}
	cfg := clone(a.stage.Cfg)
	list := t.List(a.stage, w)
	for n, r := range list {
		if slices.Contains(x.Done, r.ID) {
			continue
		}
		pl, err := a.planWith(start, r.Do)
		if err != nil {
			if net := netErr(err); net != err {
				return nil, net // worth another go once the connection is back
			}
			x.Done = append(x.Done, r.ID)
			continue
		}
		x.Done = append(x.Done, r.ID)
		if same(cfg, a.stage.Cfg) && len(pl.Files) <= len(plain.Files) || len(pl.Blockers) > len(plain.Blockers) {
			continue // already in place, or it would break something
		}
		files, err := diffTrees(a.stage.Dir, filepath.Join(here, "OC"))
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			continue
		}
		wrote := fileHash(filepath.Join(a.stage.Dir, "config.plist"))
		id2, err := a.install(a.stage.Dir, files, a.stage.Log)
		if err != nil {
			return nil, err
		}
		if x.Backup == "" {
			x.Backup = id2
		}
		news := slices.DeleteFunc(pl.Changes, func(t T) bool { return strings.Contains(t.En, "is already there") })
		x.Wrote, x.What, x.Open = wrote, news, true
		left := 0
		for _, y := range list[n+1:] {
			if !slices.Contains(x.Done, y.ID) {
				left++
			}
		}
		return &HelpView{ID: id, What: x.What, Left: left}, a.saveTries(m)
	}
	if start != here { // nothing helped, so put things back as they were
		files, err := diffTrees(filepath.Join(start, "OC"), filepath.Join(here, "OC"))
		if err != nil {
			return nil, err
		}
		if len(files) > 0 {
			if _, err := a.install(filepath.Join(start, "OC"), files, []T{{"قبل الرجوع للأصل بعد ما الحلول خلصت", "Before going back to the start"}}); err != nil {
				return nil, err
			}
		}
	}
	return end(x)
}

// undoLast puts the newest backup of the EFI in use back.
func (a *App) undoLast() (string, error) {
	dev, err := a.own()
	if err != nil {
		return "", err
	}
	if err := a.load(dev); err != nil {
		return "", err
	}
	defer a.dropWork()
	for _, b := range a.backups() {
		if strings.EqualFold(b.UUID, a.part.UUID) {
			return a.restore(b.ID)
		}
	}
	return "", tErr{"مفيش نسخة احتياطية للـ EFI ده.", "There is no backup of this EFI."}
}

// fixAll applies every repair the scan is sure about, or only the ones named.
func (a *App) fixAll(only []string) (any, error) {
	var ids, live []string
	take := func(l []Finding) {
		for _, x := range l {
			f := fixes[x.Fix]
			switch {
			case !x.Auto || x.Level != "bad" && x.Level != "warn":
			case f.Live != nil && !slices.Contains(live, x.Fix):
				live = append(live, x.Fix)
			case f.EFI != nil && !slices.Contains(ids, x.Fix):
				ids = append(ids, x.Fix)
			}
		}
	}
	did := []T{}
	for _, id := range only {
		if fixes[id].EFI == nil {
			return nil, errors.New("unknown fix")
		}
		ids = append(ids, id)
	}
	if len(only) == 0 {
		take(diagnose(a.scanned()))
	}
	dev, err := a.own()
	if err != nil {
		return nil, err
	}
	if err := a.load(dev); err != nil {
		return nil, err
	}
	defer a.dropWork()
	s, err := openStage(filepath.Join(a.work, "base", "OC"), a.scanned().Darwin, a.store)
	if err != nil {
		return nil, err
	}
	s.F = a.scanned()
	if len(only) == 0 {
		take(diagnoseEFI(s))
	}
	p := Params{}
	if c, l := s.F.sound(""); c != nil && !s.hasLayout() {
		p = Params{c.ID, l[0]}
	} else if c != nil {
		p.Codec = c.ID
		for _, id := range l {
			if argValue(s, "alcid") == strconv.Itoa(id) {
				p.Layout = id
			}
		}
		if p.Layout == 0 && slices.Contains(ids, "audio") {
			p.Layout = l[0]
		}
	}
	pl, err := a.plan(ids, p, nil)
	if err != nil {
		return nil, netErr(err)
	}
	if len(pl.Blockers) > 0 {
		return nil, tErr(pl.Blockers[0])
	}
	if len(pl.Files) > 0 {
		if _, err := a.apply(); err != nil {
			return nil, err
		}
		for _, id := range ids {
			did = append(did, fixes[id].Title)
		}
	}
	for _, id := range live {
		if err := fixes[id].Live(a); err != nil {
			return nil, err
		}
		did = append(did, fixes[id].Title)
	}
	return map[string]any{"did": did, "restart": len(pl.Files) > 0}, nil
}

var bootRe = regexp.MustCompile(`sec = (\d+)`)

// restart tells whether something written since the machine started is still
// waiting for the next start.
func (a *App) restart(uuid string) bool {
	m := bootRe.FindStringSubmatch(a.Run.Out("boottime", "sysctl", "-n", "kern.boottime"))
	if m == nil {
		return false
	}
	sec, _ := strconv.ParseInt(m[1], 10, 64)
	up := time.Unix(sec, 0)
	for _, b := range a.backups() {
		if t, err := time.ParseInLocation("2006-01-02_15-04-05.000", b.ID, time.Local); err == nil && strings.EqualFold(b.UUID, uuid) && t.After(up) {
			return true
		}
	}
	for id := range know.Packages {
		if x, err := os.Stat(a.undoPath(id)); err == nil && x.ModTime().After(up) {
			return true
		}
	}
	return false
}

// onStick tells whether macOS was started from a USB drive, and which
// internal EFI partition belongs to the disk macOS itself is on.
func (a *App) onStick() (from, to *EFIPart) {
	parts := listEFI(a.Run)
	var inside []EFIPart
	for i, p := range parts {
		if p.Booted && !p.Inside {
			from = &parts[i]
		}
		if p.Inside {
			inside = append(inside, p)
		}
	}
	if from == nil {
		return nil, nil
	}
	var root struct {
		ParentWholeDisk    string
		APFSPhysicalStores []struct{ APFSPhysicalStore string }
	}
	plist.Unmarshal([]byte(a.Run.Out("diskutil-info-root", "diskutil", "info", "-plist", "/")), &root)
	disk := root.ParentWholeDisk
	if len(root.APFSPhysicalStores) > 0 {
		disk = partRe.ReplaceAllString(root.APFSPhysicalStores[0].APFSPhysicalStore, "")
	}
	for i, p := range inside {
		if partRe.ReplaceAllString(p.Dev, "") == disk {
			return from, &inside[i]
		}
	}
	if len(inside) == 1 {
		return from, &inside[0]
	}
	return from, nil
}

var partRe = regexp.MustCompile(`s\d+$`)

// moveHome moves the EFI from the USB drive to the disk macOS is on.
func (a *App) moveHome() error {
	from, to := a.onStick()
	if from == nil || to == nil {
		return tErr{"مش عارف أحدد الهارد المناسب. انقله بنفسك من «للمحترفين».", "The right disk is not clear. Move it yourself under For experts."}
	}
	if err := a.load(from.Dev); err != nil {
		return err
	}
	defer a.dropWork()
	err := a.move(to.Dev)
	a.moved = err == nil
	return err
}
