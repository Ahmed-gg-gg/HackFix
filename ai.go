package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// The AI helper writes one message that tells any AI model everything about
// this machine and what HackFix put in its EFI, so that it can take over as
// the helper. The answer can carry a short block that HackFix reads back,
// shows as a preview, and applies only after the user agrees.

type aiStage struct {
	ID string `json:"id"`
	T  T      `json:"t"`
}

var aiStages = []aiStage{
	{"windows", T{"لسه في الويندوز بجهّز", "Still preparing in Windows"}},
	{"usb", T{"الجهاز مش بيقوم من الفلاشة", "The machine does not start from the USB drive"}},
	{"picker", T{"قايمة OpenCore مش بتظهر أو ناقصة", "The OpenCore menu is missing or incomplete"}},
	{"boot", T{"وقف على كلام أو تفاحة وقت الإقلاع", "It stops on text or the Apple logo while starting"}},
	{"loop", T{"بيعمل إعادة تشغيل لوحده", "It keeps restarting by itself"}},
	{"installer", T{"مشكلة جوه برنامج التسطيب", "A problem inside the macOS installer"}},
	{"dual", T{"مشكلة مع الويندوز أو القايمة بعد التسطيب", "Windows or the menu misbehaves after installing"}},
	{"after", T{"ماك شغال بس فيه حاجة مش شغالة", "macOS runs but something does not work"}},
	{"other", T{"حاجة تانية", "Something else"}},
}

type aiInput struct {
	Stage string
	Text  string
	Lang  string // the user's language, in English
	Rec   *Record
	S     *Stage // the EFI in use, or nil
	PC    *PC    // Windows edition
	F     *Facts
	Log   string // OpenCore's own log, if one was found
	Found []Finding
	Tried []string // what the app already tried by itself
}

