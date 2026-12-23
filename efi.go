package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"howett.net/plist"
)

//go:embed data/SSDT-PNLF.aml
var pnlfAML []byte

const bootGUID = "7C436110-AB2A-4BBB-A880-FE41995C9F82"

type dict = map[string]any

// Stage is a working copy of EFI/OC that fixes are applied to.
type Stage struct {
	Dir     string // .../OC
	Cfg     dict
	Darwin  int
	F       *Facts
	Store   *Store
	Changed map[string]bool // paths relative to OC
	Log     []T
}

func readPlist(path string) (dict, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d dict
	if _, err := plist.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return d, nil
}

func openStage(dir string, darwin int, st *Store) (*Stage, error) {
	c, err := readPlist(filepath.Join(dir, "config.plist"))
	if err != nil {
		return nil, err
	}
	return &Stage{Dir: dir, Cfg: c, Darwin: darwin, F: &Facts{Darwin: darwin}, Store: st, Changed: map[string]bool{}}, nil
}

func (s *Stage) say(ar, en string, a ...any) {
	m := T{fmt.Sprintf(ar, a...), fmt.Sprintf(en, a...)}
	if !slices.Contains(s.Log, m) {
		s.Log = append(s.Log, m)
	}
}

func sub(d dict, keys ...string) dict {
	for _, k := range keys {
		n, ok := d[k].(dict)
		if !ok {
			n = dict{}
			d[k] = n
		}
		d = n
	}
	return d
}

func str(d dict, k string) string { v, _ := d[k].(string); return v }
func on(d dict) bool              { v, _ := d["Enabled"].(bool); return v }

func entries(d dict, k string) []dict {
	var out []dict
	l, _ := d[k].([]any)
	for _, e := range l {
		if m, ok := e.(dict); ok {
			out = append(out, m)
		}
	}
	return out
}

func setEntries(d dict, k string, l []dict) {
	a := make([]any, len(l))
	for i := range l {
		a[i] = l[i]
	}
	d[k] = a
}

func (s *Stage) kexts() []dict { return entries(sub(s.Cfg, "Kernel"), "Add") }

func parseVer(v string) [3]int {
	var o [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		o[i], _ = strconv.Atoi(p)
	}
	return o
}

func cmpv(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			return a[i] - b[i]
		}
	}
	return 0
}

// active tells whether OpenCore would inject this entry on the running macOS.
func (s *Stage) active(e dict) bool {
	if !on(e) {
		return false
	}
	if m := str(e, "MinKernel"); m != "" && cmpv(parseVer(m), [3]int{s.Darwin, 99, 99}) > 0 {
		return false
	}
	if m := str(e, "MaxKernel"); m != "" && cmpv(parseVer(m), [3]int{s.Darwin, 0, 0}) < 0 {
		return false
	}
	return true
}

func (s *Stage) hasKext(name string) bool {
	for _, e := range s.kexts() {
		if strings.EqualFold(str(e, "BundlePath"), name) && s.active(e) {
			return true
		}
	}
	return false
}

func kextEntry(ocDir, bundle string) (dict, error) {
	info, err := readPlist(filepath.Join(ocDir, "Kexts", bundle, "Contents/Info.plist"))
	if err != nil {
		return nil, err
	}
	exe := str(info, "CFBundleExecutable")
	if exe != "" {
		exe = "Contents/MacOS/" + exe
		if _, err := os.Stat(filepath.Join(ocDir, "Kexts", bundle, exe)); err != nil {
			exe = ""
		}
	}
	return dict{"Arch": "Any", "BundlePath": bundle, "Comment": "Added by HackFix", "Enabled": true,
		"ExecutablePath": exe, "MaxKernel": "", "MinKernel": "", "PlistPath": "Contents/Info.plist"}, nil
}

