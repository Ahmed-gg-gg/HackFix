package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// The Windows edition reads the firmware's own ACPI tables to learn what the
// devices are called on this machine, then writes small tables that use the
// same names. This file holds a reader that understands just enough of the
// format for that, and a writer for the tables.

// acpiObj is one named object. Start is where its opcode begins in Table.
type acpiObj struct {
	Path       string // \_SB.PCI0.LPCB, underscores at the end of names removed
	Kind       string // device, method, name, field, cpu
	Table      int
	Start, End int
	HID        string
	Adr        int64 // -1 when absent or computed
}

type acpiMap struct {
	Tables [][]byte
	Objs   []acpiObj
	byPath map[string]int
}

func segOK(b []byte) bool {
	for i, c := range b {
		if !(c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
			return false
		}
	}
	return len(b) == 4
}

// amlReadName reads a NameString and returns its text and length.
func amlReadName(b []byte) (string, int, bool) {
	i, pre := 0, ""
	for i < len(b) && (b[i] == '\\' || b[i] == '^') {
		pre += string(b[i])
		i++
	}
	n := 1
	switch {
	case i >= len(b):
		return "", 0, false
	case b[i] == 0:
		return pre, i + 1, pre != ""
	case b[i] == 0x2e:
		n, i = 2, i+1
	case b[i] == 0x2f:
		if i+1 >= len(b) || b[i+1] == 0 || b[i+1] > 12 {
			return "", 0, false
		}
		n, i = int(b[i+1]), i+2
	}
	if i+4*n > len(b) {
		return "", 0, false
	}
	segs := make([]string, n)
	for k := range segs {
		s := b[i+4*k : i+4*k+4]
		if !segOK(s) {
			return "", 0, false
		}
		segs[k] = trimSeg(string(s))
	}
	return pre + strings.Join(segs, "."), i + 4*n, true
}

func trimSeg(s string) string {
	if t := strings.TrimRight(s, "_"); t != "" {
		return t
	}
	return "_"
}

func amlReadLen(b []byte) (n, size int, ok bool) {
	if len(b) == 0 {
		return
	}
	size = int(b[0]>>6) + 1
	if size == 1 {
		return int(b[0] & 0x3f), 1, true
	}
	if len(b) < size || b[0]&0x30 != 0 {
		return 0, 0, false
	}
	n = int(b[0] & 0x0f)
	for i := 1; i < size; i++ {
		n |= int(b[i]) << (4 + 8*(i-1))
	}
	return n, size, true
}

