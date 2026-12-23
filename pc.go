package main

import (
	"fmt"
	"slices"
	"strings"
)

// PC is what the Windows edition learns about the machine it runs on.
type PC struct {
	CPU                     string
	AMD                     bool
	Family, Model, Stepping int
	Cores, Threads          int
	AVX2                    bool
	Maker, Product          string
	Board, BIOS             string
	Laptop                  bool
	RAM                     int // GB
	ScreenW                 int
	PCI                     []PCI
	USB                     []USB
	Codecs                  []uint32
	HIDs                    []string // ACPI hardware and compatible IDs
	Tables                  [][]byte // DSDT first
	Windows                 string
	Lang                    string // of Windows, such as ar-EG
	UEFI                    bool
	SecureBoot, FastStart   int // -1 unknown, 0 off, 1 on
	BitLocker               int // of C:, the same
	Disks                   []Disk
	Notes                   []string // what could not be read
}

// Disk is one physical disk as Windows lists it.
type Disk struct {
	Number  int    `json:"number"`
	Name    string `json:"name"`
	Bus     string `json:"bus"` // NVMe, SATA, RAID, USB...
	GB      int    `json:"gb"`
	GPT     bool   `json:"gpt"`
	ESP     int    `json:"esp"`     // MB, 0 when there is none
	ESPs    int    `json:"esps"`    // how many EFI partitions
	Free    int    `json:"free"`    // largest unallocated space, GB
	Windows bool   `json:"windows"` // holds the running Windows
	WinFree int    `json:"winFree"` // free space inside the Windows partition, GB
	Mac     bool   `json:"mac"`     // holds a macOS partition
}

// macVer is one macOS version the builder can prepare for.
type macVer struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Major, Darwin int
	Board, MLB    string // what Apple's recovery server is asked for
	Latest        bool
}

const noMLB = "00000000000000000"

// Newest first. The board IDs are the ones OpenCore's macrecovery lists.
var versions = []macVer{
	{"26", "Tahoe", 26, 25, "Mac-CFF7D910A743CAAF", noMLB, true},
	{"15", "Sequoia", 15, 24, "Mac-7BA5B2D9E42DDD94", noMLB, false},
	{"14", "Sonoma", 14, 23, "Mac-827FAC58A8FDFA22", noMLB, false},
	{"13", "Ventura", 13, 22, "Mac-B4831CEBD52A0C4C", noMLB, false},
	{"12", "Monterey", 12, 21, "Mac-E43C1C25D4880AD6", noMLB, false},
	{"11", "Big Sur", 11, 20, "Mac-2BD1B31983FE1663", noMLB, false},
	{"10.15", "Catalina", 10, 19, "Mac-00BE6ED71E35EB86", noMLB, false},
	{"10.14", "Mojave", 10, 18, "Mac-7BA5B2DFE22DDD8C", "00000000000KXPG00", false},
	{"10.13", "High Sierra", 10, 17, "Mac-7BA5B2D9E42DDD94", "00000000000J80300", false},
}

func version(id string) (macVer, bool) {
	for _, v := range versions {
		if v.ID == id {
			return v, true
		}
	}
	return macVer{}, false
}

func darwinName(d int) string {
	for _, v := range versions {
		if v.Darwin == d {
			return "macOS " + v.ID
		}
	}
	return "macOS"
}

// chip describes a processor family as far as OpenCore's settings go.
type chip struct {
	Key         string
	Name        string
	First, Last int // Darwin; Last 0 means macOS never supported it here
	Spoof       bool
}

var chips = map[string]chip{
	"sandy":     {"sandy", "Sandy Bridge", 17, 21, false},
	"ivy":       {"ivy", "Ivy Bridge", 17, 21, false},
	"haswell":   {"haswell", "Haswell", 17, 25, false},
	"broadwell": {"broadwell", "Broadwell", 17, 25, false},
	"skylake":   {"skylake", "Skylake", 17, 25, false},
	"kaby":      {"kaby", "Kaby Lake", 17, 25, false},
	"coffee":    {"coffee", "Coffee Lake", 18, 25, false},
	"coffee+":   {"coffee+", "Coffee/Whiskey/Comet Lake", 18, 25, false},
	"comet-u62": {"comet-u62", "Comet Lake U62", 19, 25, true},
	"comet":     {"comet", "Comet Lake", 19, 25, false},
	"ice":       {"ice", "Ice Lake", 19, 25, false},
	"tiger":     {"tiger", "Tiger Lake", 20, 25, true},
	"rocket":    {"rocket", "Rocket Lake", 19, 25, true},
	"alder":     {"alder", "Alder/Raptor Lake", 19, 25, true},
	"fx":        {"fx", "AMD FX / A-series", 17, 21, false},
	"zen":       {"zen", "AMD Ryzen", 17, 25, false},
}