// addKext makes sure a kext is present and active. plugins are bundles
// inside it that must also be injected.
func (s *Stage) addKext(name string, plugins ...string) error {
	_, missing := os.Stat(filepath.Join(s.Dir, "Kexts", name, "Contents/Info.plist"))
	if missing == nil && s.hasKext(name) {
		s.say("%s موجود ومتفعّل بالفعل", "%s is already there and enabled", name)
	} else {
		if missing != nil {
			if err := s.Store.Fetch(name, filepath.Join(s.Dir, "Kexts")); err != nil {
				return err
			}
			s.Changed["Kexts/"+name] = true
		}
		if err := s.enableEntry(name); err != nil {
			return err
		}
		s.say("إضافة %s", "Add %s", name)
	}
	for _, p := range plugins {
		b := name + "/Contents/PlugIns/" + p
		if _, err := os.Stat(filepath.Join(s.Dir, "Kexts", b)); err != nil || s.hasKext(b) {
			continue
		}
		if err := s.enableEntry(b); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stage) enableEntry(bundle string) error {
	l := s.kexts()
	for _, e := range l {
		if strings.EqualFold(str(e, "BundlePath"), bundle) {
			e["Enabled"] = true
			if !s.active(e) {
				e["MinKernel"], e["MaxKernel"] = "", ""
			}
			return nil
		}
	}
	e, err := kextEntry(s.Dir, bundle)
	if err != nil {
		return err
	}
	setEntries(sub(s.Cfg, "Kernel"), "Add", append(l, e))
	return nil
}

func (s *Stage) addSSDT(name string, data []byte) error {
	l := entries(sub(s.Cfg, "ACPI"), "Add")
	p := filepath.Join(s.Dir, "ACPI", name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(p); err != nil {
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
		s.Changed["ACPI/"+name] = true
	}
	for _, e := range l {
		if strings.EqualFold(str(e, "Path"), name) {
			if on(e) {
				s.say("%s موجود بالفعل", "%s is already there", name)
			} else {
				e["Enabled"] = true
				s.say("تفعيل %s", "Enable %s", name)
			}
			return nil
		}
	}
	setEntries(sub(s.Cfg, "ACPI"), "Add", append(l, dict{"Comment": "Added by HackFix", "Enabled": true, "Path": name}))
	s.say("إضافة %s", "Add %s", name)
	return nil
}

func (s *Stage) bootArgs() []string {
	return strings.Fields(str(sub(s.Cfg, "NVRAM", "Add", bootGUID), "boot-args"))
}

// setBootArgs removes tokens matching drop and appends add.
func (s *Stage) setBootArgs(drop func(string) bool, add ...string) {
	var out []string
	for _, a := range s.bootArgs() {
		if !drop(a) {
			out = append(out, a)
		}
	}
	was, out := s.bootArgs(), append(out, add...)
	v := strings.Join(out, " ")
	if slices.Equal(slices.Sorted(slices.Values(was)), slices.Sorted(slices.Values(out))) {
		if len(add) == 0 {
			return
		}
		v = strings.Join(was, " ") // the order means nothing, so leave it
	}
	sub(s.Cfg, "NVRAM", "Add", bootGUID)["boot-args"] = v
	// OpenCore keeps an existing NVRAM value unless it is also listed in Delete.
	del := sub(s.Cfg, "NVRAM", "Delete")
	l, _ := del[bootGUID].([]any)
	found := false
	for _, x := range l {
		found = found || x == "boot-args"
	}
	if !found {
		del[bootGUID] = append(l, "boot-args")
	}
}

// repair disables entries whose files are missing and duplicates, and puts
// kexts in dependency order. OpenCore can refuse to boot on any of these.
func (s *Stage) repair() {
	l := s.kexts()
	type info struct {
		id   string
		deps []string
	}
	meta := map[int]info{}
	seen, provided := map[string]bool{}, map[string]bool{}
	for i, e := range l {
		if !on(e) {
			continue
		}
		b := str(e, "BundlePath")
		root := filepath.Join(s.Dir, "Kexts", b)
		pl := str(e, "PlistPath")
		if pl == "" {
			pl = "Contents/Info.plist"
		}
		p, err := readPlist(filepath.Join(root, pl))
		if exe := str(e, "ExecutablePath"); err == nil && exe != "" {
			_, err = os.Stat(filepath.Join(root, exe))
		}
		if err != nil {
			e["Enabled"] = false
			s.say("تعطيل %s لأن ملفاته ناقصة أو تالفة", "Disable %s, its files are missing or damaged", b)
			continue
		}
		id := str(p, "CFBundleIdentifier")
		key := strings.Join([]string{id, str(e, "MinKernel"), str(e, "MaxKernel"), str(e, "Arch")}, "|")
		if id != "" && seen[key] {
			e["Enabled"] = false
			s.say("تعطيل النسخة المكررة %s", "Disable duplicate %s", b)
			continue
		}
		seen[key], provided[id] = true, true
		m := info{id: id}
		libs, _ := p["OSBundleLibraries"].(dict)
		for k := range libs {
			m.deps = append(m.deps, k)
		}
		meta[i] = m
	}
	var order []int
	used, emitted := map[int]bool{}, map[string]bool{}
	for len(order) < len(l) {
		pick, first := -1, -1
		for i := range l {
			if used[i] {
				continue
			}
			if first < 0 {
				first = i
			}
			ok := true
			for _, d := range meta[i].deps {
				if provided[d] && !emitted[d] && d != meta[i].id {
					ok = false
				}
			}
			if ok {
				pick = i
				break
			}
		}
		if pick < 0 { // dependency cycle: keep the original order
			pick = first
		}
		used[pick] = true
		emitted[meta[pick].id] = true
		order = append(order, pick)
	}
	if !sort.IntsAreSorted(order) {
		n := make([]dict, len(l))
		for i, j := range order {
			n[i] = l[j]
		}
		setEntries(sub(s.Cfg, "Kernel"), "Add", n)
		s.say("ترتيب الكيكستات حسب اعتمادها على بعض", "Put kexts in dependency order")
	}
	for _, e := range entries(sub(s.Cfg, "ACPI"), "Add") {
		if on(e) {
			if _, err := os.Stat(filepath.Join(s.Dir, "ACPI", str(e, "Path"))); err != nil {
				e["Enabled"] = false
				s.say("تعطيل %s لأن ملفه ناقص", "Disable %s, its file is missing", str(e, "Path"))
			}
		}
	}
}

// blockers are problems this app cannot repair; nothing is written while any exist.
func (s *Stage) blockers() []T {
	var out []T
	add := func(ar, en string, a ...any) { out = append(out, T{fmt.Sprintf(ar, a...), fmt.Sprintf(en, a...)}) }
	for _, k := range []string{"ACPI", "Booter", "DeviceProperties", "Kernel", "Misc", "NVRAM", "PlatformInfo", "UEFI"} {
		if _, ok := s.Cfg[k].(dict); !ok {
			add("قسم %s ناقص من config.plist", "config.plist has no %s section", k)
		}
	}
	if u, ok := s.Cfg["UEFI"].(dict); ok {
		for _, e := range entries(u, "Drivers") {
			if on(e) {
				if _, err := os.Stat(filepath.Join(s.Dir, "Drivers", str(e, "Path"))); err != nil {
					add("الدرايفر %s ناقص", "Driver %s is missing", str(e, "Path"))
				}
			}
		}
	}
	return out
}

// repairable lists what repair() would change, without changing anything.
func (s *Stage) repairable() []T {
	p := &Stage{Dir: s.Dir, Cfg: clone(s.Cfg).(dict), Darwin: s.Darwin, Changed: map[string]bool{}}
	p.repair()
	return p.Log
}

func clone(v any) any {
	switch x := v.(type) {
	case dict:
		o := dict{}
		for k, e := range x {
			o[k] = clone(e)
		}
		return o
	case []any:
		o := make([]any, len(x))
		for i := range x {
			o[i] = clone(x[i])
		}
		return o
	}
	return v
}

// save writes config.plist and proves it reads back identically.
func (s *Stage) save() error {
	b, err := plist.MarshalIndent(s.Cfg, plist.XMLFormat, "\t")
	if err != nil {
		return err
	}
	var back dict
	if _, err := plist.Unmarshal(b, &back); err != nil {
		return err
	}
	if !same(back, s.Cfg) {
		return errors.New("config.plist did not survive a round trip; nothing was written")
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "config.plist"), b, 0o644); err != nil {
		return err
	}
	s.Changed["config.plist"] = true
	return nil
}

func same(a, b any) bool {
	switch x := a.(type) {
	case dict:
		y, ok := b.(dict)
		if !ok || len(x) != len(y) {
			return false
		}
		for k := range x {
			if !same(x[k], y[k]) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !same(x[i], y[i]) {
				return false
			}
		}
		return true
	case []byte:
		y, ok := b.([]byte)
		return ok && string(x) == string(y)
	}
	return reflect.DeepEqual(a, b)
}

// list returns changed paths with config.plist last.
func (s *Stage) list() []string {
	out := []string{}
	for k := range s.Changed {
		if k != "config.plist" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	if s.Changed["config.plist"] {
		out = append(out, "config.plist")
	}
	return out
}

// diffTrees lists Kexts/ACPI items and config.plist in a that differ from b,
// for restoring a backup.
func diffTrees(a, b string) ([]string, error) {
	out := []string{}
	for _, d := range []string{"ACPI", "Kexts"} {
		es, err := os.ReadDir(filepath.Join(a, d))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, e := range es {
			r := d + "/" + e.Name()
			if !treeEqual(filepath.Join(a, r), filepath.Join(b, r)) {
				out = append(out, r)
			}
		}
	}
	if !treeEqual(filepath.Join(a, "config.plist"), filepath.Join(b, "config.plist")) {
		out = append(out, "config.plist")
	}
	return out, nil
}

func treeEqual(a, b string) bool {
	read := func(root string) map[string]string {
		m := map[string]string{}
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				m["!"+p] = "err"
				return nil
			}
			if !d.IsDir() {
				rel, _ := filepath.Rel(root, p)
				c, _ := os.ReadFile(p)
				m[rel] = string(c)
			}
			return nil
		})
		return m
	}
	return reflect.DeepEqual(read(a), read(b))
}