func joinPath(scope, name string) string {
	if strings.HasPrefix(name, `\`) {
		return name
	}
	for strings.HasPrefix(name, "^") {
		name = name[1:]
		if i := strings.LastIndex(scope, "."); i > 0 {
			scope = scope[:i]
		} else {
			scope = `\`
		}
	}
	if name == "" {
		return scope
	}
	if scope == `\` {
		return `\` + name
	}
	return scope + "." + name
}

// eisa decodes a compressed EISA ID.
func eisa(v uint32) string {
	b := make([]byte, 4)
	binary.LittleEndian.PutUint32(b, v)
	x := uint32(b[0])<<8 | uint32(b[1])
	return fmt.Sprintf("%c%c%c%02X%02X", '@'+x>>10&31, '@'+x>>5&31, '@'+x&31, b[2], b[3])
}

func amlInt(b []byte) (int64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	switch b[0] {
	case 0, 1:
		return int64(b[0]), true
	case 0x0a:
		if len(b) > 1 {
			return int64(b[1]), true
		}
	case 0x0b:
		if len(b) > 2 {
			return int64(binary.LittleEndian.Uint16(b[1:])), true
		}
	case 0x0c:
		if len(b) > 4 {
			return int64(binary.LittleEndian.Uint32(b[1:])), true
		}
	}
	return 0, false
}

// readACPI lists the named objects of a DSDT and its SSDTs. Method bodies are
// skipped; anything it does not recognise is stepped over byte by byte.
func readACPI(tables ...[]byte) *acpiMap {
	m := &acpiMap{byPath: map[string]int{}}
	for _, t := range tables {
		if len(t) < 36 {
			continue
		}
		if n := int(binary.LittleEndian.Uint32(t[4:])); n >= 36 && n < len(t) {
			t = t[:n]
		}
		m.Tables = append(m.Tables, t)
		m.walk(len(m.Tables)-1, 36, len(t), `\`, -1, 0)
	}
	return m
}

func (m *acpiMap) put(o acpiObj) int {
	m.Objs = append(m.Objs, o)
	i := len(m.Objs) - 1
	if _, dup := m.byPath[o.Path]; !dup {
		m.byPath[o.Path] = i
	}
	return i
}

func (m *acpiMap) walk(t, i, end int, scope string, dev, depth int) {
	b := m.Tables[t]
	if depth > 24 {
		return
	}
	// block reads "op PkgLength NameString" at p and returns the pieces.
	block := func(p int) (name string, body, stop int, ok bool) {
		n, sz, ok := amlReadLen(b[p:end])
		if !ok || n < sz || p+n > end {
			return "", 0, 0, false
		}
		name, k, ok := amlReadName(b[p+sz : p+n])
		return name, p + sz + k, p + n, ok
	}
	for i < end {
		op := b[i]
		if op == 0x5b && i+1 < end {
			switch b[i+1] {
			case 0x82, 0x83, 0x84, 0x85: // Device, Processor, PowerResource, ThermalZone
				name, body, stop, ok := block(i + 2)
				if ok && name != "" {
					path, k := joinPath(scope, name), dev
					switch b[i+1] {
					case 0x82:
						k = m.put(acpiObj{Path: path, Kind: "device", Table: t, Start: i, End: stop, Adr: -1})
					case 0x83:
						m.put(acpiObj{Path: path, Kind: "cpu", Table: t, Start: i, End: stop, Adr: -1})
						body += 6
					case 0x84:
						body += 3
					}
					m.walk(t, min(body, stop), stop, path, k, depth+1)
					i = stop
					continue
				}
			case 0x81: // Field
				if name, body, stop, ok := block(i + 2); ok && name != "" {
					m.fields(t, body+1, stop, scope)
					i = stop
					continue
				}
			case 0x80: // OperationRegion: its address may look like opcodes
				if name, n, ok := amlReadName(b[i+2 : end]); ok && name != "" {
					i = skipInt(b, skipInt(b, i+3+n))
					continue
				}
			case 0x86, 0x87: // IndexField, BankField
				if n, sz, ok := amlReadLen(b[i+2 : end]); ok && n >= sz && i+2+n <= end {
					i += 2 + n
					continue
				}
			}
			i++
			continue
		}
		switch op {
		case 0x10: // Scope
			if name, body, stop, ok := block(i + 1); ok {
				m.walk(t, body, stop, joinPath(scope, name), -1, depth+1)
				i = stop
				continue
			}
		case 0x14: // Method
			if name, _, stop, ok := block(i + 1); ok && name != "" {
				m.put(acpiObj{Path: joinPath(scope, name), Kind: "method", Table: t, Start: i, End: stop, Adr: -1})
				i = stop
				continue
			}
		case 0x08: // Name
			if name, n, ok := amlReadName(b[i+1 : end]); ok && name != "" {
				v := i + 1 + n
				m.put(acpiObj{Path: joinPath(scope, name), Kind: "name", Table: t, Start: i, End: v, Adr: -1})
				if dev >= 0 && v < end {
					switch name {
					case "_HID":
						if b[v] == 0x0d {
							s, _, _ := bytes.Cut(b[v+1:end], []byte{0})
							m.Objs[dev].HID = string(s)
						} else if x, ok := amlInt(b[v:end]); ok && x > 0xff {
							m.Objs[dev].HID = eisa(uint32(x))
						}
					case "_ADR":
						if x, ok := amlInt(b[v:end]); ok {
							m.Objs[dev].Adr = x
						}
					}
				}
				i = skipInt(b, v)
				if v < end && (b[v] == 0x11 || b[v] == 0x12 || b[v] == 0x13) { // Buffer, Package
					if n, sz, ok := amlReadLen(b[v+1 : end]); ok && n >= sz && v+1+n <= end {
						i = v + 1 + n
					}
				} else if v < end && b[v] == 0x0d {
					if z := bytes.IndexByte(b[v:end], 0); z > 0 {
						i = v + z + 1
					}
				}
				continue
			}
		case 0xa0: // If: its condition is stepped over, its body is read
			if n, sz, ok := amlReadLen(b[i+1 : end]); ok && n > sz && i+1+n <= end && predicate(b[i+1+sz]) {
				m.walk(t, i+1+sz, i+1+n, scope, dev, depth+1)
				i += 1 + n
				continue
			}
		}
		i++
	}
}

// skipInt steps over an integer constant, if there is one at i.
func skipInt(b []byte, i int) int {
	if i < len(b) {
		if n, ok := map[byte]int{0: 1, 1: 1, 0xff: 1, 0x0a: 2, 0x0b: 3, 0x0c: 5, 0x0e: 9}[b[i]]; ok {
			return i + n
		}
	}
	return i
}

// predicate tells whether an If's condition can begin with this byte, which
// keeps stray 0xA0 bytes in data from being taken for one.
func predicate(c byte) bool {
	return c >= 0x90 && c <= 0x95 || c >= 0x60 && c <= 0x6e || c == 0x5b || c == 0x7b || c == 0x7d || c <= 1 || c >= 'A' && c <= 'Z' ||
		c == '_' || c == '\\' || c == '^' || c == 0x2e || c == 0x2f || c >= 0x0a && c <= 0x0e
}

func (m *acpiMap) fields(t, i, end int, scope string) {
	b := m.Tables[t]
	for i < end {
		switch b[i] {
		case 0:
			_, sz, ok := amlReadLen(b[i+1 : end])
			if !ok {
				return
			}
			i += 1 + sz
		case 1:
			i += 3
		case 3:
			i += 4
		default:
			if i+4 >= end || !segOK(b[i:i+4]) {
				return
			}
			m.put(acpiObj{Path: joinPath(scope, trimSeg(string(b[i:i+4]))), Kind: "field", Table: t, Start: i, End: i + 4, Adr: -1})
			_, sz, ok := amlReadLen(b[i+4 : end])
			if !ok {
				return
			}
			i += 4 + sz
		}
	}
}

func (m *acpiMap) get(path string) *acpiObj {
	if i, ok := m.byPath[path]; ok {
		return &m.Objs[i]
	}
	return nil
}

// hid finds devices by hardware ID.
func (m *acpiMap) hid(ids ...string) []acpiObj {
	var out []acpiObj
	for _, o := range m.Objs {
		if o.Kind == "device" && slices.Contains(ids, o.HID) {
			out = append(out, o)
		}
	}
	return out
}

// pciRoot is the ACPI path of the first PCI host bridge.
func (m *acpiMap) pciRoot() string {
	for _, o := range m.hid("PNP0A08", "PNP0A03") {
		return o.Path
	}
	for _, p := range []string{`\_SB.PCI0`, `\_SB.PC00`} {
		if m.get(p) != nil {
			return p
		}
	}
	return ""
}

// child finds a device directly on the first PCI bus by its address.
func (m *acpiMap) child(adr int64) string {
	root := m.pciRoot()
	for _, o := range m.Objs {
		if rest, ok := strings.CutPrefix(o.Path, root+"."); root != "" && ok && o.Kind == "device" && o.Adr == adr && !strings.Contains(rest, ".") {
			return o.Path
		}
	}
	return ""
}

// lpc is the bridge that the embedded controller and the clock sit on.
func (m *acpiMap) lpc() string {
	for _, a := range []int64{0x1f0000, 0x140003} { // Intel, AMD
		if p := m.child(a); p != "" {
			return p
		}
	}
	for _, o := range m.hid("PNP0C09", "PNP0B00") {
		if i := strings.LastIndex(o.Path, "."); i > 0 && strings.Count(o.Path, ".") > 1 {
			return o.Path[:i]
		}
	}
	return ""
}

// --- writer ---

func amlSeg(s string) []byte { return []byte((s + "___")[:4]) }

func amlName(path string) []byte {
	var out []byte
	if p, ok := strings.CutPrefix(path, `\`); ok {
		out, path = append(out, '\\'), p
	}
	if path == "" {
		return append(out, 0)
	}
	segs := strings.Split(path, ".")
	switch len(segs) {
	case 1:
	case 2:
		out = append(out, 0x2e)
	default:
		out = append(out, 0x2f, byte(len(segs)))
	}
	for _, s := range segs {
		out = append(out, amlSeg(s)...)
	}
	return out
}

// amlPkg puts a PkgLength in front of body; the length includes itself.
func amlPkg(op []byte, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	n := len(b) + 1
	var l []byte
	switch {
	case n < 1<<6:
		l = []byte{byte(n)}
	case n+1 < 1<<12:
		n++
		l = []byte{0x40 | byte(n&15), byte(n >> 4)}
	default:
		n += 2
		l = []byte{0x80 | byte(n&15), byte(n >> 4), byte(n >> 12)}
	}
	return bytes.Join([][]byte{op, l, b}, nil)
}

func amlDword(v uint32) []byte { return binary.LittleEndian.AppendUint32([]byte{0x0c}, v) }
func amlDevice(name string, body ...[]byte) []byte {
	return amlPkg([]byte{0x5b, 0x82}, amlName(name), bytes.Join(body, nil))
}
func amlScope(path string, body ...[]byte) []byte {
	return amlPkg([]byte{0x10}, amlName(path), bytes.Join(body, nil))
}
func amlMethod(name string, args byte, body ...[]byte) []byte {
	return amlPkg([]byte{0x14}, amlName(name), []byte{args}, bytes.Join(body, nil))
}
func amlNamed(name string, v []byte) []byte { return append(append([]byte{8}, amlName(name)...), v...) }
func amlStr(s string) []byte                { return append(append([]byte{0x0d}, s...), 0) }
func amlRet(v []byte) []byte                { return append([]byte{0xa4}, v...) }

var isDarwin = append([]byte("_OSI"), amlStr("Darwin")...)

// onDarwin returns yes under macOS and no elsewhere.
func onDarwin(yes, no []byte) []byte {
	return append(amlPkg([]byte{0xa0}, isDarwin, amlRet(yes)), amlRet(no)...)
}

func amlTable(id string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	h := make([]byte, 36)
	copy(h, "SSDT")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(b)))
	h[8] = 2
	copy(h[10:16], "HKFIX\x00")
	copy(h[16:24], id)
	h[24] = 1
	copy(h[28:32], "HKFX")
	h[32] = 1
	return amlSum(append(h, b...))
}

// amlSum corrects a table's checksum.
func amlSum(t []byte) []byte {
	t[9] = 0
	var s byte
	for _, c := range t {
		s += c
	}
	t[9] = -s
	return t
}

var yes, no = []byte{0x0a, 0x0f}, []byte{0}

// ssdtEC makes the "EC" device macOS looks for. On desktops the board's own
// controllers are switched off for macOS, because its laptop driver would
// attach to them. patches rename their _STA so ours can take its place.
func (m *acpiMap) ssdtEC(laptop bool) (table []byte, patches []dict) {
	at := m.lpc()
	if at == "" {
		at = `\_SB`
	}
	var body [][]byte
	have := false
	for _, o := range m.hid("PNP0C09") {
		if strings.HasSuffix(o.Path, ".EC") {
			if have = true; laptop {
				return nil, nil // named the way macOS wants already
			}
		}
		if laptop {
			continue
		}
		other := yes
		if sta := m.get(o.Path + "._STA"); sta != nil {
			patches = append(patches, m.renameIn(o, *sta, "_STA", "XSTA"))
			other = amlName(o.Path + ".XSTA")
		}
		body = append(body, amlScope(o.Path, amlMethod("_STA", 0, onDarwin(no, other))))
	}
	if !have && m.get(at+".EC") == nil {
		body = append(body, amlScope(at, amlDevice("EC", amlNamed("_HID", amlStr("ACID0001")), amlMethod("_STA", 0, onDarwin(yes, no)))))
	}
	if len(body) == 0 {
		return nil, nil
	}
	return amlTable("EC", body...), patches
}

// renameIn renames one object inside a device, by its exact position there.
func (m *acpiMap) renameIn(dev, o acpiObj, from, to string) dict {
	t := m.Tables[o.Table]
	at := o.Start + bytes.Index(t[o.Start:o.End], []byte(from))
	skip := bytes.Count(t[dev.Start:at], []byte(from))
	return acpiPatch(fmt.Sprintf("%s: %s to %s", dev.Path, from, to), from, to, dict{"Base": dev.Path, "Count": uint64(1), "Skip": uint64(skip),
		"TableSignature": append([]byte{}, t[:4]...)})
}

func acpiPatch(comment, find, replace string, more dict) dict {
	d := dict{"Base": "", "BaseSkip": uint64(0), "Comment": "HackFix: " + comment, "Count": uint64(0), "Enabled": true, "Find": []byte(find),
		"Limit": uint64(0), "Mask": []byte{}, "OemTableId": []byte{}, "Replace": []byte(replace), "ReplaceMask": []byte{}, "Skip": uint64(0),
		"TableLength": uint64(0), "TableSignature": []byte{}}
	for k, v := range more {
		d[k] = v
	}
	return d
}

// ssdtRTC gives macOS the classic clock it needs, on boards that hide it
// behind the newer AWAC one.
func (m *acpiMap) ssdtRTC() []byte {
	awac, rtc := m.hid("ACPI000E"), m.hid("PNP0B00")
	switch {
	case len(m.Tables) == 0:
		return nil
	case m.get(`\STAS`) != nil && (len(awac) > 0 || len(rtc) > 0):
		set := append([]byte{0x70, 1}, amlName(`\STAS`)...)
		if m.get(`\_INI`) != nil {
			return amlTable("NOAWAC", amlPkg([]byte{0xa0}, isDarwin, set))
		}
		return amlTable("NOAWAC", amlScope(`\`, amlMethod("_INI", 0, amlPkg([]byte{0xa0}, isDarwin, set))))
	case len(rtc) == 0 && m.lpc() != "":
		// IO 0x70 length 8, IRQ 8
		crs := []byte{0x47, 1, 0x70, 0, 0x70, 0, 1, 8, 0x22, 0, 1, 0x79, 0}
		return amlTable("RTC0", amlScope(m.lpc(), amlDevice("RTC0", amlNamed("_HID", amlDword(0x000bd041)),
			amlNamed("_CRS", amlPkg([]byte{0x11}, []byte{0x0a, byte(len(crs))}, crs)), amlMethod("_STA", 0, onDarwin(yes, no)))))
	}
	return nil
}

// ssdtIMEI adds the management engine device that Ivy and Sandy Bridge
// graphics need, when the firmware does not describe it.
func (m *acpiMap) ssdtIMEI() []byte {
	if m.pciRoot() == "" || m.child(0x160000) != "" {
		return nil
	}
	return amlTable("IMEI", amlScope(m.pciRoot(), amlDevice("IMEI", amlNamed("_ADR", amlDword(0x160000)))))
}

// ssdtPMC describes the memory of 300-series boards' NVRAM chip.
func (m *acpiMap) ssdtPMC() []byte {
	at := m.lpc()
	if at == "" {
		return pmcAML
	}
	crs := []byte{0x86, 9, 0, 1, 0, 0, 0, 0xfe, 0, 0, 1, 0, 0x79, 0}
	return amlTable("PMCR", amlScope(at, amlDevice("PMCR", amlNamed("_HID", amlDword(0x76980106)),
		amlMethod("_STA", 0, onDarwin([]byte{0x0a, 0x0b}, no)), amlNamed("_CRS", amlPkg([]byte{0x11}, []byte{0x0a, byte(len(crs))}, crs)))))
}

// ssdtPlug turns on Apple's CPU power management on Intel processors.
// ssdtCPU covers firmware that lists no processor objects of the older kind.
func (m *acpiMap) ssdtPlug(threads int) []byte {
	if len(m.Tables) == 0 {
		return plugAML
	}
	if c := m.cpu(); c != "" {
		return amlTable("PLUG", amlScope(c, amlPkg([]byte{0xa0}, isDarwin, plugDSM())))
	}
	return m.ssdtCPU(threads, true)
}

func plugDSM() []byte {
	return amlMethod("_DSM", 4, amlPkg([]byte{0xa0}, []byte{0x93, 0x6a, 0}, amlRet(amlPkg([]byte{0x11}, []byte{1, 3}))),
		amlRet(amlPkg([]byte{0x12}, []byte{2}, amlStr("plugin-type"), []byte{1})))
}

// cpu is the path of the first processor object of the older kind, which is
// the only kind macOS starts its cores from.
func (m *acpiMap) cpu() string {
	for _, o := range m.Objs {
		if o.Kind == "cpu" {
			return o.Path
		}
	}
	return ""
}

// ssdtCPU lists the processor's threads the older way for macOS, on boards
// that only have the newer kind: AMD B550 and later, and Intel 12th gen on.
func (m *acpiMap) ssdtCPU(threads int, plug bool) []byte {
	if threads < 1 || threads > 255 {
		return nil
	}
	pre := "CP"
	if m.get(`\_SB.CP00`) != nil {
		pre = "HF"
	}
	var body [][]byte
	for i := range threads {
		c := [][]byte{amlName(fmt.Sprintf("%s%02X", pre, i)), {byte(i), 0x10, 5, 0, 0, 6}, amlNamed("_HID", amlStr("ACPI0007")),
			amlNamed("_UID", []byte{0x0a, byte(i)}), amlMethod("_STA", 0, onDarwin(yes, no))}
		if plug && i == 0 {
			c = append(c, plugDSM())
		}
		body = append(body, amlPkg([]byte{0x5b, 0x83}, c...))
	}
	return amlTable("CPUS", amlScope(`\_SB`, body...))
}

// ssdtPNLF is the backlight table, pointed at this machine's names for the
// PCI bus and the graphics device.
func ssdtPNLF(gpu string) []byte {
	seg := strings.Split(strings.TrimPrefix(gpu, `\`), ".")
	if len(seg) != 3 || seg[0] != "_SB" {
		return pnlfAML
	}
	return amlSum(bytes.ReplaceAll(bytes.Clone(pnlfAML), []byte("PCI0GFX0"), append(amlSeg(seg[1]), amlSeg(seg[2])...)))
}
