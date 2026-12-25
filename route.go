package main

import (
	"slices"
	"strings"
)

func builtinGPU(g PCI) bool {
	return g.Vendor == 0x8086 && strings.HasPrefix(g.Path, igpuPath) || g.Vendor == 0x8086 && g.Path == "" ||
		g.Vendor == 0x1002 && (anyID(know.APU, g.ID()) || strings.HasPrefix(g.Path, "PciRoot(0x0)/Pci(0x8,"))
}

// routeFor finds the project that covers a card, if there is one worth using.
func routeFor(g PCI) *route {
	for _, r := range know.Routes {
		if r.covers(g.ID()) {
			return r
		}
	}
	return nil
}

// soon tells about a card whose driver is still being written.
func soon(g PCI) (why T, link string) {
	for _, x := range know.Soon {
		if anyID(x.IDs, g.ID()) {
			return x.Why, x.Link
		}
	}
	return
}

// builtin is the processor's own graphics when the screen hangs on them. A
// laptop set to its add-on card in the BIOS hides them, or shows them as a
// secondary (0380) device.
func (f *Facts) builtin() *PCI {
	gpus := f.gpus()
	for _, g := range gpus {
		if !builtinGPU(g) {
			continue
		}
		if f.Laptop && g.Class>>8 == 0x0380 && slices.ContainsFunc(gpus, func(x PCI) bool { return x.Class>>8 == 0x0300 && !builtinGPU(x) }) {
			return nil
		}
		return &g
	}
	return nil
}

// screens returns the cards that can show a picture: on a laptop the panel is
// wired to the processor's own graphics.
func (f *Facts) screens() (work, dead []PCI) {
	own := f.builtin()
	for _, g := range f.gpus() {
		switch {
		case g.Vendor != 0x8086 && g.Vendor != 0x1002 && g.Vendor != 0x10de:
			continue
		case f.Laptop && own != nil && !builtinGPU(g), f.Laptop && own == nil && builtinGPU(g):
			dead = append(dead, g)
		case drives(g, f.Darwin):
			work = append(work, g)
		default:
			dead = append(dead, g)
		}
	}
	return
}

// trial returns the card that would show the picture through an outside
// project, when nothing else here can.
func (f *Facts) trial() (PCI, *route) {
	work, dead := f.screens()
	if len(work) > 0 {
		return PCI{}, nil
	}
	own := f.builtin()
	// The processor's own graphics first: their projects are further along.
	slices.SortStableFunc(dead, func(a, b PCI) int {
		n := func(g PCI) int { return map[bool]int{true: 0, false: 1}[builtinGPU(g)] }
		return n(a) - n(b)
	})
	for _, g := range dead {
		r := routeFor(g)
		if r == nil || f.Darwin < r.First || f.Darwin > r.Last || f.Laptop && builtinGPU(g) != (own != nil) {
			continue
		}
		return g, r
	}
	return PCI{}, nil
}

// Kexts of these projects patch the same drivers as WhateverGreen, so the two
// must never run together.
var ownGraphics = []string{"WhateverXe.kext", "RembrandtGPU.kext", "RembrandtGfx.kext", "NootedRed.kext", "PhxBringup.kext"}

// addGreen adds WhateverGreen, unless another graphics driver rules it out.
func (s *Stage) addGreen() error {
	if own := s.ownGraphics(); own != "" {
		return tErr{"الإصلاح ده بيعتمد على WhateverGreen، وده ماينفعش مع " + own, "This fix relies on WhateverGreen, which cannot run together with " + own}
	}
	return kextFix("Lilu.kext", "WhateverGreen.kext")(s, Params{})
}

func (s *Stage) ownGraphics() string {
	names := slices.Clone(ownGraphics)
	for _, r := range know.Routes {
		if slices.Contains(r.Off, "WhateverGreen.kext") {
			names = append(names, r.Kexts...)
		}
	}
	names = slices.DeleteFunc(names, func(n string) bool { return n == "Lilu.kext" })
	for _, e := range s.kexts() {
		for _, n := range names {
			if s.active(e) && strings.EqualFold(str(e, "BundlePath"), n) {
				return n
			}
		}
	}
	return ""
}

