package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// machine is a shorthand for the kinds of PCs people bring. ACPI is the
// number of a real firmware dump used by the online test.
type machine struct {
	id, cpu               string
	fam, model, step      int
	cores                 int
	kind                  string // L laptop, D desktop; + for AVX2
	maker, product, board string
	pci                   string // vendor:device:class:slot
	usb, codec, hids      string
	width, acpi           int
	want                  string // recommended version and Mac model, or "none"
}

const lpt = "PNP0C0A PNP0C0D PNP0303 "

var machines = []machine{
	{"zbook", "Intel(R) Core(TM) i7-8850H CPU @ 2.60GHz", 6, 0x9e, 10, 6, "L+", "HP", "HP ZBook 15 G5", "842A", "8086:3e9b:0300:2.0 10de:1cbb:0302:1.0/0.0 8086:a370:0280:14.3 8086:15bb:0200:1f.6 8086:a30e:0601:1f.0 144d:a808:0108:1b.0/0.0", "8087:0aaa", "10ec0285", lpt + "PNP0C50 SYNA3094", 1920, 43, "15 MacBookPro15,1"},
	{"t480s", "Intel(R) Core(TM) i5-8350U CPU @ 1.70GHz", 6, 0x8e, 10, 4, "L+", "LENOVO", "ThinkPad T480s", "20L8", "8086:5917:0300:2.0 8086:24fd:0280:1c.0/0.0 8086:15d7:0200:1f.6 8086:9d4e:0601:1f.0", "8087:0a2b 138a:0097", "10ec0257", lpt, 1920, 52, "15 MacBookPro15,2"},
	{"xps9510", "11th Gen Intel(R) Core(TM) i7-11800H @ 2.30GHz", 6, 0x8d, 1, 8, "L+", "Dell Inc.", "XPS 15 9510", "", "8086:9a60:0300:2.0 10de:25a0:0302:1.0/0.0", "", "10ec0289", lpt, 3456, 90, "15 MacBookPro16,2"},
	{"e5520", "Intel(R) Core(TM) i5-2520M CPU @ 2.50GHz", 6, 0x2a, 7, 2, "L", "Dell Inc.", "Latitude E5520", "", "8086:0126:0300:2.0 14e4:4353:0280:1c.1/0.0 14e4:1691:0200:1c.6/0.0 8086:1c4f:0601:1f.0", "", "111d76e7", lpt, 1366, 88, "10.13 MacBookPro8,1"},
	{"u845w", "Intel(R) Core(TM) i5-3317U CPU @ 1.70GHz", 6, 0x3a, 9, 2, "L", "TOSHIBA", "Satellite U845W", "", "8086:0166:0300:2.0 8086:0887:0280:1c.0/0.0 1969:1090:0200:1c.2/0.0 8086:1e59:0601:1f.0", "8087:07da", "10ec0269", lpt, 1792, 41, "11 MacBookPro11,1"},
	{"l70b", "Intel(R) Core(TM) i7-4720HQ CPU @ 2.60GHz", 6, 0x3c, 3, 4, "L+", "TOSHIBA", "Satellite L70-B", "", "8086:0416:0300:2.0 1002:6660:0380:1c.4/0.0 10ec:b723:0280:1c.1/0.0 10ec:8168:0200:1c.2/0.0 8086:8c49:0601:1f.0", "0bda:b720", "10ec0282", lpt, 1600, 39, "12 MacBookPro11,4"},
	{"g5080", "Intel(R) Core(TM) i5-5200U CPU @ 2.20GHz", 6, 0x3d, 4, 2, "L+", "LENOVO", "80E5", "Lenovo G50-80", "8086:1616:0300:2.0 1002:6660:0380:1c.4/0.0 14e4:43b1:0280:1c.1/0.0 10ec:8168:0200:1c.2/0.0 8086:9cc3:0601:1f.0", "0a5c:21e6", "10ec0233", lpt, 1366, 29, "12 MacBookPro12,1"},
	{"es1", "Intel(R) Core(TM) i3-6006U CPU @ 2.00GHz", 6, 0x4e, 3, 2, "L+", "Acer", "Aspire ES1-572", "", "8086:1916:0300:2.0 168c:0042:0280:1c.5/0.0 10ec:8168:0200:1c.4/0.0 8086:9d48:0601:1f.0", "", "10ec0255", lpt + "PNP0C50 ELAN0501", 1366, 27, "15 MacBookPro15,2"},
	{"i7577", "Intel(R) Core(TM) i7-7700HQ CPU @ 2.80GHz", 6, 0x9e, 9, 4, "L+", "Dell Inc.", "Inspiron 7577", "", "8086:591b:0300:2.0 10de:1c20:0302:1.0/0.0 8086:24fd:0280:1c.5/0.0 10ec:8168:0200:1c.4/0.0 8086:a152:0601:1f.0 126f:2263:0108:1d.0/0.0", "8087:0a2b", "10ec0256", lpt + "PNP0C50", 1920, 67, "15 MacBookPro15,1"},
	{"gp63", "Intel(R) Core(TM) i7-8750H CPU @ 2.20GHz", 6, 0x9e, 10, 6, "L+", "Micro-Star International Co., Ltd.", "GP63 Leopard 8RD", "MS-16P5", "8086:3e9b:0300:2.0 10de:1c8c:0302:1.0/0.0 8086:a370:0280:14.3 1969:e0b1:0200:1d.6/0.0 8086:a30d:0601:1f.0", "8087:0aaa", "10ec1220", lpt, 1920, 73, "15 MacBookPro15,1"},
	{"gaming3", "Intel(R) Core(TM) i5-10300H CPU @ 2.50GHz", 6, 0xa5, 2, 4, "L+", "LENOVO", "81Y4", "IdeaPad Gaming 3 15IMH05", "8086:9bc4:0300:2.0 10de:1f99:0302:1.0/0.0 8086:06f0:0280:14.3 10ec:8168:0200:1d.0/0.0 8086:068d:0601:1f.0 15b7:5009:0108:1d.4/0.0", "8087:0026", "10ec0257", lpt + "PNP0C50", 1920, 19, "15 MacBookPro16,1"},
	{"u62", "Intel(R) Core(TM) i7-10710U CPU @ 1.10GHz", 6, 0xa6, 0, 6, "L+", "Dell Inc.", "XPS 13 7390", "", "8086:9bca:0300:2.0 8086:2723:0280:1d.6/0.0 8086:0284:0601:1f.0 144d:a809:0108:1d.4/0.0", "8087:0029", "10ec0289", lpt + "PNP0C50", 3840, 19, "15 MacBookPro16,3"},
	{"whiskey", "Intel(R) Core(TM) i7-8565U CPU @ 1.80GHz", 6, 0x8e, 11, 4, "L+", "HP", "HP Pavilion 15", "", "8086:3ea0:0300:2.0 10ec:c821:0280:1d.0/0.0 10ec:8168:0200:1d.1/0.0 8086:9d84:0601:1f.0", "0bda:b00a", "10ec0295", lpt + "PNP0C50", 1920, 80, "15 MacBookPro16,3"},
	{"ice", "Intel(R) Core(TM) i7-1065G7 CPU @ 1.30GHz", 6, 0x7e, 5, 4, "L+", "Dell Inc.", "XPS 13 7390 2-in-1", "", "8086:8a52:0300:2.0 8086:34f0:0280:14.3 8086:3482:0601:1f.0", "8087:0026", "10ec0289", lpt + "PNP0C50", 1920, 16, "15 MacBookAir9,1"},
	{"330s", "Intel(R) Core(TM) i5-8250U CPU @ 1.60GHz", 6, 0x8e, 10, 4, "L+", "LENOVO", "81F4", "IdeaPad 330S-14IKB", "8086:5917:0300:2.0 168c:0042:0280:1d.0/0.0 8086:9d4e:0601:1f.0", "0cf3:e500", "10ec0236", lpt + "PNP0C50 ELAN0626", 1366, 80, "15 MacBookPro15,2"},
	{"swift", "AMD Ryzen 5 5500U with Radeon Graphics", 0x17, 0x68, 1, 6, "L+", "Acer", "Swift SF314-43", "", "1002:164c:0300:8.1/0.0 8086:2723:0280:2.2/0.0", "8087:0029", "10ec0256", lpt, 1920, 55, "15 MacBookPro16,2"},
	{"3020m", "Intel(R) Core(TM) i5-4590T CPU @ 2.00GHz", 6, 0x3c, 3, 4, "D+", "Dell Inc.", "OptiPlex 3020M", "0VRWRC", "8086:0412:0300:2.0 10ec:8168:0200:1c.2/0.0 8086:8c5c:0601:1f.0", "", "10ec0255", "PNP0303", 1920, 7, "12 iMac16,2"},
	{"z170", "Intel(R) Core(TM) i7-6700K CPU @ 4.00GHz", 6, 0x5e, 3, 4, "D+", "System manufacturer", "System Product Name", "Z170-A", "8086:1912:0300:2.0 1002:67df:0300:1.0/0.0 8086:15b8:0200:1f.6 8086:a145:0601:1f.0", "", "10ec0892", "", 2560, 74, "15 iMac19,1"},
	{"z270", "Intel(R) Core(TM) i7-7700K CPU @ 4.20GHz", 6, 0x9e, 9, 4, "D+", "ASUS", "All Series", "STRIX Z270E GAMING", "8086:5912:0300:2.0 10de:1b80:0300:1.0/0.0 8086:15b8:0200:1f.6 168c:003e:0280:1c.0/0.0 8086:a2c5:0601:1f.0", "", "10ec1220", "", 2560, 10, "15 iMac19,1"},
	{"z390", "Intel(R) Core(TM) i9-9900K CPU @ 3.60GHz", 6, 0x9e, 12, 8, "D+", "ASUS", "System Product Name", "ROG MAXIMUS XI HERO (WI-FI) Z390", "8086:3e98:0300:2.0 1002:73ff:0300:1.0/0.0/0.0/0.0 8086:15bc:0200:1f.6 8086:a370:0280:14.3 8086:a305:0601:1f.0", "8087:0aaa", "10ec1220", "", 3840, 37, "15 iMac19,1"},
	{"h310", "Intel(R) Core(TM) i3-8100 CPU @ 3.60GHz", 6, 0x9e, 11, 4, "D+", "ASRock", "H310CM-HDV", "H310CM-HDV", "8086:3e91:0300:2.0 10ec:8168:0200:1c.0/0.0 8086:a303:0601:1f.0", "", "10ec0887", "", 1920, 31, "15 iMac19,1"},
	{"h410", "Intel(R) Core(TM) i5-10400 CPU @ 2.90GHz", 6, 0xa5, 3, 6, "D+", "Gigabyte Technology Co., Ltd.", "H410M S2H", "H410M S2H", "8086:9bc8:0300:2.0 10ec:8168:0200:1c.0/0.0 8086:a3da:0601:1f.0", "", "10ec0897", "", 1920, 5, "15 iMac20,1"},
	{"h510", "11th Gen Intel(R) Core(TM) i5-11400F @ 2.60GHz", 6, 0xa7, 1, 6, "D+", "ASRock", "H510M-HDV", "H510M-HDV", "1002:67df:0300:1.0/0.0 10ec:8168:0200:1c.0/0.0 8086:4388:0601:1f.0", "", "10ec0897", "", 1920, 25, "15 MacPro7,1"},
	{"z690", "12th Gen Intel(R) Core(TM) i9-12900K", 6, 0x97, 2, 16, "D+", "ASUS", "ROG", "ROG MAXIMUS Z690 HERO", "8086:4680:0300:2.0 1002:73bf:0300:1.0/0.0/0.0/0.0 8086:15f3:0200:1c.0/0.0 8086:7af0:0280:14.3 8086:7a84:0601:1f.0", "8087:0033", "10ec1220", "", 3840, 64, "15 MacPro7,1"},
	{"z690i", "12th Gen Intel(R) Core(TM) i5-12400", 6, 0x97, 5, 6, "D+", "ASUS", "PRIME", "PRIME B660-PLUS D4", "8086:4692:0300:2.0 10ec:8125:0200:1c.0/0.0", "", "10ec0897", "", 1920, 68, "15 iMac20,1"},
	{"x570", "AMD Ryzen 9 5950X 16-Core Processor", 0x19, 0x21, 0, 16, "D+", "To Be Filled", "X570 Taichi", "X570 Taichi", "1002:73bf:0300:3.1/0.0/0.0/0.0 8086:1539:0200:1.2/0.0/3.0/0.0 8086:2723:0280:1.2/0.0/2.0/0.0 1022:790e:0601:14.3", "8087:0029", "10ec1220", "", 3440, 33, "15 MacPro7,1"},
	{"b550", "AMD Ryzen 5 5600X 6-Core Processor", 0x19, 0x21, 0, 6, "D+", "ASUS", "System Product Name", "TUF GAMING B550M-PLUS", "1002:731f:0300:3.1/0.0/0.0/0.0 10ec:8125:0200:2.1/0.0 1022:790e:0601:14.3 144d:a80a:0108:1.1/0.0", "", "10ec0897", "", 2560, 89, "15 MacPro7,1"},
	{"b650", "AMD Ryzen 5 7600X 6-Core Processor", 0x19, 0x61, 2, 6, "D+", "ASRock", "B650 PG Lightning", "B650 PG Lightning", "1002:164e:0300:8.1/0.0 1002:73ef:0300:1.1/0.0/0.0/0.0 10ec:8125:0200:2.1/0.0 1022:790e:0601:14.3", "", "10ec0897", "", 2560, 63, "15 MacPro7,1"},
	{"b450", "AMD Ryzen 5 2600 Six-Core Processor", 0x17, 0x8, 2, 6, "D+", "Gigabyte", "B450 AORUS ELITE", "B450 AORUS ELITE", "10de:1c03:0300:3.1/0.0 10ec:8168:0200:1.3/0.0 1022:790e:0601:14.3", "", "10ec0892", "", 1920, 9, "10.13 iMacPro1,1"},
	{"fx", "AMD FX(tm)-8350 Eight-Core Processor", 0x15, 0x2, 0, 8, "D", "Gigabyte", "GA-990FXA-UD3", "GA-990FXA-UD3", "1002:67df:0300:2.0/0.0 10ec:8168:0200:9.0/0.0 1002:439d:0601:14.3", "", "10ec0889", "", 1920, 59, "12 MacPro7,1"},
	{"xeon", "Intel(R) Xeon(R) CPU X5650 @ 2.67GHz", 6, 0x2c, 2, 6, "D", "Dell Inc.", "Precision WorkStation T7500", "", "1002:67df:0300:1.0/0.0", "", "", "", 1920, 57, "none"},
	{"n4020", "Intel(R) Celeron(R) N4020 CPU @ 1.10GHz", 6, 0x7a, 8, 2, "L", "HP", "HP Laptop 14", "", "8086:3185:0300:2.0", "", "10ec0236", lpt, 1366, 27, "none"},
	// Graphics that only outside projects drive, or nothing does.
	{"hp440", "11th Gen Intel(R) Core(TM) i5-1135G7 @ 2.40GHz", 6, 0x8c, 1, 4, "L+", "HP", "HP ProBook 440 G8 Notebook PC", "87E0", "8086:9a49:0300:2.0 8086:a0f0:0280:14.3 10ec:8168:0200:1d.0/0.0 8086:a082:0601:1f.0", "8087:0026", "10ec0236", lpt + "PNP0C50", 1920, 16, "15 MacBookPro16,2"},
	{"x1c11", "13th Gen Intel(R) Core(TM) i7-1355U", 6, 0xba, 3, 10, "L+", "LENOVO", "ThinkPad X1 Carbon Gen 11", "21HM", "8086:a7a1:0300:2.0 8086:51f1:0280:14.3 8086:519d:0601:1f.0", "8087:0033", "10ec0287", lpt + "PNP0C50", 1920, 19, "15 MacBookPro16,2"},
	{"n100", "Intel(R) N100", 6, 0xbe, 0, 4, "D+", "AZW", "MINI S", "MINI S", "8086:46d1:0300:2.0 10ec:8168:0200:1c.0/0.0 8086:5481:0601:1f.0", "", "10ec0897", "", 1920, 5, "15 iMac20,1"},
	{"hx4060", "13th Gen Intel(R) Core(TM) i7-13650HX", 6, 0xb7, 1, 14, "L+", "LENOVO", "Legion 5 16IRX8", "", "8086:a78b:0300:2.0 10de:28e0:0300:1.0/0.0 8086:7a70:0280:14.3 10ec:8168:0200:1c.0/0.0", "8087:0033", "10ec0257", lpt + "PNP0C50", 2560, 19, "15 MacBookPro16,2"},
	{"r680m", "AMD Ryzen 7 6800H with Radeon Graphics", 0x19, 0x44, 1, 8, "L+", "Acer", "Nitro AN515-47", "", "1002:1681:0380:8.1/0.0 10ec:8168:0200:2.1/0.0", "", "10ec0256", lpt + "PNP0C50", 1920, 55, "15 MacBookPro16,2"},
	{"r780m", "AMD Ryzen 7 7840HS w/ Radeon 780M Graphics", 0x19, 0x74, 1, 8, "L+", "LENOVO", "IdeaPad Pro 5", "", "1002:15bf:0300:8.1/0.0 10ec:8852:0280:2.2/0.0", "", "10ec0257", lpt + "PNP0C50", 2560, 55, "26 MacBookPro16,2"},
	{"rtxmux", "AMD Ryzen 9 9955HX 16-Core Processor", 0x1a, 0x44, 0, 16, "L+", "HP", "OMEN 16", "8F06", "10de:2d58:0300:1.1/0.0 10ec:8168:0200:2.1/0.0", "", "10ec0245", lpt, 2560, 55, "15 MacBookPro16,2"},
	{"rtx3060", "AMD Ryzen 5 7600X 6-Core Processor", 0x19, 0x61, 2, 6, "D+", "ASRock", "B650M", "B650M", "1002:164e:0300:8.1/0.0 10de:2504:0300:1.1/0.0 10ec:8125:0200:2.1/0.0 1022:790e:0601:14.3", "", "10ec0897", "", 2560, 63, "15 MacPro7,1"},
	{"r610m", "AMD Ryzen 9 7945HX with Radeon Graphics", 0x19, 0x61, 2, 16, "L+", "ASUSTeK COMPUTER INC.", "ROG Strix G713PV", "", "1002:164e:0300:8.1/0.0 10de:28a0:0300:1.1/0.0", "", "10ec0285", lpt, 2560, 55, "none"},
	{"mendocino", "AMD Ryzen 3 7320U with Radeon Graphics", 0x17, 0xa0, 0, 4, "L+", "LENOVO", "IdeaPad 1 15AMN7", "", "1002:1506:0300:8.1/0.0", "", "10ec0257", lpt, 1920, 55, "none"},
	{"r740m", "AMD Ryzen 5 7540U w/ Radeon(TM) 740M Graphics", 0x19, 0x78, 0, 6, "L+", "HP", "HP EliteBook 645 G10", "", "1002:15c8:0300:8.1/0.0", "", "10ec0236", lpt, 1920, 55, "none"},
	{"ultra", "Intel(R) Core(TM) Ultra 7 155H", 6, 0xaa, 4, 16, "L+", "ASUSTeK COMPUTER INC.", "Zenbook 14 UX3405MA", "", "8086:7d55:0300:2.0", "", "10ec0294", lpt, 2880, 19, "none"},
	{"lunar", "Intel(R) Core(TM) Ultra 7 258V", 6, 0xbd, 1, 8, "L+", "Dell Inc.", "XPS 13 9350", "", "8086:64a0:0300:2.0", "", "", lpt, 1920, 19, "none"},
	{"arrow", "Intel(R) Core(TM) Ultra 5 245K", 6, 0xc6, 2, 14, "D+", "ASUS", "PRIME Z890-P", "PRIME Z890-P", "8086:7d67:0300:2.0 1002:73ff:0300:1.0/0.0/0.0/0.0", "", "10ec0897", "", 2560, 64, "none"},
	{"arm", "Snapdragon(R) X Elite - X1E78100 - Qualcomm(R) Oryon(TM) CPU", 8, 1, 1, 12, "L", "Microsoft Corporation", "Surface Laptop 7", "", "", "", "", lpt, 2304, 19, "none"},
	{"f1060", "Intel(R) Core(TM) i5-10400F CPU @ 2.90GHz", 6, 0xa5, 3, 6, "D+", "Gigabyte Technology Co., Ltd.", "H410M S2H", "H410M S2H", "10de:1c03:0300:1.0/0.0 10ec:8168:0200:1c.0/0.0 8086:a3da:0601:1f.0", "", "10ec0897", "", 1920, 5, "none"},
}