// chip sorts the processor. ok is false when the builder has no recipe for
// it, and why explains that.
func (p *PC) chip() (c chip, ok bool, why T) {
	no := func(name, ar, en string) (chip, bool, T) { return chip{Name: name}, false, T{ar, en} }
	// It can be done, but not by this app.
	hand := func(name, ar, en string) (chip, bool, T) {
		return chip{Key: "hand", Name: name}, false, T{ar, en}
	}
	pick := func(k string) (chip, bool, T) { return chips[k], true, T{} }
	if up := strings.ToUpper(p.CPU); strings.Contains(up, "SNAPDRAGON") || strings.Contains(up, "QUALCOMM") || strings.Contains(up, "MICROSOFT SQ") {
		return no("ARM", "ده معالج ARM (Snapdragon). ماك بيشتغل على معالجات Intel و AMD، أو على معالجات Apple نفسها بس.", "This is an ARM processor (Snapdragon). macOS runs only on Intel and AMD processors, or on Apple's own.")
	}
	if p.AMD {
		switch {
		case strings.Contains(p.CPU, "Threadripper"):
			return hand("Threadripper", "لوحات Threadripper محتاجة ضبط يدوي لخريطة الذاكرة (MMIO) من الدليل.", "Threadripper boards need a memory (MMIO) map made by hand from the guide.")
		case p.Family == 0x15 || p.Family == 0x16:
			return pick("fx")
		case p.Family == 0x17 || p.Family == 0x19 || p.Family == 0x1a:
			return pick("zen")
		}
		return no("AMD", "المعالج ده أقدم من اللي باتشات AMD بتدعمه.", "This processor is older than the AMD patches support.")
	}
	if p.Family != 6 {
		return no("Intel", "المعالج ده مش مدعوم.", "This processor is not supported.")
	}
	ten := strings.Contains(p.CPU, "-10")
	switch p.Model {
	case 0x2a:
		return pick("sandy")
	case 0x3a:
		return pick("ivy")
	case 0x3c, 0x45, 0x46:
		return pick("haswell")
	case 0x3d, 0x47:
		return pick("broadwell")
	case 0x4e, 0x5e:
		return pick("skylake")
	case 0x8e:
		switch {
		case ten || p.Stepping >= 0xb:
			return pick("coffee+")
		case slices.ContainsFunc(p.PCI, func(g PCI) bool { return g.Vendor == 0x8086 && isID(g.Device, "3EA5 3EA6 3EA8") }):
			return pick("coffee")
		}
		return pick("kaby")
	case 0x9e:
		switch {
		case p.Stepping <= 9:
			return pick("kaby")
		case p.Laptop && p.Stepping >= 0xd:
			return pick("coffee+")
		}
		return pick("coffee")
	case 0xa5:
		if p.Laptop {
			return pick("coffee+")
		}
		return pick("comet")
	case 0xa6:
		return pick("comet-u62")
	case 0x7d, 0x7e:
		return pick("ice")
	case 0xa7:
		return pick("rocket")
	case 0x97, 0x9a, 0xb7, 0xba, 0xbf, 0xbe:
		return pick("alder")
	case 0x8c, 0x8d:
		return pick("tiger")
	case 0xaa, 0xac, 0xb5, 0xc5, 0xc6:
		if !p.Laptop {
			return hand("Core Ultra", "معالجات Core Ultra المكتبية قامت بماك عند ناس، بس محتاجة كارت شاشة مدعوم زي RX 6600، ولسه مفيش وصفة رسمية يقدر التطبيق يبني عليها.",
				"People have run macOS on desktop Core Ultra processors, but they need a supported graphics card such as an RX 6600, and there is no established recipe for this app to build from.")
		}
		return chip{Key: "wait", Name: "Core Ultra"}, false, T{"معالجات Core Ultra قامت بماك عند ناس قليلة، ولسه مفيش طريقة مجربة كفاية.", "A few people have started macOS on Core Ultra processors, but no method is proven enough yet."}
	case 0xbd, 0xcc:
		return no("Core Ultra", "معالجات Core Ultra الجديدة (Lunar Lake و Panther Lake) كارت الشاشة اللي فيها مالوش أي تعريف لماك، ولا حتى تحت التجربة.",
			"The newest Core Ultra processors (Lunar Lake and Panther Lake) have graphics with no macOS driver at all, not even one in testing.")
	case 0x2d, 0x3e, 0x3f, 0x4f, 0x55, 0x56:
		return hand("Intel HEDT/Xeon", "معالجات محطات العمل والسيرفر (X79/X99/X299) محتاجة خطوات زيادة من الدليل.", "Workstation and server processors (X79/X99/X299) need extra steps from the guide.")
	case 0x0f, 0x17, 0x1a, 0x1d, 0x1e, 0x1f, 0x25, 0x2c, 0x2e, 0x2f:
		return hand("Intel Core (1st gen or older)", "المعالج ده قديم وغالبًا جهازه من غير UEFI، والتطبيق بيبني لأجهزة UEFI بس.", "This processor is old and its machines usually lack UEFI, which this builder needs.")
	}
	return no("Intel", "المعالج ده مش من الأنواع اللي macOS بيشتغل عليها (زي Atom ومعظم Celeron N و Pentium N).", "macOS does not run on this kind of processor (such as Atom and most Celeron N and Pentium N models).")
}