// fixXe sets up WhateverXe the way its README asks.
func fixXe(s *Stage, _ Params) error {
	var g *PCI
	for _, x := range s.F.gpus() {
		if routes["xe"].covers(x.ID()) {
			g = &x
		}
	}
	switch {
	case g == nil:
		return tErr{"الإصلاح ده لكروت Intel من الجيل 11 لـ 14 بس", "This fix is only for Intel graphics of the 11th to 14th generations"}
	case s.Darwin < 20 || s.Darwin > 25:
		return tErr{"WhateverXe بيشتغل من macOS 11 لـ macOS 26", "WhateverXe covers macOS 11 to macOS 26"}
	}
	s.disable(T{"بيتعارض مع WhateverXe", "conflicts with WhateverXe"}, "WhateverGreen.kext", "NootedGreen.kext")
	for _, k := range []string{"Lilu.kext", "AMFIAnchor.kext", "AMFIAnchorInjector.kext", "WhateverXe.kext"} {
		if err := s.addKext(k); err != nil {
			return err
		}
	}
	for _, e := range s.kexts() {
		if slices.Contains([]string{"AMFIAnchor.kext", "AMFIAnchorInjector.kext", "WhateverXe.kext"}, str(e, "BundlePath")) {
			e["MinKernel"], e["MaxKernel"] = "20.0.0", "25.99.99"
		}
	}
	s.xeSettings()
	return nil
}

// xeSettings writes everything WhateverXe needs apart from its kexts.
func (s *Stage) xeSettings() {
	// It reads the real card: IDs borrowed for other drivers mislead it.
	d := sub(s.Cfg, "DeviceProperties", "Add", igpuPath)
	for k := range d {
		if strings.HasPrefix(k, "framebuffer-") || k == "device-id" || k == "AAPL,ig-platform-id" {
			delete(d, k)
		}
	}
	// Laptop firmware usually reserves less than the 96 MB the driver expects,
	// and often hides the setting.
	s.dvmt60(s.F.Laptop)
	s.setBootArgs(isArg("-allow3d", "-disablegfxfirmware", "-igfxdvmt", "-igfxvesa", "-wegnoegpu"), "-allow3d", "-disablegfxfirmware", "-igfxdvmt")
	s.csr(0x803)
}

// dvmt60 tells WhateverXe that the firmware reserves only 60 MB for graphics.
func (s *Stage) dvmt60(on bool) {
	if on {
		s.props(igpuPath, map[string]string{"framebuffer-patch-enable": "01000000", "framebuffer-stolenmem": "0000C003"})
		return
	}
	d := sub(s.Cfg, "DeviceProperties", "Add", igpuPath)
	delete(d, "framebuffer-patch-enable")
	delete(d, "framebuffer-stolenmem")
	if len(d) == 0 {
		delete(sub(s.Cfg, "DeviceProperties", "Add"), igpuPath)
	}
}

// csr turns on the given bits of csr-active-config and leaves the others.
func (s *Stage) csr(bits uint32) {
	nv := sub(s.Cfg, "NVRAM", "Add", bootGUID)
	b, _ := nv["csr-active-config"].([]byte)
	b = append(slices.Clone(b), 0, 0, 0, 0)[:4]
	old := uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
	n := old | bits
	if n == old {
		return
	}
	nv["csr-active-config"] = []byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)}
	del := sub(s.Cfg, "NVRAM", "Delete")
	if l, _ := del[bootGUID].([]any); !slices.Contains(l, any("csr-active-config")) {
		del[bootGUID] = append(l, "csr-active-config")
	}
	s.say("حماية SIP: فتح الجزء اللي التعريف محتاجه (%08X)", "SIP: open the part the driver needs (%08X)", n)
}