// Every machine gets a clear answer, and "no" is said only when it is true.
func TestVerdicts(t *testing.T) {
	want := map[string]string{"xps9510": "try WhateverXe", "hp440": "try WhateverXe", "x1c11": "try WhateverXe", "n100": "try WhateverXe", "hx4060": "try WhateverXe", "z690i": "try WhateverXe",
		"swift": "try NootedRed", "r680m": "try Radeonized", "r780m": "try nullarc", "rtxmux": "try nvidia", "rtx3060": "try nvidia",
		"r610m": "bios", "f1060": "card", "xeon": "hand", "arrow": "hand", "r740m": "wait nullarc", "ultra": "wait WTLIntelGfx",
		"mendocino": "no", "lunar": "no", "arm": "no", "n4020": "no"}
	for _, m := range machines {
		p := m.pc()
		id, why := p.recommend()
		v := p.verdict(id, why)
		hear(v)
		tier, link, _ := strings.Cut(want[m.id], " ")
		if tier == "" {
			tier = "ok"
		}
		if v.Tier != tier || !strings.Contains(v.Link, link) || v.Title.Ar == "" || v.Why.Ar == "" || v.Why.En == "" {
			t.Errorf("%s: %+v, want %s", m.id, v, want[m.id])
		}
		if (id == "") != slices.Contains([]string{"bios", "card", "hand", "wait", "no"}, v.Tier) {
			t.Errorf("%s: tier %s with version %q", m.id, v.Tier, id)
		}
	}
}

