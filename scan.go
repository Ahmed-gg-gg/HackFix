package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"howett.net/plist"
)

const ocGUID = "4D1FDA02-38C7-4A6A-9CC6-4BCCA8B30102"

type PCI struct {
	Vendor, Device uint16
	Class          uint32 // 0xBBSSPP
	Name           string
	Addr           string // "bus:device:function", as macOS prints it
	Path           string // PciRoot(0x0)/Pci(...), empty when unknown
}

func (p PCI) ID() string { return fmt.Sprintf("%04x:%04x", p.Vendor, p.Device) }

type USB struct {
	Vendor, Product uint16
	Name            string
}

// Net is one Ethernet or Wi-Fi interface.
type Net struct {
	Name    string
	Builtin bool
}

// Panic is a recent kernel panic report and what it points to.
type Panic struct{ File, Kext, Cause string }

// Facts is everything the rules look at.
type Facts struct {
	MacOS, Build, Model, CPU, Machine, OpenCore, BootArgs string
	Major, Minor                                          int
	Darwin                                                int
	Apple                                                 bool // Apple silicon
	Laptop                                                bool
	AMD, AVX2, VMM                                        bool
	Cores                                                 int
	XCPM                                                  int // -1 unknown
	SIP                                                   string
	Kexts                                                 []string
	PCI                                                   []PCI
	USB                                                   []USB
	Nets                                                  []Net
	ACPI                                                  string
	DSDT                                                  []byte
	Accel, Backlight, PNLF, USBX                          bool
	Codecs                                                []uint32
	AppleHDA, BuiltinOut, BuiltinIn                       bool
	OutTo                                                 string // where sound goes, if not to the built-in speakers
	Battery, Camera                                       bool
	BatCycles, BatHealth                                  int
	BTOn                                                  bool
	TapClick                                              bool
	PM                                                    map[string]string
	SleepBlockers, WakeReasons                            []string
	USBMax                                                int
	Panics                                                []Panic
	FreeGB, ScreenW                                       int // -1 and 0 mean unknown
	NoTrim, SmartBad                                      bool
	Busy                                                  string // process using most CPU
	BusyPct                                               float64
}

func (f *Facts) kext(sub ...string) bool {
	for _, k := range f.Kexts {
		for _, s := range sub {
			if strings.Contains(strings.ToLower(k), strings.ToLower(s)) {
				return true
			}
		}
	}
	return false
}

func (f *Facts) arg(a string) bool {
	for _, x := range strings.Fields(f.BootArgs) {
		if x == a || strings.HasPrefix(x, a+"=") {
			return true
		}
	}
	return false
}

func (f *Facts) pci(class uint32) []PCI {
	var out []PCI
	for _, p := range f.PCI {
		if p.Class>>8 == class {
			out = append(out, p)
		}
	}
	return out
}

func (f *Facts) gpus() []PCI {
	return append(append(f.pci(0x0300), f.pci(0x0302)...), f.pci(0x0380)...)
}

func (f *Facts) usb(vendor uint16) []USB {
	var out []USB
	for _, u := range f.USB {
		if u.Vendor == vendor {
			out = append(out, u)
		}
	}
	return out
}

// method tells whether the DSDT defines a two-argument method with this name.
func (f *Facts) method(name string) bool { return bytes.Contains(f.DSDT, []byte(name+"\x02")) }

// nodes flattens ioreg's archive output, children included.
func nodes(s string) []dict {
	var v any
	if s != "" {
		plist.Unmarshal([]byte(s), &v)
	}
	var out []dict
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case dict:
			out = append(out, x)
			walk(x["IORegistryEntryChildren"])
		}
	}
	walk(v)
	return out
}

func num(d dict, k string) int {
	switch v := d[k].(type) {
	case uint64:
		return int(v)
	case int64:
		return int(v)
	case []byte:
		if len(v) >= 4 {
			return int(binary.LittleEndian.Uint32(v))
		}
	}
	return 0
}