// EFIPart is one EFI system partition.
type EFIPart struct {
	Dev    string `json:"dev"`
	UUID   string `json:"uuid"`
	Disk   string `json:"disk"`
	Booted bool   `json:"booted"`
	Inside bool   `json:"inside"` // a real EFI partition on an internal disk
}

var gptRe = regexp.MustCompile(`GPT,([0-9A-Fa-f-]{36})`)
var devRe = regexp.MustCompile(`^disk\d+(s\d+)?$`)

type volume struct{ Content, DeviceIdentifier, DiskUUID, VolumeUUID, VolumeName string }

func (v volume) id() string {
	if v.DiskUUID != "" {
		return v.DiskUUID
	}
	return v.VolumeUUID
}

// A USB drive made on Windows has no EFI partition: OpenCore sits on its
// ordinary FAT volume, which usually has an MBR and so no partition UUID.
var fatTypes = []string{"Windows_FAT_32", "DOS_FAT_32", "Windows_FAT_16", "DOS_FAT_16", "Microsoft Basic Data"}

func listEFI(r Runner) []EFIPart {
	var d struct {
		AllDisksAndPartitions []struct {
			DeviceIdentifier, VolumeUUID, VolumeName, MountPoint string
			Partitions                                           []volume
		}
	}
	plist.Unmarshal([]byte(r.Out("diskutil-list", "diskutil", "list", "-plist")), &d)
	path := r.Out("nv-boot-path", "nvram", ocGUID+":boot-path")
	boot := ""
	if m := gptRe.FindStringSubmatch(path); m != nil {
		boot = m[1]
	}
	out, sticks := []EFIPart{}, []int{}
	for _, dk := range d.AllDisksAndPartitions {
		if len(dk.Partitions) == 0 && dk.MountPoint != "" && dk.VolumeName != "" {
			// a drive without a partition table
			dk.Partitions = []volume{{Content: fatTypes[0], DeviceIdentifier: dk.DeviceIdentifier, VolumeUUID: dk.VolumeUUID, VolumeName: dk.VolumeName}}
		}
		var inf struct {
			MediaName string
			Internal  bool
		}
		asked := false
		for _, p := range dk.Partitions {
			isBoot := boot != "" && strings.EqualFold(boot, p.DiskUUID)
			fat := slices.Contains(fatTypes, p.Content)
			if (p.Content != "EFI" && !isBoot && !fat) || !devRe.MatchString(p.DeviceIdentifier) {
				continue
			}
			if !asked {
				asked = true
				plist.Unmarshal([]byte(r.Out("diskutil-info-"+dk.DeviceIdentifier, "diskutil", "info", "-plist", dk.DeviceIdentifier)), &inf)
			}
			if fat && !isBoot && (inf.Internal || p.id() == "") {
				continue
			}
			name := inf.MediaName
			if !inf.Internal {
				name += " (USB)"
			}
			if fat {
				name = p.VolumeName + " · " + name
				if p.DiskUUID == "" {
					sticks = append(sticks, len(out))
				}
			}
			out = append(out, EFIPart{p.DeviceIdentifier, p.id(), name, isBoot, p.Content == "EFI" && inf.Internal})
		}
	}
	// An MBR drive cannot be matched by UUID; the only one plugged in is it.
	if boot == "" && strings.Contains(path, "MBR,") && len(sticks) == 1 {
		out[sticks[0]].Booted = true
	}
	return out
}