func (m machine) pc() *PC {
	p := &PC{CPU: m.cpu, AMD: strings.HasPrefix(m.cpu, "AMD"), Family: m.fam, Model: m.model, Stepping: m.step, Cores: m.cores, Threads: m.cores * 2,
		AVX2: strings.HasSuffix(m.kind, "+"), Laptop: m.kind[0] == 'L', Maker: m.maker, Product: m.product, Board: m.board, RAM: 16, ScreenW: m.width,
		HIDs: strings.Fields(m.hids), Windows: "Windows 11", UEFI: true}
	for _, x := range strings.Fields(m.pci) {
		var v, d, c uint32
		var slot string
		fmt.Sscanf(strings.ReplaceAll(x, ":", " "), "%x %x %x %s", &v, &d, &c, &slot)
		path := "PciRoot(0x0)"
		for _, s := range strings.Split(slot, "/") {
			dev, fn, _ := strings.Cut(s, ".")
			path += fmt.Sprintf("/Pci(0x%s,0x%s)", strings.ToUpper(dev), strings.ToUpper(fn))
		}
		p.PCI = append(p.PCI, PCI{Vendor: uint16(v), Device: uint16(d), Class: c << 8, Name: fmt.Sprintf("Device %04x", d), Path: path})
	}
	for _, x := range strings.Fields(m.usb) {
		var v, d uint32
		fmt.Sscanf(strings.ReplaceAll(x, ":", " "), "%x %x", &v, &d)
		p.USB = append(p.USB, USB{uint16(v), uint16(d), "Bluetooth"})
	}
	if m.codec != "" {
		var c uint32
		fmt.Sscanf(m.codec, "%x", &c)
		p.Codecs = []uint32{c}
	}
	p.Tables = [][]byte{tinyDSDT(p)}
	if dir := os.Getenv("ACPIDIR"); dir != "" {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%02d", m.acpi), "dsdt.dat"))
		if err != nil {
			panic(err)
		}
		p.Tables = [][]byte{b}
		ss, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%02d", m.acpi), "ssdt*.dat"))
		for _, s := range ss {
			b, _ := os.ReadFile(s)
			p.Tables = append(p.Tables, b)
		}
	}
	return p
}