func text(d dict, k string) string {
	switch v := d[k].(type) {
	case string:
		return v
	case []byte:
		return strings.Trim(strings.ReplaceAll(string(v), "\x00", " "), " ")
	}
	return ""
}

var tupleRe = regexp.MustCompile(`^(\d+):(\d+):(\d+)(?:\((\d+):(\d+)\))?`)
var pixelRe = regexp.MustCompile(`spdisplays_pixels"\s*:\s*"(\d+) x`)
var trimRe = regexp.MustCompile(`"\w*trim_support"\s*:\s*"No"`)
var wakeRe = regexp.MustCompile(`(?:DarkWake|Wake) from .*?(?:due to|\[.*?\] *:? *due to) *([^\s/]+)`)
var blockRe = regexp.MustCompile(`pid \d+\((.+?)\): .*?(PreventUserIdleSystemSleep|PreventSystemSleep|NoIdleSleepAssertion)`)

// readPCI merges PCI listings and works out each device's firmware path by
// walking the bus numbers of the bridges above it.
func readPCI(lists ...string) []PCI {
	type addr struct{ bus, dev, fn, lo int }
	var out []PCI
	at := map[string]addr{}
	bridge := map[int]string{} // secondary bus -> bridge address
	for _, l := range lists {
		for _, n := range nodes(l) {
			v, d := uint16(num(n, "vendor-id")), uint16(num(n, "device-id"))
			if v == 0 || d == 0 {
				continue
			}
			p := PCI{Vendor: v, Device: d, Class: uint32(num(n, "class-code")) & 0xffffff, Name: text(n, "model")}
			if p.Name == "" {
				p.Name = text(n, "IOName")
			}
			key := p.ID()
			if m := tupleRe.FindStringSubmatch(text(n, "pcidebug")); m != nil {
				x := [5]int{}
				for i := range x {
					x[i], _ = strconv.Atoi(m[i+1])
				}
				p.Addr = fmt.Sprintf("%d:%d:%d", x[0], x[1], x[2])
				key = p.Addr
				if m[4] != "" {
					bridge[x[3]] = key
				}
				if _, seen := at[key]; seen {
					continue
				}
				at[key] = addr{x[0], x[1], x[2], x[3]}
			} else if slices.ContainsFunc(out, func(q PCI) bool { return q.ID() == key && q.Class == p.Class }) {
				continue
			}
			out = append(out, p)
		}
	}
	for i := range out {
		path, key := "", out[i].Addr
		for n := 0; key != "" && n < 8; n++ {
			a := at[key]
			path = fmt.Sprintf("/Pci(0x%X,0x%X)", a.dev, a.fn) + path
			if a.bus == 0 {
				out[i].Path = "PciRoot(0x0)" + path
				break
			}
			key = bridge[a.bus]
		}
	}
	return out
}

// panicCause names the subsystem a panic report points to.
func panicCause(s string) string {
	// The rest of the report lists every loaded kext, which says nothing.
	for _, m := range []string{"last started kext", "loaded kexts"} {
		s, _, _ = strings.Cut(s, m)
	}
	for _, c := range []struct{ id, re string }{
		{"wifi", `itlwm|AirportItlwm|SimpleBCM|AirPortBrcm`},
		{"bt", `IntelBTPatcher|IntelBluetooth|BlueToolFixup|IOBluetooth|not wired for the IODMACommand`},
		{"nvme", `IONVMeFamily|IONVMeController`},
		{"touchpad", `VoodooI2C|VoodooRMI|VoodooPS2|VoodooSMBus`},
		{"audio", `AppleALC|AppleHDA|SimpleHDA|VoodooHDA`},
		{"amdgpu", `AMDSupport|AMDRadeon|AMDFramebuffer`},
		{"igpu", `AppleIntel\w*(Graphics|Framebuffer)|IntelAccelerator`},
		{"sleep", `Sleep transition timed out|Sleep/Wake`},
		{"usb", `AppleUSB\w*XHCI|IOUSBHostFamily`},
		{"tsc", `unsynchronized TSC|non.?monotonic time`},
		{"cpupm", `AppleIntelCPUPowerManagement`},
		{"watchdog", `userspace watchdog timeout`},
	} {
		if regexp.MustCompile(c.re).MatchString(s) {
			return c.id
		}
	}
	return ""
}