// name is the maker and product without saying the maker twice.
func (p *PC) name() string {
	first, _, _ := strings.Cut(p.Maker, " ")
	if first != "" && strings.HasPrefix(strings.ToLower(p.Product), strings.ToLower(first)) {
		return p.Product
	}
	return strings.TrimSpace(p.Maker + " " + p.Product)
}

func (p *PC) gpus() []PCI { return p.facts(versions[0]).gpus() }

// facts presents the machine to the existing rules and fixes as if macOS v
// were already running on it.
func (p *PC) facts(v macVer) *Facts {
	f := &Facts{MacOS: v.ID, Major: v.Major, Darwin: v.Darwin, CPU: p.CPU, AMD: p.AMD, AVX2: p.AVX2, Cores: p.Cores, Laptop: p.Laptop,
		Machine: p.name(), PCI: p.PCI, USB: p.USB, Codecs: p.Codecs, ScreenW: p.ScreenW,
		ACPI: strings.ToUpper(strings.Join(p.HIDs, "\n")), XCPM: -1, FreeGB: -1, PM: map[string]string{}, AppleHDA: v.Darwin < 25}
	if v.Major == 10 {
		fmt.Sscanf(v.ID, "10.%d", &f.Minor)
	}
	if len(p.Tables) > 0 {
		f.DSDT = p.Tables[0]
	}
	return f
}

// Part is one line of the compatibility report.
type Part struct {
	ID     string `json:"id"`
	Area   T      `json:"area"`
	Name   string `json:"name"`
	Status string `json:"status"` // ok, fix (the builder handles it), try (through an outside project), warn, bad
	Text   T      `json:"text"`
	Link   string `json:"link,omitempty"`
	Steps  []Step `json:"steps,omitempty"`
}

var (
	aCPU     = T{"المعالج", "Processor"}
	aWifi    = T{"الواي فاي", "Wi-Fi"}
	aBT      = T{"البلوتوث", "Bluetooth"}
	aEth     = T{"نت الكابل", "Ethernet"}
	aPad     = T{"الكيبورد والتاتش", "Keyboard and touchpad"}
	aStorage = T{"الهارد", "Storage"}
	aFinger  = T{"البصمة", "Fingerprint"}
)

const (
	installGuide = "https://dortania.github.io/OpenCore-Install-Guide/"
	limitsGuide  = installGuide + "macos-limits.html"
)

// gpuFirst is the first Darwin with a driver for a supported card.
func gpuFirst(g PCI) int {
	d := g.Device
	switch {
	case g.Vendor == 0x8086:
		switch gen, _, _ := intelGPU(d); {
		case gen == "Ice Lake", d>>8 == 0x9b:
			return 19
		case gen == "Coffee Lake":
			return 18
		}
	case g.Vendor == 0x1002:
		switch {
		case d >= 0x73A0 && d <= 0x73BF:
			return 20
		case d >= 0x73D0 && d <= 0x73FF:
			return 21
		case d >= 0x7310 && d <= 0x7360:
			return 19
		case d >= 0x66A0 && d <= 0x66AF:
			return 18
		}
	}
	return 17
}