// tinyDSDT is a small made-up firmware table with the usual names.
func tinyDSDT(p *PC) []byte {
	ec := amlDevice("H_EC", amlNamed("_HID", amlDword(0x090cd041)), amlMethod("_STA", 0, amlRet(yes)))
	rtc := amlDevice("RTC", amlNamed("_HID", amlDword(0x000bd041)))
	pci := amlDevice("PCI0", amlNamed("_HID", amlDword(0x080ad041)), amlDevice("LPCB", amlNamed("_ADR", amlDword(0x1f0000)), ec, rtc),
		amlDevice("GFX0", amlNamed("_ADR", amlDword(0x20000))))
	t := amlTable("TINY", amlScope(`\_SB`, pci))
	copy(t, "DSDT")
	return amlSum(t)
}

func TestTinyTable(t *testing.T) {
	m := readACPI(tinyDSDT(nil))
	if m.lpc() != `\_SB.PCI0.LPCB` || m.child(0x20000) != `\_SB.PCI0.GFX0` || len(m.hid("PNP0C09")) != 1 || len(m.hid("PNP0B00")) != 1 {
		t.Fatalf("%+v", m.Objs)
	}
}

func TestRecommendations(t *testing.T) {
	for _, m := range machines {
		p := m.pc()
		id, why := p.recommend()
		got := "none"
		if id != "" {
			v, _ := version(id)
			c, _, _ := p.chip()
			got = id + " " + p.smbios(c, v)
		}
		if got != m.want {
			t.Errorf("%s: %s, want %s (%s)", m.id, got, m.want, why.En)
		}
		if why.Ar == "" {
			t.Errorf("%s: no reason given", m.id)
		}
	}
}