var (
	uuidRe = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	macRe  = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`)
)

// scrub removes numbers that identify this one machine.
func scrub(text string, cfg dict) string {
	if cfg != nil {
		g := sub(cfg, "PlatformInfo", "Generic")
		for _, k := range []string{"SystemSerialNumber", "MLB", "SystemUUID"} {
			if v := str(g, k); len(v) > 4 {
				text = strings.ReplaceAll(text, v, "[removed]")
			}
		}
	}
	return macRe.ReplaceAllString(uuidRe.ReplaceAllString(text, "[id]"), "[address]")
}

// tail returns the last lines of a log, cut to a sensible size.
func tail(s string, lines, size int) string {
	l := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	if len(l) > lines {
		l = l[len(l)-lines:]
	}
	s = strings.Join(l, "\n")
	if len(s) > size {
		s = s[len(s)-size:]
	}
	for !utf8.ValidString(s) && s != "" {
		s = strings.ToValidUTF8(s, "?")
	}
	return s
}

// ocLog reads the newest OpenCore log at the root of a drive.
func ocLog(root string) string {
	l, _ := filepath.Glob(filepath.Join(root, "opencore-*.txt"))
	if len(l) == 0 {
		return ""
	}
	sort.Strings(l) // the date is in the name
	b, _ := os.ReadFile(l[len(l)-1])
	return strings.ReplaceAll(string(b), "\x00", "")
}

func (s *Stage) kextVersion(bundle string) string {
	p, err := readPlist(filepath.Join(s.Dir, "Kexts", bundle, "Contents/Info.plist"))
	if err != nil {
		return "?"
	}
	if v := str(p, "CFBundleShortVersionString"); v != "" {
		return v
	}
	return str(p, "CFBundleVersion")
}

func aiPrompt(in aiInput) string {
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	list := func(title string, items []string) {
		if len(items) > 0 {
			w("\n## %s", title)
			for _, x := range items {
				w("- %s", x)
			}
		}
	}
	stage := ""
	for _, s := range aiStages {
		if s.ID == in.Stage {
			stage = s.T.En
		}
	}
	lang := in.Lang
	if lang == "" {
		lang = "English"
	}
	w("You are my Hackintosh assistant. I am installing or running macOS on a PC with OpenCore, using an app called HackFix %s that built my EFI folder. Below is everything about my machine and everything the app added, so continue from here as if you had built it yourself.", appVersion)
	w("\nHow to help me:")
	w("- Answer in %s, in short numbered steps. I am not an expert.", lang)
	w("- Start with the most likely cause for this exact hardware. If you need more, ask me for one thing at a time, such as a photo of the last lines on the screen.")
	w("- Never suggest a step that erases a disk, a partition or Windows without telling me so clearly first.")
	w("- Do not ask for or generate serial numbers.")
	w("- When a change to my EFI is needed, end your answer with one block in the format described at the bottom. I paste it into HackFix, which shows me the changes, makes a backup and applies them.")
	w("\n# My problem")
	w("Stage: %s", stage)
	if t := strings.TrimSpace(in.Text); t != "" {
		w("What happens, in my words:\n%s", t)
	}

	w("\n# My machine")
	if p := in.PC; p != nil {
		kind := "desktop"
		if p.Laptop {
			kind = "laptop"
		}
		c, _, _ := p.chip()
		w("%s (%s), board %s, BIOS %s", p.name(), kind, p.Board, p.BIOS)
		w("CPU: %s (%s, family %d model %d stepping %d, %d cores, AVX2 %t)", p.CPU, c.Name, p.Family, p.Model, p.Stepping, p.Cores, p.AVX2)
		w("Memory: %d GB. Windows: %s, UEFI %t, Secure Boot %s, BitLocker %s, Fast Startup %s", p.RAM, p.Windows, p.UEFI, tri(p.SecureBoot), tri(p.BitLocker), tri(p.FastStart))
		for _, d := range p.Disks {
			w("Disk %d: %s, %s, %d GB, GPT %t, EFI partition %d MB, holds Windows %t", d.Number, d.Name, d.Bus, d.GB, d.GPT, d.ESP, d.Windows)
		}
	} else if f := in.F; f != nil {
		w("%s, running macOS %s (%s) as %s, OpenCore %s", f.Machine, f.MacOS, f.Build, f.Model, f.OpenCore)
		w("CPU: %s, laptop %t, AVX2 %t", f.CPU, f.Laptop, f.AVX2)
	}
	if f := in.F; f != nil {
		var dev []string
		for _, p := range f.PCI {
			switch p.Class >> 16 {
			case 1, 2, 3, 4, 0x0c, 0x0d, 0xff:
				dev = append(dev, strings.TrimSpace(fmt.Sprintf("%s class %06x %s %s", p.ID(), p.Class, p.Name, p.Path)))
			}
		}
		for _, u := range f.USB {
			dev = append(dev, fmt.Sprintf("USB %04x:%04x %s", u.Vendor, u.Product, u.Name))
		}
		for _, c := range f.Codecs {
			dev = append(dev, fmt.Sprintf("Audio codec %08x", c))
		}
		list("Devices", dev)
		var pn []string
		for _, p := range f.Panics {
			pn = append(pn, strings.TrimSpace(p.Cause+" "+p.Kext))
		}
		list("Recent kernel panics", pn)
	}
	var fd []string
	for _, x := range in.Found {
		if x.Level == "bad" || x.Level == "warn" {
			fd = append(fd, x.Title.En+": "+x.Text.En)
		}
	}
	list("What HackFix noticed", fd)
	list("What HackFix already tried by itself, without success", in.Tried)

	if r := in.Rec; r != nil {
		w("\n# What HackFix built (%s, for macOS %s)", r.Date, r.MacOS)
		for _, a := range r.Added {
			w("- %s", a.En)
		}
		var warn []string
		for _, x := range r.Compat {
			if x.Status == "warn" || x.Status == "bad" || x.Status == "try" {
				warn = append(warn, strings.TrimSpace(x.Area.En+" "+x.Name)+": "+x.Text.En)
			}
		}
		list("Known limits of this hardware", warn)
	}
	if s := in.S; s != nil {
		w("\n# My EFI as it is now")
		w("boot-args: %s", strings.Join(s.bootArgs(), " "))
		w("Mac model: %s", str(sub(s.Cfg, "PlatformInfo", "Generic"), "SystemProductName"))
		var k []string
		for _, e := range s.kexts() {
			if x := str(e, "BundlePath"); !strings.Contains(x, "/") {
				l := x + " " + s.kextVersion(x)
				if !s.active(e) {
					l += " (off for this macOS)"
				}
				k = append(k, l)
			}
		}
		list("Kexts, in order", k)
		var a []string
		for _, e := range entries(sub(s.Cfg, "ACPI"), "Add") {
			if on(e) {
				a = append(a, str(e, "Path"))
			}
		}
		for _, e := range entries(sub(s.Cfg, "ACPI"), "Patch") {
			if on(e) {
				a = append(a, "patch: "+str(e, "Comment"))
			}
		}
		list("ACPI tables and patches", a)
		var q []string
		for _, sec := range []string{"Booter", "Kernel", "UEFI"} {
			m, _ := sub(s.Cfg, sec)["Quirks"].(dict)
			var yes []string
			for n, v := range m {
				if v == true {
					yes = append(yes, n)
				}
			}
			slices.Sort(yes)
			q = append(q, sec+": "+strings.Join(yes, ", "))
		}
		list("Quirks that are on", q)
		var dp []string
		add, _ := sub(s.Cfg, "DeviceProperties")["Add"].(dict)
		for path, v := range add {
			if m, ok := v.(dict); ok {
				for n, x := range m {
					if d, ok := x.([]byte); ok {
						x = fmt.Sprintf("%X", d)
					}
					dp = append(dp, fmt.Sprintf("%s %s = %v", path, n, x))
				}
			}
		}
		slices.Sort(dp)
		list("DeviceProperties", dp)
	}
	if l := tail(in.Log, 45, 5000); l != "" {
		w("\n# End of the OpenCore log\n```\n%s\n```", l)
	}
	if s := in.S; s != nil {
		w("\n# The change block")
		w("Use only the lines you need, exactly in this form:")
		w("```\nHACKFIX\nfix: name-of-a-fix\noption: name=value\narg+: boot-argument\narg-: boot-argument\nquirk: Section.Name=on\nEND\n```")
		var fx []string
		for id, f := range fixes {
			if f.EFI != nil {
				fx = append(fx, id+": "+f.Title.En)
			}
		}
		slices.Sort(fx)
		list("Fixes you can name", fx)
		var op []string
		for _, o := range s.optionViews() {
			if strings.HasPrefix(o.ID, "q-") || o.ID == "args" {
				continue
			}
			l := fmt.Sprintf("%s (now %s): %s", o.ID, o.Value, o.Title.En)
			if o.Kind == "bool" {
				l += "; on, off"
			} else if len(o.Choices) > 0 {
				var v []string
				for _, c := range o.Choices {
					v = append(v, c.V)
				}
				l += "; " + strings.Join(v, ", ")
			}
			op = append(op, l)
		}
		list("Options you can set", op)
	}
	var cfg dict
	if in.S != nil {
		cfg = in.S.Cfg
	}
	return scrub(b.String(), cfg)
}

func tri(n int) string {
	switch n {
	case 0:
		return "off"
	case 1:
		return "on"
	}
	return "unknown"
}

// readAnswer turns an AI's change block into fixes and options. Anything it
// does not recognise is reported and left out.
func (s *Stage) readAnswer(text string) (ids []string, opts map[string]string, notes []T, err error) {
	opts = map[string]string{}
	body, inside := []string{}, false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "`"))
		switch {
		case l == "HACKFIX":
			body, inside = nil, true // the last block wins
		case l == "END":
			inside = false
		case inside && l != "":
			body = append(body, l)
		}
	}
	if len(body) == 0 {
		return nil, nil, nil, tErr{"مالقيتش تعديلات في الرد ده. لازم يكون فيه جزء بيبدأ بكلمة HACKFIX وآخره END. اطلب منه يكتبه.",
			"There are no changes in this answer. It needs a part that starts with HACKFIX and ends with END; ask the AI to write it."}
	}
	skip := func(l string) {
		notes = append(notes, T{"سطر مش معروف واتساب: " + l, "Line not recognised and left out: " + l})
	}
	args := s.option("args")
	if a, ok := opts["args"]; ok {
		args = a
	}
	extra := strings.Fields(args)
	setOpt := func(l, id, v string) {
		o := option(id)
		if o == nil || o.show != nil && !o.show(s) {
			skip(l)
			return
		}
		switch {
		case o.Kind == "bool":
			v = map[string]string{"on": "on", "true": "on", "yes": "on", "off": "off", "false": "off", "no": "off"}[strings.ToLower(v)]
			if v == "" {
				skip(l)
				return
			}
		case o.Kind == "choice" && !slices.ContainsFunc(o.list(s), func(c Choice) bool { return c.V == v }):
			skip(l)
			return
		}
		opts[id] = v
	}
	for _, l := range body {
		key, val, ok := strings.Cut(l, ":")
		val = strings.TrimSpace(val)
		if !ok || val == "" {
			skip(l)
			continue
		}
		switch strings.TrimSpace(key) {
		case "fix":
			if f, ok := fixes[val]; ok && f.EFI != nil {
				if !slices.Contains(ids, val) {
					ids = append(ids, val)
				}
			} else {
				skip(l)
			}
		case "option":
			id, v, _ := strings.Cut(val, "=")
			if id == "args" {
				skip(l)
				continue
			}
			setOpt(l, strings.TrimSpace(id), strings.TrimSpace(v))
		case "quirk":
			n, v, _ := strings.Cut(val, "=")
			setOpt(l, "q-"+strings.Replace(strings.TrimSpace(n), ".", "-", 1), strings.TrimSpace(v))
		case "arg+", "arg-":
			on := strings.TrimSpace(key) == "arg+"
			for _, a := range strings.Fields(val) {
				name, v, _ := strings.Cut(a, "=")
				switch {
				case name == "-v" || name == "debug" || name == "keepsyms":
					setOpt(l, "verbose", onOff(on))
				case name == "-wegnoegpu":
					setOpt(l, "no-dgpu", onOff(on))
				case name == "-wex-tgl-edp-keep":
					setOpt(l, "xe-edp", onOff(on))
				case name == "alcid" && on:
					setOpt(l, "audio", v)
				case !argRe.MatchString(a) || ownArgs(a):
					skip(l)
				default:
					extra = slices.DeleteFunc(extra, func(x string) bool { n, _, _ := strings.Cut(x, "="); return n == name })
					if on {
						extra = append(extra, a)
					}
				}
			}
		default:
			skip(l)
		}
	}
	if v := strings.Join(extra, " "); v != args {
		opts["args"] = v
	}
	if len(ids) == 0 && len(opts) == 0 {
		return nil, nil, nil, tErr{"الرد فيه جزء HACKFIX بس مفيش فيه تعديل معروف.", "The answer has a HACKFIX part, but no change in it is recognised."}
	}
	return
}