// drives tells whether macOS with this Darwin can use the card.
func drives(g PCI, darwin int) bool { return usable(g, darwin) && darwin >= gpuFirst(g) }

func (p *PC) screens(f *Facts) (work, dead []PCI) { return f.screens() }

// Disks known to crash macOS whatever is done about them.
func badDisk(name string) bool {
	n := strings.ToUpper(name)
	for _, x := range []string{"PM981", "PM991", "PM9B1", "MZVLB", "MZVLQ", "MZALQ", "MZVL4", "2200S", "2200V", "MTFDHBA256TCK", "MTFDHBA512TCK", "MTFDHBA1T0TCK", "600P", "SSDPEKKW", "OPTANE", "BC711"} {
		if strings.Contains(n, x) {
			return true
		}
	}
	return false
}

// evaluate says what would and would not work with one macOS version. Blocked
// means there is no point in trying.
func (p *PC) evaluate(v macVer) (parts []Part, blocked bool) {
	f := p.facts(v)
	add := func(id string, area T, name, status, ar, en string, link ...string) {
		x := Part{ID: id, Area: area, Name: name, Status: status, Text: T{ar, en}}
		if len(link) > 0 {
			x.Link = link[0]
		}
		if status == "bad" {
			blocked = true
		}
		parts = append(parts, x)
	}
	// Processor
	c, ok, why := p.chip()
	switch {
	case !ok:
		add("cpu", aCPU, p.CPU, "bad", why.Ar, why.En, installGuide)
	case v.Darwin < c.First:
		add("cpu", aCPU, p.CPU, "bad", c.Name+" محتاج "+darwinName(c.First)+" أو أحدث.", c.Name+" needs "+darwinName(c.First)+" or later.", limitsGuide)
	case v.Darwin >= 22 && !p.AVX2:
		add("cpu", aCPU, p.CPU, "bad", "macOS 13 والأحدث محتاجين AVX2، وده مش موجود في المعالج. آخر نسخة مناسبة macOS 12.",
			"macOS 13 and later need AVX2, which this processor lacks. macOS 12 is the last that suits it.", limitsGuide)
	case p.AMD:
		add("cpu", aCPU, p.CPU, "fix", "بيشتغل بباتشات AMD، والتطبيق بيضيفها. Docker والآلات الوهمية وبعض برامج Adobe مش هيشتغلوا.",
			"Runs with the AMD patches, which are added for you. Docker, virtual machines and some Adobe apps will not work.")
	case c.Spoof:
		add("cpu", aCPU, p.CPU, "fix", "Apple ماستخدمتش المعالج ده، فالتطبيق بيعرّفه لماك على إنه أقرب نوع مدعوم.",
			"Apple never used this processor, so it is presented to macOS as the closest supported one.")
	default:
		add("cpu", aCPU, p.CPU, "ok", "مدعوم.", "Supported.")
	}

	// Graphics
	work, dead := p.screens(f)
	tg, tr := f.trial()
	if tr != nil {
		add("gpu", aGPU, tg.Name, "try", tr.State.Ar, tr.State.En, tr.Link)
		dead = slices.DeleteFunc(dead, func(g PCI) bool { return g == tg })
	} else if len(work) == 0 {
		ar, en, link := "مفيش كارت شاشة ليه تعريف في النسخة دي.", "No graphics card here has a driver in this version.", gpuGuide
		name, own := "", f.builtin()
		for _, g := range dead {
			if name = g.Name; own != nil && g == *own {
				break
			}
		}
		for _, g := range dead {
			if r := routeFor(g); r != nil && (!p.Laptop || own == nil || g == *own) {
				ar = "كارتك بيشتغل بمشروع " + r.Name + " التجريبي، وده بيدعم من " + darwinName(r.First) + " لـ " + darwinName(r.Last) + " بس."
				en = "Your card runs through the experimental " + r.Name + " project, which only covers " + darwinName(r.First) + " to " + darwinName(r.Last) + "."
				name, link = g.Name, r.Link
				break
			}
		}
		if !p.Laptop {
			ar, en = ar+" كارت زي RX 580 أو RX 6600 بيحل الموضوع.", en+" A card such as an RX 580 or RX 6600 solves it."
		}
		add("gpu", aGPU, name, "bad", ar, en, link)
	}
	for _, g := range work {
		switch k, _, _ := gpuKind(g); {
		case k == "spoof" && g.Path == "":
			add("gpu", aGPU, g.Name, "warn", "الكارت محتاج يتعرّف برقم تاني، ومكانه على اللوحة مش معروف.", "The card needs another ID, and its position on the board is unknown.", gpuGuide)
		case k == "spoof":
			add("gpu", aGPU, g.Name, "fix", "هيتعرّف لماك برقم كارت مدعوم من نفس العيلة.", "It will be presented under the ID of a supported card of the same family.")
		case g.Vendor == 0x8086 && v.Darwin >= 22 && isID(g.Device, intelGens[4].IDs):
			add("gpu", aGPU, g.Name, "fix", "Apple شالت تعريفه من macOS 13، وهيشتغل بتعريف Kaby Lake. مجرّب كتير بس أي تحديث كبير ممكن يوقفه.",
				"Apple dropped its driver in macOS 13; it runs on the Kaby Lake one. Widely used, but a major update could break it.")
		case g.Vendor == 0x8086:
			add("gpu", aGPU, g.Name, "fix", "مدعوم بتسريع كامل، والتطبيق بيكتب إعداداته.", "Supported with full acceleration; its settings are written for you.")
		case navi(g):
			add("gpu", aGPU, g.Name, "fix", "مدعوم. التطبيق بيضيف إعداد منع الشاشة السودا.", "Supported. The setting that prevents a black screen is added.")
		default:
			add("gpu", aGPU, g.Name, "ok", "مدعوم من Apple على طول.", "Supported by Apple out of the box.")
		}
	}
	if len(work) > 0 || tr != nil {
		for _, g := range dead {
			ar, en := "مالوش تعريف في النسخة دي. وصّل الشاشة بالكارت التاني، ولو الإقلاع وقف عنده اقفله من الـ BIOS.",
				"It has no driver in this version. Connect the monitor to the other card, and if boot stops at it, disable it in the BIOS."
			if p.hideCards(f) {
				ar, en = "مش هيشتغل في النسخة دي، فهيتقفل في ماك بس. الويندوز مش هيتأثر.", "It will not work in this version, so it is switched off in macOS only. Windows is not affected."
			}
			if tr != nil && p.Laptop {
				ar, en = "مش هيشتغل في ماك، وهيفضل بيسحب بطارية. لو الـ BIOS فيه اختيار يقفله (iGPU only أو UMA)، استخدمه وقت ماك.",
					"It will not work in macOS and will keep using battery. If the BIOS can switch it off (iGPU only or UMA), do so while using macOS."
			}
			if p.Laptop {
				ar += " لو مخرج HDMI طالع منه مش هيشتغل في ماك."
				en += " An HDMI port wired to it will not work in macOS."
			}
			add("dgpu", aGPU, g.Name, "warn", ar, en)
		}
	}

	// Sound
	var names []string
	known := false
	for _, id := range p.Codecs {
		for _, c := range codecs {
			if c.ID == id {
				names, known = append(names, c.Vendor+" "+c.Name), true
			}
		}
	}
	name := strings.Join(names, ", ")
	switch {
	case len(p.Codecs) == 0:
		add("audio", aAudio, "", "warn", "مالقيتش كارت صوت من النوع المعروف. سماعة USB أو بلوتوث أو صوت الشاشة بيشتغلوا.", "No familiar audio codec was found. USB, Bluetooth and monitor audio do work.")
	case !known:
		add("audio", aAudio, fmt.Sprintf("%08x", p.Codecs[0]), "warn", "كارت الصوت ده مش في قايمة AppleALC. سماعة USB أو بلوتوث بتشتغل.", "AppleALC does not list this codec. USB and Bluetooth audio do work.")
	case v.Darwin >= 25:
		add("audio", aAudio, name, "warn", "Apple شالت تعريف الصوت من macOS 26. التطبيق بيضيف SimpleHDA، ومشروعه لسه جديد وممكن مايشتغلش على كل الأجهزة.",
			"Apple removed the audio driver from macOS 26. SimpleHDA is added to bring it back; it is young and may not work everywhere.", "https://github.com/laobamac/SimpleHDA")
	default:
		add("audio", aAudio, name, "fix", "بيشتغل بـ AppleALC. ممكن تحتاج تجرّب أكتر من رقم layout لحد ما تلاقي المناسب.", "Works through AppleALC. You may need to try more than one layout number.")
	}

	// Network
	wifi := false
	for _, w := range f.pci(0x0280) {
		wifi = true
		switch {
		case w.Vendor == 0x8086 && v.Darwin >= 25:
			add("wifi", aWifi, w.Name, "warn", "بيشتغل بـ itlwm مع برنامج HeliPort، والنتيجة على macOS 26 بتختلف من جهاز للتاني. AirDrop مش هيشتغل.",
				"Works through itlwm and the HeliPort app; results on macOS 26 vary. AirDrop will not work.", "https://github.com/OpenIntelWireless/HeliPort/releases")
		case w.Vendor == 0x8086:
			add("wifi", aWifi, w.Name, "fix", "بيشتغل بـ itlwm، وبتختار الشبكة من برنامج HeliPort. AirDrop مش هيشتغل.",
				"Works through itlwm; you pick networks in the HeliPort app. AirDrop will not work.", "https://github.com/OpenIntelWireless/HeliPort/releases")
		case w.Vendor == 0x14e4 && isID(w.Device, "4331 4353 4357 43A0 43A3 43B1 43B2 43BA"):
			if v.Darwin >= 23 {
				add("wifi", aWifi, w.Name, "warn", "Apple شالته من macOS 14. التطبيق بيضيف SimpleBCM، ولسه مشروع جديد.", "Apple dropped it in macOS 14. SimpleBCM is added; it is a young project.", "https://github.com/laobamac/SimpleBCM")
			} else {
				add("wifi", aWifi, w.Name, "fix", "مدعوم، ومعاه AirDrop غالبًا.", "Supported, usually with AirDrop.")
			}
		default:
			ar, en, link := "الكارت ده مالوش تعريف مستقر لماك. الحل كارت Intel، أو كابل، أو نت الموبايل بـ USB.", "This card has no stable macOS driver. Swap in an Intel card, or use a cable or USB tethering.", wifiGuide
			add("wifi", aWifi, w.Name, "warn", ar, en, link)
		}
	}
	eth := false
	for _, e := range f.pci(0x0200) {
		switch k := ethKext(e); {
		case k != "":
			eth = true
			add("ethernet", aEth, e.Name, "fix", "التطبيق بيضيف "+k+".", k+" is added.")
		case e.Vendor == 0x1d6a:
			eth = true
			add("ethernet", aEth, e.Name, "fix", "بيشتغل بتعريف Apple، ولازم VT-d مفتوح في الـ BIOS.", "Uses Apple's own driver; VT-d must be on in the BIOS.")
		default:
			add("ethernet", aEth, e.Name, "warn", "كارت الشبكة ده مش معروف للتطبيق.", "HackFix does not know this network card.", kextGuide)
		}
	}
	if !eth && !wifi {
		add("net", aNet, "", "warn", "التسطيب محتاج نت. جهّز محوّل USB لنت الكابل أو نت الموبايل بـ USB.", "Installing needs a connection. Have a USB Ethernet adapter or USB tethering ready.")
	} else if !eth {
		add("net", aNet, "", "warn", "الواي فاي مش هيشتغل وقت التسطيب، والتسطيب محتاج نت. جهّز محوّل USB لنت الكابل، أو آيفون مشارك النت بكابل USB.",
			"Wi-Fi does not work while installing, and installing needs a connection. Have a USB Ethernet adapter ready, or an iPhone sharing its connection over USB.")
	}
	switch btFix(f) {
	case "bt-intel":
		add("bt", aBT, "Intel", "fix", "التطبيق بيضيف تعريفه.", "Its firmware kexts are added.")
	case "bt-broadcom":
		add("bt", aBT, "Broadcom", "fix", "التطبيق بيضيف BrcmPatchRAM.", "BrcmPatchRAM is added.")
	}

	// Input
	if p.Laptop {
		if fix, kind := padFix(f); fix != "" {
			add("input", aPad, kind, "fix", "الكيبورد بـ VoodooPS2 والتاتش باد بـ VoodooI2C. خلي ماوس USB جنبك أول مرة لحد ما تتأكد.",
				"The keyboard uses VoodooPS2 and the touchpad VoodooI2C. Keep a USB mouse at hand the first time.")
		} else {
			add("input", aPad, "PS/2", "fix", "بـ VoodooPS2. خلي ماوس وكيبورد USB جنبك أول مرة لحد ما تتأكد.", "Through VoodooPS2. Keep a USB mouse and keyboard at hand the first time.")
		}
	}
	for _, u := range p.USB {
		if fingerprint(u) {
			add("finger", aFinger, u.Name, "warn", "قارئ البصمة مش بيشتغل في ماك.", "The fingerprint reader does not work in macOS.")
			break
		}
	}

	// Storage
	for _, d := range p.Disks {
		if badDisk(d.Name) {
			add("disk", aStorage, d.Name, "warn", "الهارد ده معروف إنه بيسبب انهيار ماك. سطّب على هارد تاني أو غيّره.", "This drive is known to crash macOS. Install on another drive, or replace it.",
				"https://dortania.github.io/Anti-Hackintosh-Buyers-Guide/Storage.html")
		}
	}
	if p.raid() {
		add("disk", aStorage, "RAID / VMD", "warn", "ماك مش بيشوف الهارد في الوضع ده. لازم يتغيّر لـ AHCI من الـ BIOS، وخطوة تجهيز الويندوز للتغيير موجودة في الدليل هنا.",
			"macOS cannot see disks in this mode. It has to be switched to AHCI in the BIOS; the guide here shows how to prepare Windows first.")
	}
	// Parts that got a driver after this version of the app was made.
	for _, x := range f.solved() {
		parts = slices.DeleteFunc(parts, func(y Part) bool { return y.Status == "warn" && y.Name == x.Name })
		add("new", x.R.Area, x.Name, "try", x.R.State.Ar, x.R.State.En, x.R.Link)
	}
	return parts, blocked
}