// Verdict is the one-line answer to "can this machine run macOS?".
type Verdict struct {
	// ok; try (through an outside project); bios (a setting first); card
	// (needs another graphics card); hand (possible, but not with this app);
	// wait (drivers still in development); no
	Tier  string `json:"tier"`
	Title T      `json:"title"`
	Why   T      `json:"why"`
	Tips  []T    `json:"tips,omitempty"`
	Link  string `json:"link,omitempty"`
}

func (p *PC) verdict(best string, why T) Verdict {
	if best != "" {
		v, _ := version(best)
		name := "macOS " + v.ID + " " + v.Name
		if g, r := p.facts(v).trial(); r != nil {
			return Verdict{Tier: "try", Title: T{"ينفع، بس بتعريف تجريبي", "Possible, with an experimental driver"}, Why: r.State, Link: r.Link,
				Tips: []T{{"النسخة المقترحة: \u2068" + name + "\u2069. " + why.Ar, "Suggested version: " + name + ". " + why.En},
					{"سطّبه على هارد تاني أو جنب الويندوز، وماتعتمدش عليه في شغل مهم.", "Install it on another disk or next to Windows, and do not rely on it for important work."},
					{"الكارت: \u2068" + g.Name + " (" + g.ID() + ")\u2069", "Card: " + g.Name + " (" + g.ID() + ")"}}}
		}
		return Verdict{Tier: "ok", Title: T{name, name}, Why: why}
	}
	other := []T{
		{"لو عايز ماك على لابتوب، دوّر على جهاز بمعالج Intel من الجيل 6 لـ 10 وكارت Intel مدمج.", "For macOS on a laptop, look for an Intel processor of the 6th to 10th generation with its built-in graphics."},
		{"لو محتاج برامج الماك دلوقتي على الجهاز ده: أجّر ماك حقيقي وافتحه من النت، زي MacinCloud أو Scaleway. وMac mini مستعمل بمعالج M1 أرخص على المدى الطويل.", "If you need Mac apps on this machine now, rent a real Mac and use it over the internet, for example from MacinCloud or Scaleway. In the long run a used Mac mini with an M1 is cheaper."},
		{"جهازك هيفضل زي ما هو: التطبيق ماغيّرش فيه حاجة.", "Your machine is as it was: the app changed nothing."},
	}
	no := func(w T) Verdict {
		return Verdict{Tier: "no", Title: T{"الجهاز ده ماينفعش يتسطّب عليه ماك", "macOS cannot be installed on this machine"}, Why: w, Tips: other}
	}
	c, ok, cw := p.chip()
	if !ok {
		switch c.Key {
		case "hand":
			return Verdict{Tier: "hand", Title: T{"ممكن، بس يدوي مش بالتطبيق", "Possible, but by hand and not with this app"}, Why: cw, Link: installGuide}
		case "wait":
			for _, g := range p.gpus() {
				if w, l := soon(g); l != "" {
					return Verdict{Tier: "wait", Title: T{"لسه ماينفعش دلوقتي", "Not possible yet"}, Why: T{cw.Ar + " " + w.Ar, cw.En + " " + w.En}, Link: l, Tips: other}
				}
			}
			return Verdict{Tier: "wait", Title: T{"لسه ماينفعش دلوقتي", "Not possible yet"}, Why: cw, Tips: other}
		}
		return no(cw)
	}
	// The processor is fine, so the graphics are what stops it.
	gpus := p.gpus()
	var names []string
	for _, g := range gpus {
		names = append(names, g.Name)
	}
	list := strings.Join(names, " + ")
	mismatch := false // the card has a driver, but not in a version this processor runs
	for _, v := range versions {
		work, _ := p.facts(v).screens()
		mismatch = mismatch || len(work) > 0
	}
	if !p.Laptop {
		w := T{"المعالج بيشتغل مع ماك، بس كارت الشاشة (\u2068" + list + "\u2069) مالوش تعريف.", "The processor works with macOS, but the graphics (" + list + ") have no driver."}
		if len(gpus) == 0 {
			w = T{"المعالج بيشتغل مع ماك، بس مالقيتش كارت شاشة أقدر أتعرّف عليه.", "The processor works with macOS, but no recognisable graphics card was found."}
		} else if mismatch {
			w = T{"مفيش نسخة ماك واحدة بتشغّل المعالج وكارت الشاشة (\u2068" + list + "\u2069) مع بعض.", "No single macOS version runs both the processor and the graphics (" + list + ")."}
		}
		return Verdict{Tier: "card", Title: T{"ينفع، بس محتاج كارت شاشة تاني", "Possible, with another graphics card"}, Why: w,
			Tips: []T{{"كارت زي RX 580 أو RX 6600 بيحل الموضوع. ركّبه وافحص تاني.", "A card such as an RX 580 or RX 6600 solves it. Fit one, then check again."},
				{"لو جهازك صغير ومفيهوش مكان لكارت، يبقى ماينفعش يتسطّب عليه ماك.", "If the machine is too small to take a card, macOS cannot be installed on it."}}, Link: gpuGuide}
	}
	if mismatch {
		return no(T{"مفيش نسخة ماك واحدة بتشغّل المعالج وكارت الشاشة (\u2068" + list + "\u2069) مع بعض، وكارت اللابتوب ماينفعش يتغيّر.",
			"No single macOS version runs both the processor and the graphics (" + list + "), and a laptop's graphics cannot be replaced."})
	}
	if own := p.facts(versions[0]).builtin(); own != nil {
		for _, g := range gpus {
			if k, _, _ := gpuKind(g); !builtinGPU(g) && (k == "ok" || k == "spoof" || routeFor(g) != nil) {
				how := T{"مدعوم من Apple", "is supported by Apple"}
				if r := routeFor(g); r != nil {
					how = T{"ليه تعريف تجريبي (" + r.Name + ")", "has an experimental driver (" + r.Name + ")"}
				}
				return Verdict{Tier: "bios", Title: T{"محتاج إعداد واحد من الـ BIOS الأول", "One BIOS setting has to change first"},
					Why: T{"كارت المعالج (\u2068" + own.Name + "\u2069) مالوش تعريف لماك، وهو اللي موصّل بالشاشة دلوقتي. بس كارتك التاني (\u2068" + g.Name + "\u2069) " + how.Ar + ".",
						"The processor's graphics (" + own.Name + ") have no macOS driver, and the screen is wired to them right now. Your other card (" + g.Name + ") " + how.En + "."},
					Tips: []T{{"ادخل الـ BIOS ودوّر على Discrete GPU only أو dGPU Mode أو MUX أو Discrete Graphics، واختاره، وبعدين افتح التطبيق وافحص تاني.",
						"Enter the BIOS and look for Discrete GPU only, dGPU Mode, MUX or Discrete Graphics. Choose it, then open the app and check again."},
						{"لو اخترته ولسه الرسالة دي بتظهر، دوّر كمان على اختيار يقفل كارت المعالج نفسه (Integrated Graphics).", "If you chose it and still see this message, also look for a setting that turns the processor's own graphics off (Integrated Graphics)."},
						{"لو الاختيار ده مش موجود في جهازك، يبقى ماينفعش يتسطّب عليه ماك.", "If your machine has no such setting, macOS cannot be installed on it."}}}
			}
		}
	}
	for _, g := range gpus {
		if w, l := soon(g); l != "" {
			return Verdict{Tier: "wait", Title: T{"لسه ماينفعش دلوقتي", "Not possible yet"}, Why: w, Link: l, Tips: other}
		}
	}
	if len(gpus) == 0 {
		return no(T{"مالقيتش كارت شاشة أقدر أتعرّف عليه.", "No recognisable graphics card was found."})
	}
	return no(T{"كارت الشاشة (\u2068" + list + "\u2069) مالوش تعريف في أي نسخة من ماك، لا من Apple ولا من أي مشروع خارجي. من غير تعريف ماك بيبقى بطيء جدًا وماينفعش يتستخدم، وكارت اللابتوب ماينفعش يتغيّر.",
		"The graphics (" + list + ") have no driver in any version of macOS, from Apple or any outside project. Without one macOS is too slow to use, and a laptop's graphics cannot be replaced."})
}