func scan(r Runner) *Facts {
	f := &Facts{PM: map[string]string{}, XCPM: -1, FreeGB: -1}
	line := func(key, name string, a ...string) string { return strings.TrimSpace(r.Out(key, name, a...)) }
	nv := func(key, v string) string {
		s := line(key, "nvram", v)
		if _, x, ok := strings.Cut(s, "\t"); ok {
			return strings.TrimSpace(x)
		}
		return ""
	}
	reg := func(key string, a ...string) []dict {
		return nodes(r.Out(key, "ioreg", append([]string{"-a", "-r", "-d", "1"}, a...)...))
	}
	var wg sync.WaitGroup
	do := func(fn func()) { wg.Add(1); go func() { defer wg.Done(); fn() }() }

	do(func() {
		f.MacOS = line("sw_vers", "sw_vers", "-productVersion")
		f.Build = line("build", "sw_vers", "-buildVersion")
		f.Major, f.Minor = parseVer(f.MacOS)[0], parseVer(f.MacOS)[1]
		f.Darwin = parseVer(line("darwin", "uname", "-r"))[0]
		f.Model = line("model", "sysctl", "-n", "hw.model")
		f.CPU = line("cpu", "sysctl", "-n", "machdep.cpu.brand_string")
		f.Apple = line("arm", "sysctl", "-n", "hw.optional.arm64") == "1"
		f.AMD = strings.Contains(f.CPU, "AMD")
		for _, l := range strings.Split(r.Out("sysctl", "sysctl", "hw.physicalcpu", "hw.optional.avx2_0", "machdep.xcpm.mode", "kern.hv_vmm_present"), "\n") {
			k, v, _ := strings.Cut(l, ": ")
			n, err := strconv.Atoi(strings.TrimSpace(v))
			switch {
			case err != nil:
			case k == "hw.physicalcpu":
				f.Cores = n
			case k == "hw.optional.avx2_0":
				f.AVX2 = n == 1
			case k == "machdep.xcpm.mode":
				f.XCPM = n
			case k == "kern.hv_vmm_present":
				f.VMM = n == 1
			}
		}
	})
	do(func() {
		_, x, _ := strings.Cut(line("csrutil", "csrutil", "status"), "status: ")
		f.SIP = strings.ToLower(strings.Trim(strings.Split(x+"\n", "\n")[0], " ."))
	})
	do(func() {
		f.OpenCore = nv("nv-oc", ocGUID+":opencore-version")
		f.BootArgs = nv("nv-args", "boot-args")
		v, p := nv("nv-vendor", ocGUID+":oem-vendor"), nv("nv-product", ocGUID+":oem-product")
		if !strings.HasPrefix(p, v) {
			p = v + " " + p
		}
		f.Machine = strings.TrimSpace(p)
	})
	do(func() {
		out := r.Out("kexts", "kmutil", "showloaded", "--list-only")
		if out == "" {
			out = r.Out("kextstat", "kextstat", "-l")
		}
		for _, l := range strings.Split(out, "\n") {
			for _, w := range strings.Fields(l) {
				if strings.Count(w, ".") >= 2 && !strings.HasPrefix(w, "com.apple.") && w[0] > '9' {
					f.Kexts = append(f.Kexts, w)
					break
				}
			}
		}
	})
	do(func() {
		f.PCI = readPCI(r.Out("pci-tree", "ioreg", "-a", "-l", "-r", "-p", "IODeviceTree", "-c", "IOPCIDevice"),
			r.Out("pci", "ioreg", "-a", "-r", "-d", "1", "-c", "IOPCIDevice"))
	})
	do(func() {
		for _, n := range nodes(r.Out("usb-tree", "ioreg", "-a", "-l", "-p", "IOUSB")) {
			if v := num(n, "idVendor"); v != 0 {
				name := text(n, "USB Product Name")
				if name == "" {
					name = text(n, "IORegistryEntryName")
				}
				f.USB = append(f.USB, USB{uint16(v), uint16(num(n, "idProduct")), name})
			}
		}
	})
	do(func() {
		var b strings.Builder
		for _, l := range []string{r.Out("acpi", "ioreg", "-a", "-r", "-d", "1", "-c", "IOACPIPlatformDevice"),
			r.Out("acpi-tree", "ioreg", "-a", "-l", "-r", "-p", "IOACPIPlane", "-c", "IOACPIPlatformDevice")} {
			for _, n := range nodes(l) {
				b.WriteString(text(n, "name") + " " + text(n, "compatible") + " " + text(n, "IORegistryEntryName") + "\n")
			}
		}
		f.ACPI = strings.ToUpper(b.String())
	})
	do(func() {
		for _, n := range reg("tables", "-c", "AppleACPIPlatformExpert") {
			t, _ := n["ACPI Tables"].(dict)
			if b, ok := t["DSDT"].([]byte); ok {
				f.DSDT = b
			}
		}
	})
	do(func() {
		for _, n := range reg("nets", "-c", "IONetworkInterface") {
			if name := text(n, "BSD Name"); strings.HasPrefix(name, "en") {
				b, _ := n["IOBuiltin"].(bool)
				f.Nets = append(f.Nets, Net{name, b})
			}
		}
	})
	do(func() { f.USBX = len(reg("usbx", "-n", "USBX")) > 0 })
	do(func() {
		f.Camera = strings.Contains(r.Out("camera", "system_profiler", "-json", "SPCameraDataType"), "_name")
	})
	do(func() {
		if w := strings.Fields(r.Out("df", "/bin/sh", "-c", "df -k /System/Volumes/Data 2>/dev/null | tail -1")); len(w) > 3 {
			if n, err := strconv.Atoi(w[3]); err == nil {
				f.FreeGB = n >> 20
			}
		}
		f.SmartBad = strings.Contains(r.Out("smart", "/bin/sh", "-c", "diskutil info disk0 | grep SMART"), "Failing")
	})
	do(func() {
		s := r.Out("sata", "system_profiler", "-json", "SPSerialATADataType")
		f.NoTrim = strings.Contains(s, "Solid State") && trimRe.MatchString(s)
	})
	do(func() {
		if p, n, ok := strings.Cut(line("ps", "/bin/sh", "-c", "ps -Aceo pcpu,comm -r | sed -n 2p"), " "); ok {
			f.BusyPct, _ = strconv.ParseFloat(p, 64)
			f.Busy = strings.TrimSpace(n)
		}
	})
	do(func() { f.Accel = len(reg("accel", "-c", "IOAccelerator")) > 0 })
	do(func() { f.Backlight = len(reg("backlight", "-c", "AppleBacklightDisplay")) > 0 })
	do(func() { f.PNLF = len(reg("pnlf", "-n", "PNLF")) > 0 })
	do(func() {
		for _, n := range reg("codec", "-c", "IOHDACodecDevice") {
			if v := uint32(num(n, "IOHDACodecVendorID")); v != 0 && v>>16 != 0x8086 && v>>16 != 0x10de && v>>16 != 0x1002 {
				f.Codecs = append(f.Codecs, v)
			}
		}
	})
	do(func() { f.AppleHDA = r.Exists("/System/Library/Extensions/AppleHDA.kext") })
	do(func() {
		var d struct {
			SPAudioDataType []struct {
				Items []map[string]any `json:"_items"`
			}
		}
		json.Unmarshal([]byte(r.Out("audio", "system_profiler", "-json", "SPAudioDataType")), &d)
		for _, a := range d.SPAudioDataType {
			for _, i := range a.Items {
				if i["coreaudio_default_audio_output_device"] == "spaudio_yes" && i["coreaudio_device_transport"] != "coreaudio_device_type_builtin" {
					f.OutTo, _ = i["_name"].(string)
				}
				if i["coreaudio_device_transport"] == "coreaudio_device_type_builtin" {
					if _, ok := i["coreaudio_device_output"]; ok {
						f.BuiltinOut = true
					}
					if _, ok := i["coreaudio_device_input"]; ok {
						f.BuiltinIn = true
					}
				}
			}
		}
	})
	do(func() {
		for _, n := range reg("battery", "-c", "AppleSmartBattery") {
			f.Battery = true
			f.BatCycles = num(n, "CycleCount")
			max := num(n, "AppleRawMaxCapacity")
			if max == 0 {
				max = num(n, "MaxCapacity")
			}
			if d := num(n, "DesignCapacity"); d > 0 && max > 100 {
				f.BatHealth = max * 100 / d
			}
		}
	})
	do(func() {
		s := r.Out("bluetooth", "system_profiler", "-json", "SPBluetoothDataType")
		m := regexp.MustCompile(`"controller_address"\s*:\s*"([^"]+)"`).FindStringSubmatch(s)
		f.BTOn = m != nil && strings.Contains(m[1], ":") && m[1] != "00:00:00:00:00:00"
	})
	do(func() {
		a := line("tap1", "defaults", "read", "com.apple.AppleMultitouchTrackpad", "Clicking")
		b := line("tap2", "defaults", "read", "com.apple.driver.AppleBluetoothMultitouch.trackpad", "Clicking")
		f.TapClick = a == "1" || b == "1"
	})
	do(func() {
		for _, l := range strings.Split(r.Out("pmset", "pmset", "-g"), "\n") {
			if w := strings.Fields(l); len(w) >= 2 {
				f.PM[w[0]] = w[1]
			}
		}
		seen := map[string]bool{}
		for _, m := range blockRe.FindAllStringSubmatch(r.Out("assertions", "pmset", "-g", "assertions"), -1) {
			if !seen[m[1]] && m[1] != "powerd" {
				seen[m[1]] = true
				f.SleepBlockers = append(f.SleepBlockers, m[1])
			}
		}
		ms := wakeRe.FindAllStringSubmatch(r.Out("pmlog", "/bin/sh", "-c", "pmset -g log | grep -E 'Wake from' | tail -200"), -1)
		count := map[string]int{}
		for _, m := range ms {
			count[m[1]]++
			if count[m[1]] == 1 {
				f.WakeReasons = append(f.WakeReasons, m[1])
			}
		}
	})
	do(func() {
		c := map[int]int{}
		for _, n := range reg("usb", "-c", "AppleUSBHostPort") {
			if !strings.Contains(text(n, "IOObjectClass"), "Hub") {
				c[num(n, "locationID")>>24]++
			}
		}
		for _, n := range c {
			f.USBMax = max(f.USBMax, n)
		}
	})
	do(func() {
		dir := "/Library/Logs/DiagnosticReports"
		if r.Fixture != "" {
			dir = filepath.Join(r.Fixture, "panics")
		}
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			i, err := e.Info()
			if err != nil || !strings.HasSuffix(e.Name(), ".panic") || time.Since(i.ModTime()) > 14*24*time.Hour {
				continue
			}
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			pn := Panic{File: e.Name(), Cause: panicCause(string(b))}
			if _, x, ok := strings.Cut(string(b), "Kernel Extensions in backtrace"); ok {
				for _, w := range regexp.MustCompile(`[A-Za-z][\w-]+(?:\.[\w-]+){2,}`).FindAllString(x[:min(len(x), 1500)], -1) {
					if !strings.HasPrefix(w, "com.apple.") {
						pn.Kext = w
						break
					}
				}
			}
			f.Panics = append(f.Panics, pn)
		}
	})
	wg.Wait()
	// A battery slot or a lid tells a laptop from a desktop; the Mac model
	// alone does not, since any PC can claim to be any Mac.
	book := strings.HasPrefix(f.Model, "MacBook")
	f.Laptop = f.Battery || strings.Contains(f.ACPI, "PNP0C0A") || book && (f.ACPI == "" || strings.Contains(f.ACPI, "PNP0C0D"))
	return f
}
