package main

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Options are the choices a user makes in the Windows edition while building
// and can change again in the Mac edition. Both show the same list, read from
// and written to config.plist, so there is nothing else to keep in step.

type Choice struct {
	V string `json:"v"`
	T T      `json:"t"`
}

type Option struct {
	ID      string
	Kind    string // bool (on/off), choice, text
	Title   T
	Text    T
	Adv     bool
	show    func(*Stage) bool
	choices func(*Stage) []Choice
	get     func(*Stage) string
	set     func(*Stage, string) error
}

// OptionView is an Option with its value on this machine.
type OptionView struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Title   T        `json:"title"`
	Text    T        `json:"text"`
	Adv     bool     `json:"adv"`
	Value   string   `json:"value"`
	Choices []Choice `json:"choices,omitempty"`
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (s *Stage) hasArg(names ...string) bool {
	return slices.ContainsFunc(s.bootArgs(), isArg(names...))
}

func argValue(s *Stage, name string) string {
	for _, a := range s.bootArgs() {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

// boolOption is a switch over any getter and setter.
func boolOption(id string, title, text T, adv bool, show func(*Stage) bool, get func(*Stage) bool, set func(*Stage, bool)) Option {
	return Option{ID: id, Kind: "bool", Title: title, Text: text, Adv: adv, show: show,
		get: func(s *Stage) string { return onOff(get(s)) },
		set: func(s *Stage, v string) error { set(s, v == "on"); return nil }}
}

func quirkOption(section, name string, title, text T) Option {
	return boolOption("q-"+section+"-"+name, title, text, true,
		func(s *Stage) bool { _, ok := sub(s.Cfg, section, "Quirks")[name].(bool); return ok },
		func(s *Stage) bool { v, _ := sub(s.Cfg, section, "Quirks")[name].(bool); return v },
		func(s *Stage, v bool) { s.quirk(section, name, v) })
}

var argRe = regexp.MustCompile(`^[A-Za-z0-9_.,:=+/-]{1,80}$`)

// ownArgs are boot arguments that other options control.
var ownArgs = isArg("-v", "debug", "keepsyms", "alcid", "-wegnoegpu", "-wex-tgl-edp-keep")

var options = []Option{
	boolOption("verbose", T{"إظهار كلام الإقلاع", "Show boot text"},
		T{"سيبه مفتوح لحد ما الجهاز يستقر: لو وقف، الكلام اللي على الشاشة هو اللي بيعرّفنا السبب.", "Keep it on until the machine is stable: if it stops, the text on screen tells us why."}, false, nil,
		func(s *Stage) bool { return s.hasArg("-v") },
		func(s *Stage, v bool) {
			if v {
				s.setBootArgs(isArg("-v", "debug", "keepsyms"), "-v", "keepsyms=1", "debug=0x100")
			} else {
				s.setBootArgs(isArg("-v", "debug", "keepsyms"))
			}
		}),
	{ID: "picker", Kind: "choice", Title: T{"قايمة اختيار النظام", "System picker"},
		Text: T{"القايمة اللي بتختار منها ماك أو ويندوز كل ما تفتح الجهاز.", "The menu where you choose macOS or Windows each time the machine starts."},
		choices: func(*Stage) []Choice {
			return []Choice{{"0", T{"تستنى لحد ما أختار", "Wait until I choose"}}, {"5", T{"تستنى 5 ثواني", "Wait 5 seconds"}},
				{"10", T{"تستنى 10 ثواني", "Wait 10 seconds"}}, {"30", T{"تستنى 30 ثانية", "Wait 30 seconds"}},
				{"hide", T{"مخفية (Option وقت الإقلاع يظهرها)", "Hidden (hold Option at start to show it)"}}}
		},
		get: func(s *Stage) string {
			b := sub(s.Cfg, "Misc", "Boot")
			if v, _ := b["ShowPicker"].(bool); !v {
				return "hide"
			}
			return fmt.Sprint(num(b, "Timeout"))
		},
		set: func(s *Stage, v string) error {
			b := sub(s.Cfg, "Misc", "Boot")
			b["ShowPicker"], b["PollAppleHotKeys"] = v != "hide", v == "hide"
			var n uint64 = 1
			fmt.Sscan(v, &n)
			b["Timeout"] = n
			return nil
		}},
	{ID: "lang", Kind: "choice", Title: T{"لغة التسطيب", "Installer language"}, Text: T{"تقدر تغيّرها من جوه ماك في أي وقت.", "You can change it inside macOS at any time."},
		choices: func(*Stage) []Choice {
			var c []Choice
			for _, l := range languages {
				if l.Mac != "" {
					c = append(c, Choice{l.Mac, T{l.Name, l.Name}})
				}
			}
			return c
		},
		get: func(s *Stage) string {
			b, _ := sub(s.Cfg, "NVRAM", "Add", bootGUID)["prev-lang:kbd"].([]byte)
			return string(b)
		},
		set: func(s *Stage, v string) error {
			sub(s.Cfg, "NVRAM", "Add", bootGUID)["prev-lang:kbd"] = []byte(v)
			return nil
		}},
	{ID: "audio", Kind: "choice", Title: T{"رقم الصوت (layout)", "Audio layout"},
		Text: T{"لو الصوت مش شغال أو المايك أو السماعات ناقصين، جرّب رقم تاني من هنا.", "If there is no sound, or the microphone or headphones are missing, try another number here."},
		show: func(s *Stage) bool { return s.F.codec() != nil },
		choices: func(s *Stage) []Choice {
			var out []Choice
			for _, l := range s.F.codec().Layouts {
				x := fmt.Sprintf("%d: %s", l.ID, l.C)
				out = append(out, Choice{fmt.Sprint(l.ID), T{x, x}})
			}
			return out
		},
		get: func(s *Stage) string { return argValue(s, "alcid") },
		set: func(s *Stage, v string) error { s.setBootArgs(isArg("alcid", "-shdavd"), "alcid="+v); return nil }},
	boolOption("win-smbios", T{"الويندوز يشوف بيانات جهازك الأصلية", "Windows sees your machine's real identity"},
		T{"من غيره الويندوز اللي بيقوم من قايمة OpenCore هيشوف الجهاز على إنه ماك، وممكن يطلب تفعيل تاني.", "Without it, Windows started from the OpenCore menu sees a Mac and may ask to be activated again."}, false, nil,
		func(s *Stage) bool {
			v, _ := sub(s.Cfg, "Kernel", "Quirks")["CustomSMBIOSGuid"].(bool)
			return v && str(sub(s.Cfg, "PlatformInfo"), "UpdateSMBIOSMode") == "Custom"
		},
		func(s *Stage, v bool) {
			sub(s.Cfg, "Kernel", "Quirks")["CustomSMBIOSGuid"] = v
			sub(s.Cfg, "PlatformInfo")["UpdateSMBIOSMode"] = map[bool]string{true: "Custom", false: "Create"}[v]
		}),
	boolOption("no-dgpu", T{"قفل كارت الشاشة الخارجي في ماك", "Switch the add-on graphics card off in macOS"},
		T{"بيوفر بطارية وحرارة لو الكارت مالوش تعريف. الويندوز مش بيتأثر.", "Saves battery and heat when the card has no driver. Windows is not affected."}, false,
		func(s *Stage) bool {
			_, tr := s.F.trial() // only WhateverGreen can do this
			return tr == nil && len(s.F.external()) > 0 && s.F.intelGPU() != nil
		},
		func(s *Stage) bool { return s.hasArg("-wegnoegpu") },
		func(s *Stage, v bool) {
			if v {
				s.setBootArgs(isArg("-wegnoegpu"), "-wegnoegpu")
			} else {
				s.setBootArgs(isArg("-wegnoegpu"))
			}
		}),
	{ID: "smbios", Kind: "choice", Title: T{"موديل الماك", "Mac model"},
		Text: T{"التطبيق بيختار الأقرب لجهازك. لو غيّرته بعد ما تعمل سيريال، لازم تعمل سيريال جديد للموديل الجديد.", "The closest match is chosen for you. If you change it after making a serial number, make a new one for the new model."},
		choices: func(s *Stage) []Choice {
			var out []Choice
			for _, m := range macModels(s.F.Laptop, s.Darwin, s.F.Major) {
				out = append(out, Choice{m, T{m, m}})
			}
			return out
		},
		get: func(s *Stage) string { return str(sub(s.Cfg, "PlatformInfo", "Generic"), "SystemProductName") },
		set: func(s *Stage, v string) error {
			sub(s.Cfg, "PlatformInfo", "Generic")["SystemProductName"] = v
			return nil
		}},
	{ID: "igpu", Kind: "choice", Adv: true, Title: T{"إعداد شاشة Intel", "Intel display setting"},
		Text: T{"لو الشاشة سودا أو مخرج HDMI مش شغال، جرّب إعداد تاني (ig-platform-id).", "If the screen stays black or HDMI fails, try another setting (ig-platform-id)."},
		show: func(s *Stage) bool {
			p, ok := sub(s.Cfg, "DeviceProperties", "Add")[igpuPath].(dict)
			_, has := p["AAPL,ig-platform-id"].([]byte)
			return ok && has && s.F.intelGPU() != nil
		},
		choices: func(s *Stage) []Choice {
			var out []Choice
			for _, x := range strings.Split(framebuffers(s), "|") {
				id, t, ok := strings.Cut(x, " ")
				if ok {
					first, rest, _ := strings.Cut(t, " ")
					w, plain := fbUses[first]
					if !plain {
						w = T{first, first}
					}
					out = append(out, Choice{id, T{strings.TrimSpace(id + ": " + w.Ar + " " + rest), strings.TrimSpace(id + ": " + w.En + " " + rest)}})
				}
			}
			return out
		},
		get: func(s *Stage) string {
			b, _ := sub(s.Cfg, "DeviceProperties", "Add", igpuPath)["AAPL,ig-platform-id"].([]byte)
			return strings.ToUpper(hex.EncodeToString(b))
		},
		set: func(s *Stage, v string) error {
			b, err := hex.DecodeString(v)
			if err == nil {
				sub(s.Cfg, "DeviceProperties", "Add", igpuPath)["AAPL,ig-platform-id"] = b
			}
			return err
		}},
	boolOption("xe-dvmt", T{"ذاكرة كارت Intel في الـ BIOS أقل من 96MB", "The BIOS gives Intel graphics less than 96 MB"},
		T{"سيبه مفتوح لو معرفتش تغيّر DVMT Pre-Allocated. لو خليتها 96MB أو أكتر من الـ BIOS، اقفله.", "Leave it on if you could not change DVMT Pre-Allocated. If you set 96 MB or more in the BIOS, turn it off."}, false,
		func(s *Stage) bool { return s.hasArg("-allow3d") },
		func(s *Stage) bool {
			d, _ := sub(s.Cfg, "DeviceProperties", "Add")[igpuPath].(dict)
			b, _ := d["framebuffer-stolenmem"].([]byte)
			return hex.EncodeToString(b) == "0000c003"
		},
		func(s *Stage, v bool) { s.dvmt60(v) }),
	boolOption("xe-edp", T{"شاشة اللابتوب بتسود لما ماك يبدأ (Intel جيل 11)", "The laptop screen goes dark when macOS takes over (Intel 11th gen)"},
		T{"جرّبه بس لو الشاشة بتقفل بعد كلام الإقلاع.", "Try it only if the screen switches off after the boot text."}, true,
		func(s *Stage) bool {
			g := s.F.intelGPU()
			return s.hasArg("-allow3d") && s.F.Laptop && g != nil && g.Device>>8 == 0x9a
		},
		func(s *Stage) bool { return s.hasArg("-wex-tgl-edp-keep") },
		func(s *Stage, v bool) {
			s.setBootArgs(isArg("-wex-tgl-edp-keep"))
			if v {
				s.setBootArgs(isArg(), "-wex-tgl-edp-keep")
			}
		}),
	boolOption("bios-entry", T{"تسجيل OpenCore في قايمة الـ BIOS", "Register OpenCore in the BIOS boot list"},
		T{"مفيد لما الـ EFI يبقى على الهارد: بيخلي OpenCore يفضل الأول حتى لو الويندوز غيّر الترتيب. سيبه مقفول على الفلاشة.",
			"Useful once the EFI is on the internal disk: OpenCore stays first even if Windows changes the order. Leave it off on a USB stick."}, true, nil,
		func(s *Stage) bool { return str(sub(s.Cfg, "Misc", "Boot"), "LauncherOption") == "Full" },
		func(s *Stage, v bool) {
			sub(s.Cfg, "Misc", "Boot")["LauncherOption"] = map[bool]string{true: "Full", false: "Disabled"}[v]
		}),
	boolOption("tools", T{"إظهار أدوات OpenCore في القايمة", "Show extra entries in the picker"},
		T{"زي Recovery وتصفير NVRAM. لو مقفولة بتظهر لما تدوس مسافة.", "Such as Recovery and NVRAM reset. When off, press Space to see them."}, true, nil,
		func(s *Stage) bool { v, _ := sub(s.Cfg, "Misc", "Boot")["HideAuxiliary"].(bool); return !v },
		func(s *Stage, v bool) { sub(s.Cfg, "Misc", "Boot")["HideAuxiliary"] = !v }),
	quirkOption("Booter", "DevirtualiseMmio", T{"DevirtualiseMmio", "DevirtualiseMmio"}, T{"لو الإقلاع بيقف عند EB|#LOG:EXITBS:START جرّب تعكسه.", "If boot stops at EB|#LOG:EXITBS:START, try the other value."}),
	quirkOption("Booter", "SetupVirtualMap", T{"SetupVirtualMap", "SetupVirtualMap"}, T{"نفس الوقفة، على لوحات 2020 والأحدث غالبًا بيبقى مقفول.", "The same stop; boards from 2020 on usually need it off."}),
	quirkOption("Booter", "ProtectUefiServices", T{"ProtectUefiServices", "ProtectUefiServices"}, T{"مطلوب على Z390 والأحدث.", "Needed on Z390 and later boards."}),
	quirkOption("Booter", "EnableWriteUnprotector", T{"EnableWriteUnprotector", "EnableWriteUnprotector"}, T{"للأجهزة القديمة (قبل 2018). عكس RebuildAppleMemoryMap.", "For older machines (before 2018). Opposite of RebuildAppleMemoryMap."}),
	quirkOption("Booter", "RebuildAppleMemoryMap", T{"RebuildAppleMemoryMap", "RebuildAppleMemoryMap"}, T{"للأجهزة الأحدث (2018 وبعدها).", "For newer machines (2018 on)."}),
	quirkOption("Booter", "SyncRuntimePermissions", T{"SyncRuntimePermissions", "SyncRuntimePermissions"}, T{"بيتفتح مع RebuildAppleMemoryMap.", "Goes with RebuildAppleMemoryMap."}),
	quirkOption("Kernel", "AppleXcpmCfgLock", T{"AppleXcpmCfgLock", "AppleXcpmCfgLock"}, T{"اقفله بس لو قفلت CFG Lock من الـ BIOS.", "Turn off only if CFG Lock is disabled in the BIOS."}),
	quirkOption("Kernel", "DisableIoMapper", T{"DisableIoMapper", "DisableIoMapper"}, T{"بيتخطى VT-d. كروت شبكة Aquantia وبعض I225 محتاجينه مقفول.", "Skips VT-d. Aquantia and some I225 network cards need it off."}),
	quirkOption("Kernel", "DisableRtcChecksum", T{"DisableRtcChecksum", "DisableRtcChecksum"}, T{"لو الـ BIOS بيرجع لإعدادات المصنع بعد ماك.", "If the BIOS resets itself after using macOS."}),
	quirkOption("Kernel", "XhciPortLimit", T{"XhciPortLimit", "XhciPortLimit"}, T{"لـ macOS 10.15 والأقدم بس. مع الأحدث لازم مقفول.", "Only for macOS 10.15 and earlier; must be off on later ones."}),
	quirkOption("UEFI", "ReleaseUsbOwnership", T{"ReleaseUsbOwnership", "ReleaseUsbOwnership"}, T{"لو الكيبورد أو الفلاشة بيختفوا وقت الإقلاع.", "If the keyboard or USB stick disappears during boot."}),
	quirkOption("UEFI", "UnblockFsConnect", T{"UnblockFsConnect", "UnblockFsConnect"}, T{"لأجهزة HP لو أقسام الهارد مش بتظهر في القايمة.", "For HP machines whose disks do not show in the picker."}),
	{ID: "args", Kind: "text", Adv: true, Title: T{"أوامر إقلاع إضافية (boot-args)", "Extra boot arguments"},
		Text: T{"افصل بينها بمسافة. الأوامر اللي الاختيارات التانية بتتحكم فيها مش بتظهر هنا.", "Separate them with spaces. Arguments that other options control are not shown."},
		get: func(s *Stage) string {
			return strings.Join(slices.DeleteFunc(s.bootArgs(), ownArgs), " ")
		},
		set: func(s *Stage, v string) error {
			add := strings.Fields(v)
			if len(add) > 40 {
				return tErr{"أوامر إقلاع كتير أوي", "Too many boot arguments"}
			}
			for _, a := range add {
				if !argRe.MatchString(a) || ownArgs(a) {
					return tErr{"الأمر ده مش مقبول هنا: " + a, "This argument is not accepted here: " + a}
				}
			}
			s.setBootArgs(func(a string) bool { return !ownArgs(a) }, add...)
			return nil
		}},
}

func option(id string) *Option {
	for i := range options {
		if options[i].ID == id {
			return &options[i]
		}
	}
	return nil
}

// list shows an option's choices; a value set elsewhere is kept visible.
func (o *Option) list(s *Stage) []Choice {
	if o.choices == nil {
		return nil
	}
	l, v := o.choices(s), o.get(s)
	if v != "" && !slices.ContainsFunc(l, func(c Choice) bool { return c.V == v }) {
		l = append([]Choice{{v, T{v, v}}}, l...)
	}
	return l
}

func (s *Stage) optionViews() []OptionView {
	out := []OptionView{}
	for i := range options {
		o := &options[i]
		if o.show == nil || o.show(s) {
			out = append(out, OptionView{o.ID, o.Kind, o.Title, o.Text, o.Adv, o.get(s), o.list(s)})
		}
	}
	return out
}

// valid tells whether the option applies here and can take this value.
func (o *Option) valid(s *Stage, v string) bool {
	if o.show != nil && !o.show(s) {
		return false
	}
	switch o.Kind {
	case "bool":
		return v == "on" || v == "off"
	case "choice":
		return slices.ContainsFunc(o.list(s), func(c Choice) bool { return c.V == v })
	}
	return true
}

// setOptions applies the user's choices, in the order options are listed.
func (s *Stage) setOptions(m map[string]string) error {
	for id := range m {
		if option(id) == nil {
			return fmt.Errorf("unknown option %q", id)
		}
	}
	for i := range options {
		o := &options[i]
		v, ok := m[o.ID]
		if !ok || o.show != nil && !o.show(s) || o.get(s) == v {
			continue
		}
		if !o.valid(s, v) {
			return tErr{o.Title.Ar + ": القيمة دي مش متاحة: " + v, o.Title.En + ": this value is not available: " + v}
		}
		if err := o.set(s, v); err != nil {
			return err
		}
		label := T{v, v}
		for _, c := range o.list(s) {
			if c.V == v {
				label = c.T
			}
		}
		if o.Kind == "bool" {
			label = map[string]T{"on": {"مفتوح", "on"}, "off": {"مقفول", "off"}}[v]
		}
		s.Log = append(s.Log, T{o.Title.Ar + ": \u2068" + label.Ar + "\u2069", o.Title.En + ": " + label.En})
	}
	return nil
}

// codec is the first sound codec AppleALC knows.
func (f *Facts) codec() *Codec {
	for _, id := range f.Codecs {
		for i := range codecs {
			if codecs[i].ID == id && len(codecs[i].Layouts) > 0 {
				return &codecs[i]
			}
		}
	}
	return nil
}

// fbUses is what the words in framebuffers stand for.
var fbUses = map[string]T{
	"laptop":  {"لابتوب", "for a laptop"},
	"monitor": {"بشاشة", "with a monitor"},
	"none":    {"من غير شاشة", "without a monitor"},
}

// framebuffers lists the ig-platform-id values Dortania's guide gives for
// this machine's Intel graphics, bytes in config.plist order.
func framebuffers(s *Stage) string {
	g := s.F.intelGPU()
	if g == nil {
		return ""
	}
	gen, _, _ := intelGPU(g.Device)
	if gen == "Skylake" && s.Darwin >= 22 {
		gen = "Kaby Lake"
	}
	book, desk := "", ""
	switch gen {
	case "Ivy Bridge":
		book = "03006601 1366x768|04006601 1600x900 +|09006601 eDP|0B006601 NUC"
		desk = "0A006601 monitor|07006201 none"
	case "Haswell":
		book = "0600260A HD 4200/4400/4600|0500260A HD 5000/5100/5200|0300220D NUC"
		desk = "0300220D monitor|04001204 none"
	case "Broadwell":
		book = "06002616 laptop|02001616 NUC"
		desk = "07002216 monitor"
	case "Skylake":
		book = "00001619 HD 515/520/530/540/550|00001B19 HD 510|00001E19 HD 515|02001619 NUC HD 520/530|02002619 NUC HD 540/550"
		desk = "00001219 monitor|01001219 none"
	case "Kaby Lake":
		book = "00001B59 HD 615/620/630/640/650|00001659 HD/UHD 620|0000C087 UHD 617/620|00001E59 NUC HD 615|02002659 NUC HD 640/650"
		desk = "00001259 monitor|03001259 none"
	case "Coffee Lake":
		book = "0900A53E UHD 630|00009B3E UHD 620|07009B3E NUC|0000A53E UHD 655"
		desk = "07009B3E monitor|00009B3E monitor|0300913E none|0300C89B none"
	case "Ice Lake":
		book = "0000528A Iris Plus G4/G7"
	}
	if s.F.Laptop {
		return book
	}
	return desk
}

// macModels lists the Mac identities that can run this macOS, by machine kind.
func macModels(laptop bool, darwin, major int) []string {
	all := map[bool]string{
		true: "MacBookPro8,1:11 MacBookPro8,2:11 MacBookAir5,2:12 MacBookPro9,1:11 MacBookPro9,2:11 MacBookPro10,1:11 MacBookPro10,2:12 MacBookAir6,2:12 MacBookPro11,1:13 MacBookPro11,4:14 MacBookAir7,2:14 " +
			"MacBookPro12,1:14 MacBookPro13,1:16 MacBookPro13,3:16 MacBookPro14,1:16 MacBookPro14,3:16 MacBookPro15,1:17 MacBookPro15,2:17 MacBookAir8,1:18 MacBookPro16,1:19 MacBookPro16,2:19 MacBookPro16,3:19 MacBookAir9,1:19",
		false: "iMac12,2:10 iMac13,1:12 iMac13,2:12 iMac14,4:13 iMac15,1:14 iMac16,2:15 iMac17,1:15 iMac18,1:16 iMac18,3:16 iMac19,1:18 iMac20,1:19 iMac20,2:19 iMacPro1,1:17 MacPro6,1:13 MacPro7,1:19 Macmini7,1:14 Macmini8,1:18",
	}[laptop]
	var out []string
	for _, x := range strings.Fields(all) {
		m, v, _ := strings.Cut(x, ":")
		first := 0
		fmt.Sscan(v, &first)
		last := smbiosLast(m)
		if darwin >= first && (last >= major || last == 0 && darwin <= 17) {
			out = append(out, m)
		}
	}
	return out
}