func (p *PC) raid() bool {
	return slices.ContainsFunc(p.PCI, func(x PCI) bool { return x.Class>>8 == 0x0104 })
}

// recommend picks the version that suits this machine best, and says why.
func (p *PC) recommend() (id string, why T) {
	var okay, tries []string
	score := map[string]int{}
	for _, v := range versions {
		parts, blocked := p.evaluate(v)
		if blocked {
			continue
		}
		if slices.ContainsFunc(parts, func(x Part) bool { return x.Status == "try" }) {
			tries = append(tries, v.ID)
		} else {
			okay = append(okay, v.ID)
		}
		for _, x := range parts {
			if x.Status == "warn" && (x.ID == "audio" || x.ID == "wifi" || x.ID == "bt") {
				score[v.ID]--
			}
		}
	}
	if len(okay) == 0 {
		okay = tries
	}
	if len(okay) == 0 {
		return "", T{"مفيش نسخة ماك تنفع على الجهاز ده بحالته دي.", "No macOS version suits this machine as it is."}
	}
	id = okay[0]
	if id == "26" && slices.Contains(okay, "15") && score["15"] > score["26"] {
		return "15", T{"أكتر نسخة كل حاجة بتشتغل عليها في جهازك، ولسه حديثة. macOS 26 أحدث، بس Apple شالت منه تعريف الصوت، وبيرجع بإضافة لسه جديدة.",
			"It is the version on which most of your hardware works, and it is still recent. macOS 26 is newer, but Apple removed its audio driver, and only a young add-on brings it back."}
	}
	switch {
	case len(okay) == 1 && len(tries) == 1:
		why = T{"دي النسخة الوحيدة اللي تعريف الكارت بيدعمها.", "It is the only version the graphics driver supports."}
	case id == "26":
		why = T{"أحدث نسخة ماك بتشتغل على معالجات Intel و AMD، وكل حاجة أساسية في جهازك مدعومة عليها.", "The newest macOS that runs on Intel and AMD, and it supports the essential parts of this machine."}
	case !p.AVX2:
		why = T{"آخر نسخة بتشتغل على معالجك، لأن اللي بعدها محتاج AVX2.", "The last version your processor runs, since later ones need AVX2."}
	default:
		why = T{"آخر نسخة فيها تعريف لكارت الشاشة بتاعك.", "The last version with a driver for your graphics."}
	}
	return id, why
}