// TestBuildAll builds an EFI for every machine and every version it can run,
// with real downloads, real firmware tables and OpenCore's own checker.
func TestBuildAll(t *testing.T) {
	check := os.Getenv("OCVALIDATE")
	if check == "" {
		t.Skip("set OCVALIDATE, ACPIDIR and STORE")
	}
	st := &Store{Dir: os.Getenv("STORE")}
	if _, err := st.index(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	n, sem := 0, make(chan bool, 8)
	for _, m := range machines {
		p := m.pc()
		for _, v := range versions {
			if _, blocked := p.evaluate(v); blocked {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- true
				defer func() { <-sem }()
				dir := filepath.Join(t.TempDir(), "EFI")
				if os.Getenv("KEEP") != "" {
					dir = filepath.Join(os.Getenv("KEEP"), m.id+"-"+v.ID, "EFI")
					os.RemoveAll(dir)
				}
				s, err := p.build(v, map[string]string{"picker": "10"}, dir, st, func(int, int, T) {})
				if err != nil {
					t.Errorf("%s %s: %v", m.id, v.ID, err)
					return
				}
				hear(s.Log)
				hear(s.optionViews())
				out, err := exec.Command(check, filepath.Join(s.Dir, "config.plist")).CombinedOutput()
				if err != nil || !strings.Contains(string(out), "No issues found") {
					t.Errorf("%s %s: %s", m.id, v.ID, out)
				}
				for _, c := range s.conflicts() {
					t.Errorf("%s %s: conflict %s %s", m.id, v.ID, c.kext, c.why.En)
				}
				hear(diagnoseEFI(s))
				for _, f := range diagnoseEFI(s) {
					if f.Level != "info" && f.ID != "efi-serial" {
						t.Errorf("%s %s: doctor says %s: %s", m.id, v.ID, f.Title.En, f.Text.En)
					}
				}
				_, tr := s.F.trial()
				if s.hasKext("WhateverGreen.kext") == (tr != nil) || s.hasKext("WhateverXe.kext") != (tr == routes["xe"]) {
					t.Errorf("%s %s: wrong graphics kexts", m.id, v.ID)
				}
				if tr == routes["xe"] {
					var l []string
					for _, e := range s.kexts() {
						l = append(l, str(e, "BundlePath"))
					}
					at := func(n string) int { return slices.Index(l, n+".kext") }
					csr, _ := sub(s.Cfg, "NVRAM", "Add", bootGUID)["csr-active-config"].([]byte)
					if !(at("Lilu") < at("AMFIAnchor") && at("AMFIAnchor") < at("AMFIAnchorInjector") && at("AMFIAnchorInjector") < at("WhateverXe")) || !s.hasArg("-allow3d") || !s.hasArg("-disablegfxfirmware") || string(csr) != "\x03\x08\x00\x00" {
						t.Errorf("%s %s: WhateverXe setup: %v %v %x", m.id, v.ID, l, s.bootArgs(), csr)
					}
				}
				model := str(sub(s.Cfg, "PlatformInfo", "Generic"), "SystemProductName")
				if !slices.Contains(macModels(p.Laptop, v.Darwin, v.Major), model) {
					t.Errorf("%s %s: %s can't run it", m.id, v.ID, model)
				}
				mu.Lock()
				n++
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	t.Logf("%d EFI folders", n)
}

// TestSaveScans writes every machine as a saved scan, for trying the Windows
// edition with -pc.
func TestSaveScans(t *testing.T) {
	dir := os.Getenv("SAVE_SCANS")
	if dir == "" {
		t.Skip("set SAVE_SCANS")
	}
	for i, m := range machines {
		p := m.pc()
		p.BIOS, p.SecureBoot, p.FastStart, p.BitLocker = "1.0 01/01/2020", 1, 1, i%3-1
		p.Disks = []Disk{{Number: 0, Name: "Samsung SSD 970 EVO", Bus: "NVMe", GB: 512, GPT: true, ESP: 100, ESPs: 1, Windows: true, WinFree: 240}}
		if i%2 == 1 {
			p.Disks = append(p.Disks, Disk{Number: 1, Name: "WDC WD10SPZX", Bus: "SATA", GB: 1000, GPT: true})
		}
		b, _ := json.Marshal(p)
		if err := os.WriteFile(filepath.Join(dir, m.id+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// An argument typed on the choices page must not push out one that a fix
// needs, and a value given by the user wins over the fix.
func TestTypedArgumentsKeepTheOthers(t *testing.T) {
	if os.Getenv("STORE") == "" {
		t.Skip("set STORE and ACPIDIR")
	}
	for _, m := range machines {
		if m.id != "b650" {
			continue
		}
		p := m.pc()
		v, _ := version("15")
		for in, want := range map[string][]string{
			"foo=1":                 {"foo=1", "agdpmod=pikera", "revpatch=auto,sbvmm"},
			"agdpmod=vit9696 bar=2": {"bar=2", "agdpmod=vit9696", "revpatch=auto,sbvmm"},
		} {
			s, err := p.build(v, map[string]string{"args": in}, t.TempDir(), &Store{Dir: os.Getenv("STORE")}, func(int, int, T) {})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range want {
				if !slices.Contains(s.bootArgs(), w) {
					t.Errorf("%q: %q is missing from %v", in, w, s.bootArgs())
				}
			}
			if n := len(slices.DeleteFunc(s.bootArgs(), func(a string) bool { return !strings.HasPrefix(a, "agdpmod=") })); n != 1 {
				t.Errorf("%d agdpmod arguments", n)
			}
		}
	}
}
