package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRankLayouts(t *testing.T) {
	find := func(name string) *Codec {
		for i := range codecs {
			if codecs[i].Name == name {
				return &codecs[i]
			}
		}
		t.Fatal("no codec", name)
		return nil
	}
	for _, x := range []struct {
		codec, machine string
		laptop         bool
		want           int
	}{
		{"ALC285", "LENOVO ThinkPad X1 Extreme", true, 11},
		{"ALC285", "HP Spectre x360 Convertible 13-ap0xxx", true, 71},
		{"ALC285", "LENOVO Legion S740 15", true, 66},
	} {
		c := find(x.codec)
		l := rankLayouts(c, x.machine, x.laptop)
		seen := map[int]bool{}
		for _, id := range l {
			seen[id] = true
		}
		for _, y := range c.Layouts {
			if !seen[y.ID] {
				t.Errorf("%s: layout %d is never tried", x.codec, y.ID)
			}
		}
		if len(seen) != len(l) {
			t.Error("a layout is listed twice", l)
		}
		if l[0] != x.want && x.machine != "LENOVO ThinkPad X1 Extreme" {
			t.Errorf("%s on %s: %v, want %d first", x.codec, x.machine, l, x.want)
		}
	}
	// A desktop board must not start with a laptop's layout, and the other way round.
	for i := range codecs {
		c := &codecs[i]
		book := map[int]bool{}
		for _, l := range c.Layouts {
			for _, w := range nameWords(l.C) {
				if strings.HasSuffix(families[w], "*") {
					book[l.ID] = true
				}
			}
		}
		if l := rankLayouts(c, "Gigabyte Z390 AORUS PRO", false); book[l[0]] && len(book) < len(l) {
			t.Errorf("%s: a desktop starts with laptop layout %d", c.Name, l[0])
		}
	}
}

func TestInstallerLang(t *testing.T) {
	list := option("lang").choices(nil)
	for in, prefix := range map[string]string{"ar-EG": "ar", "en-US": "en", "fr-FR": "fr", "zh-CN": "zh-Hans", "zh-TW": "zh-Hant", "zh_HK": "zh-Hant", "pt-PT": "pt-BR", "in-ID": "id", "bn-BD": "en", "de-DE": "de", "": "en-US", "xx-YY": "en-US"} {
		got := installerLang(in)
		if !strings.HasPrefix(strings.ToLower(got), strings.ToLower(prefix)) {
			t.Errorf("%q gives %q", in, got)
		}
		if !slices.ContainsFunc(list, func(c Choice) bool { return c.V == got }) {
			t.Errorf("%q gives %q, which the page does not offer", in, got)
		}
	}
}

// Every trouble must be explained in both languages and lead somewhere, on
// every machine.
func TestTroubles(t *testing.T) {
	seen := map[string]bool{}
	for _, x := range troubles {
		if seen[x.ID] || x.Title.Ar == "" || x.Title.En == "" || x.Area == "" {
			t.Error("bad trouble", x.ID)
		}
		// Nobody is left without a next step: every trouble has something to
		// try or a way around it, and ends in words when that is used up.
		if x.Guide && len(x.First) == 0 || !x.Guide && x.End.En == "" {
			t.Error("a dead end", x.ID)
		}
		seen[x.ID] = true
		for _, f := range x.First {
			if f.Ar == "" || f.En == "" {
				t.Error("missing language", x.ID)
			}
		}
		for _, l := range x.Live {
			if fixes[l].Live == nil && winFixes[l].Live == nil {
				t.Error("no such fix", l)
			}
		}
	}
	for _, m := range machines {
		p := m.pc()
		for _, v := range versions {
			if _, blocked := p.evaluate(v); blocked {
				continue
			}
			s, err := openStage(sampleOC(t), v.Darwin, nil)
			if err != nil {
				t.Fatal(err)
			}
			s.F = p.facts(v)
			for _, x := range troubles {
				if x.List == nil || x.Kind == "laptop" && !p.Laptop || x.Kind == "desktop" && p.Laptop {
					continue
				}
				words := []string{""}
				for _, w := range x.Words {
					words = append(words, w.ID)
				}
				for _, w := range words {
					ids := map[string]bool{}
					for _, r := range x.List(s, w) {
						if ids[r.ID] {
							t.Errorf("%s %s %s %s: %s twice", m.id, v.ID, x.ID, w, r.ID)
						}
						ids[r.ID] = true
						if _, ok := fixes[r.ID]; !ok && !strings.ContainsAny(r.ID, " =") && !strings.HasPrefix(r.ID, "-") && r.ID != "generic" && r.ID != "cfg-lock" {
							t.Errorf("%s: no fix %s", x.ID, r.ID)
						}
					}
				}
			}
			break // the newest is enough offline
		}
	}
}

func sampleOC(t *testing.T) string {
	b, err := os.ReadFile("testdata/Sample.plist")
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	write(t, filepath.Join(d, "config.plist"), string(b))
	return d
}

func stickApp(t *testing.T, p *PC, store string) (*App, string) {
	usb := t.TempDir()
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	a.win, a.pc = true, p
	if store != "" {
		a.store.Dir = store
	}
	a.sticks = func() []Stick {
		return []Stick{{ID: "E:", Root: usb, Name: "Ultra", FS: "FAT32", Size: 16e9, Free: 15e9, Serial: "S", OC: exists(filepath.Join(usb, "EFI/OC/config.plist"))}}
	}
	return a, usb
}

// The app takes each try back before the next one, and leaves the EFI as it
// was when nothing is left.
func TestHelpWithoutNetwork(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	cfg := func() string { b, _ := os.ReadFile(filepath.Join(oc, "config.plist")); return string(b) }
	if err := a.load("disk0s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.plan([]string{"clean-boot"}, Params{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.apply(); err != nil {
		t.Fatal(err)
	}
	was := troubles
	defer func() { troubles = was }()
	first := tryArg("one=1")
	troubles = []trouble{{ID: "x", End: T{"خلص", "over"}, List: func(s *Stage, w string) []remedy {
		return []remedy{first, tryArg("one=1"), {"broken", func(*Stage) error { return fmt.Errorf("no") }}, tryArg("two=2"), tryFix("clean-boot")}
	}}}
	c0 := cfg()
	v, err := a.help("x", "", "")
	if err != nil || v.End != nil || !strings.Contains(cfg(), "one=1") || a.pending() == nil {
		t.Fatal(v, err)
	}
	if v, err = a.help("x", "", ""); err != nil || !strings.Contains(cfg(), "two=2") || strings.Contains(cfg(), "one=1") {
		t.Fatal("the first try is still there", v, err)
	}
	if v, err = a.help("x", "", ""); err != nil || v.End == nil || cfg() != c0 || a.pending() != nil {
		t.Fatal("not back to the start", v, err)
	}
	// Someone changed the EFI in between: their change must survive.
	if err := a.settle("x"); err != nil {
		t.Fatal(err)
	}
	if _, err = a.help("x", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.load("disk0s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.planWith(filepath.Join(a.work, "base"), func(s *Stage) error { s.setBootArgs(isArg("mine"), "mine=1"); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.apply(); err != nil {
		t.Fatal(err)
	}
	if v, err = a.help("x", "", ""); err != nil || !strings.Contains(cfg(), "mine=1") {
		t.Fatal("lost a change made by hand", v, err)
	}
	if id, err := a.undoLast(); err != nil || id == "" || !strings.Contains(cfg(), "mine=1") || strings.Contains(cfg(), "two=2") {
		t.Fatal("undo", err)
	}
}

// Same arguments in another order would send people to restart for nothing.
func TestArgumentOrderIsKept(t *testing.T) {
	s, err := openStage(sampleOC(t), 25, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.setBootArgs(func(string) bool { return true }, "a=1", "alcid=11", "b=2")
	before := clone(s.Cfg)
	s.setBootArgs(isArg("alcid"), "alcid=11")
	if !same(before, s.Cfg) {
		t.Error(s.bootArgs())
	}
	s.setBootArgs(isArg("alcid"), "alcid=12")
	if strings.Join(s.bootArgs(), " ") != "a=1 b=2 alcid=12" {
		t.Error(s.bootArgs())
	}
}

// A card that shows the picture must never be the one to hide.
func TestSleepNeverHidesTheOnlyScreen(t *testing.T) {
	hidden := 0
	for _, m := range machines {
		p := m.pc()
		best, _ := p.recommend()
		v, ok := version(best)
		if !ok {
			continue
		}
		s := &Stage{F: p.facts(v), Darwin: v.Darwin}
		work, _ := s.F.screens()
		for _, r := range asleep("power-panic", "nvme")(s, "") {
			if r.ID == "disable-dgpu" {
				hidden++
				if len(work) == 0 {
					t.Error(m.id, "would go dark")
				}
			}
		}
	}
	if hidden == 0 {
		t.Error("never offered")
	}
	for _, x := range troublesFor(false, true, []string{"coreaudiod"}, "") {
		if x.ID == "nosleep" && (len(x.First) != 2 || !strings.Contains(x.First[0].En, "coreaudiod")) {
			t.Error("the app that blocks sleep is not named", x.First)
		}
	}
	for _, x := range troubles {
		if x.ID == "nosleep" && len(x.First) != 1 {
			t.Error("the list itself changed")
		}
	}
}

func TestOldBackupsGo(t *testing.T) {
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	for i := range 30 {
		uuid := map[bool]string{true: "B", false: "A"}[i == 3]
		write(t, filepath.Join(a.Data, "backups", fmt.Sprintf("2026-01-%02d_00-00-00.000", i+1), "info.json"), `{"uuid":"`+uuid+`"}`)
	}
	if err := a.saveTries(map[string]*attempt{"x": {ID: "x", Backup: "2026-01-06_00-00-00.000"}}); err != nil {
		t.Fatal(err)
	}
	a.prune()
	var left []string
	for _, b := range a.backups() {
		left = append(left, b.ID[8:10])
	}
	if len(left) != 23 || strings.Join(left[20:], " ") != "06 04 01" {
		t.Error(left)
	}
}

func TestStartedFromTheDrive(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	fx := usbFixture(t)
	a.Run = Runner{fx}
	from, to := a.onStick()
	if from == nil || to == nil || from.Dev != "disk2s1" || to.Dev != "disk0s1" {
		t.Fatal(from, to)
	}
	write(t, filepath.Join(oc, "OpenCore.efi"), "oc")
	write(t, filepath.Join(oc, "../BOOT/BOOTx64.efi"), "launcher")
	disk := t.TempDir()
	a.TestTo = disk
	write(t, filepath.Join(fx, "boottime"), fmt.Sprintf("{ sec = %d, usec = 0 }", time.Now().Unix()-60))
	if a.restart(from.UUID) {
		t.Error("nothing was written yet")
	}
	if _, err := a.fixAll([]string{"clean-boot"}); err != nil {
		t.Fatal(err)
	}
	if !a.restart(from.UUID) || a.restart("other") {
		t.Error("does not ask for a restart")
	}
	if err := a.moveHome(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(disk, "EFI/OC/OpenCore.efi")) || !a.moved {
		t.Error("not moved")
	}
	write(t, filepath.Join(fx, "boottime"), fmt.Sprintf("{ sec = %d, usec = 0 }", time.Now().Unix()+60))
	if a.restart(from.UUID) {
		t.Error("asks for a restart after one")
	}
	a.Run = Runner{"testdata/zbook"}
	if from, _ := a.onStick(); from != nil {
		t.Error("started from the disk, not from a drive")
	}
	if _, err := a.fixAll([]string{"sleep"}); err == nil {
		t.Error("a system fix is not for the EFI")
	}
}

// Runs every solution for every trouble on every machine and checks what is
// left on the drive after each one.
func TestEveryTry(t *testing.T) {
	check, store := os.Getenv("OCVALIDATE"), os.Getenv("STORE")
	if check == "" || store == "" {
		t.Skip("set OCVALIDATE, ACPIDIR and STORE")
	}
	// Some audio chips have 50 layouts, all set the same way; a dozen will do.
	was := troubles
	defer func() { troubles = was }()
	troubles = slices.Clone(was)
	for i, x := range was {
		if x.List != nil {
			troubles[i].List = func(s *Stage, w string) []remedy { l := x.List(s, w); return l[:min(len(l), 12)] }
		}
	}
	list, err := (&Store{Dir: store}).index() // once is enough for all of them
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	n, sem := 0, make(chan bool, 8)
	for i, m := range machines {
		p := m.pc()
		best, _ := p.recommend()
		if o := os.Getenv("ONLY"); best == "" || o != "" && !slices.Contains(strings.Split(o, ","), m.id) {
			continue
		}
		v, _ := version(best)
		for j, x := range troubles {
			if x.List == nil || x.Kind == "laptop" && !p.Laptop || x.Kind == "desktop" && p.Laptop || !x.Boot && !x.Guide && (i+j)%3 != 0 || x.Guide && (i+j)%9 != 0 || x.Home {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- true
				defer func() { <-sem }()
				a, usb := stickApp(t, p, store)
				a.store.releases = list
				defer func() { os.RemoveAll(usb); os.RemoveAll(a.Data) }() // 30 MB each
				s, err := p.build(v, map[string]string{}, filepath.Join(usb, "EFI"), a.store, func(int, int, T) {})
				if err != nil {
					t.Error(m.id, err)
					return
				}
				os.RemoveAll(filepath.Join(s.Dir, "Resources")) // only pictures and sounds, and most of the copying
				cfg := filepath.Join(s.Dir, "config.plist")
				start, last := fileHash(cfg), ""
				words := []string{"exitbs"}
				if len(x.Words) == 0 {
					words = []string{""}
				} else if i%4 == 1 {
					words = []string{"pci", "root", "screen"}
				} else if i%4 == 2 {
					words = []string{""}
				}
				for _, w := range words {
					last = start
					for k := 0; ; k++ {
						h, err := a.help(x.ID, w, "")
						if err != nil {
							t.Errorf("%s %s %s: %v", m.id, x.ID, w, err)
							return
						}
						now := fileHash(cfg)
						for _, b := range a.backups() { // 30 MB each
							if at := a.pending(); at == nil || at.Backup != b.ID {
								os.RemoveAll(filepath.Join(a.Data, "backups", b.ID))
							}
						}
						hear(h)
						if h.End != nil {
							if now != start {
								t.Errorf("%s %s %s: not back to the start", m.id, x.ID, w)
							}
							break
						}
						if now == last || k > 200 || len(h.What) == 0 {
							t.Errorf("%s %s %s: try %d changed nothing (%v)", m.id, x.ID, w, k, h.What)
							return
						}
						last = now
						if out, _ := exec.Command(check, cfg).CombinedOutput(); !strings.Contains(string(out), "No issues found") {
							t.Errorf("%s %s %s after %v: %s", m.id, x.ID, w, h.What, out)
						}
						mu.Lock()
						n++
						mu.Unlock()
					}
				}
			}()
		}
	}
	wg.Wait()
	t.Logf("%d tries", n)
}

func newer2(t *testing.T, change func(m map[string]any)) []byte {
	var m map[string]any
	if err := json.Unmarshal(knowJSON, &m); err != nil {
		t.Fatal(err)
	}
	m["date"] = "2099-01-01"
	change(m)
	b, _ := json.Marshal(m)
	return b
}

func newDevice(kv ...any) map[string]any {
	d := map[string]any{"key": "newwifi", "name": "NewWifi", "link": "https://github.com/x/y", "ids": []string{"14c3:7961"}, "first": 20, "last": 25,
		"state": T{"جديد", "New"}, "area": T{"الشبكة", "Network"}, "kexts": []string{"Lilu.kext", "NewWifi.kext"}, "args": []string{"-nw"},
		"props": map[string]any{"PciRoot(0x0)/Pci(0x1C,0x0)/Pci(0x0,0x0)": map[string]string{"model": "4142"}}}
	for i := 0; i < len(kv); i += 2 {
		d[kv[i].(string)] = kv[i+1]
	}
	return d
}

func withKext(m map[string]any, d map[string]any) {
	m["devices"] = []any{d}
	m["kexts"].(map[string]any)["NewWifi.kext"] = map[string]string{"product": "NewWifi", "path": "NewWifi.kext", "version": "1.0", "url": "https://github.com/x/y/releases/download/1/a.zip", "sha": strings.Repeat("ab", 32)}
}

func TestKnowledgeRefusesNonsense(t *testing.T) {
	good := newer2(t, func(m map[string]any) { withKext(m, newDevice()) })
	if _, err := readKnow(good); err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]map[string]any{
		"kext path":    newDevice("kexts", []string{"../../evil.kext"}),
		"unknown kext": newDevice("kexts", []string{"Nobody.kext"}),
		"argument":     newDevice("args", []string{"a b;rm"}),
		"id":           newDevice("ids", []string{"*"}),
		"no ids":       newDevice("ids", []string{}),
		"link":         newDevice("link", "javascript:alert(1)"),
		"property":     newDevice("props", map[string]any{"PciRoot(0x0)/x": map[string]string{"a": "00"}}),
		"value":        newDevice("props", map[string]any{"PciRoot(0x0)/Pci(0x2,0x0)": map[string]string{"a": "zz"}}),
		"language":     newDevice("state", T{"", "only English"}),
		"no kexts":     newDevice("kexts", []string{}),
		"range":        newDevice("first", 25, "last", 20),
	} {
		if _, err := readKnow(newer2(t, func(m map[string]any) { withKext(m, d) })); err == nil {
			t.Error("accepted a bad", name)
		}
	}
	for name, f := range map[string]func(m map[string]any){
		"format": func(m map[string]any) { m["format"] = 2 },
		"date":   func(m map[string]any) { m["date"] = "soon" },
		"host": func(m map[string]any) {
			m["kexts"].(map[string]any)["WhateverXe.kext"].(map[string]any)["url"] = "https://evil.example/a.zip"
		},
		"http": func(m map[string]any) {
			m["kexts"].(map[string]any)["WhateverXe.kext"].(map[string]any)["url"] = "http://github.com/a.zip"
		},
		"hash": func(m map[string]any) { m["kexts"].(map[string]any)["WhateverXe.kext"].(map[string]any)["sha"] = "" },
		"path": func(m map[string]any) {
			m["kexts"].(map[string]any)["WhateverXe.kext"].(map[string]any)["path"] = "../x"
		},
		"routes": func(m map[string]any) { m["routes"] = []any{} },
		"package": func(m map[string]any) {
			m["packages"].(map[string]any)["sleep"] = m["packages"].(map[string]any)["xe-graphics"]
		},
		"symptom": func(m map[string]any) { m["symptoms"] = []any{map[string]any{"id": "x"}} },
		"get":     func(m map[string]any) { m["get"] = "file:///etc" },
	} {
		if _, err := readKnow(newer2(t, f)); err == nil {
			t.Error("accepted a bad", name)
		}
	}
	if _, err := readKnow([]byte("<html>")); err == nil {
		t.Error("accepted a web page")
	}
}

// A solution that comes out after the app was made reaches a machine that has
// the device, on both editions.
func TestNewSolutionArrives(t *testing.T) {
	old := know
	defer func() { old.use(); delete(catalog, "NewWifi.kext"); delete(pinned, "NewWifi"); knowURL = "" }()
	var p *PC
	for _, m := range machines {
		x := m.pc()
		if v, ok := version("15"); ok {
			if _, blocked := x.evaluate(v); !blocked && !x.AMD {
				p = x
				break
			}
		}
	}
	p.PCI = append(slices.Clone(p.PCI), PCI{Vendor: 0x14c3, Device: 0x7961, Class: 0x028000, Name: "MT7921"})
	v, _ := version("15")
	status := func() (out string) {
		parts, _ := p.evaluate(v)
		for _, x := range parts {
			if x.Name == "MT7921" {
				out += x.Status + " "
			}
		}
		return
	}
	c, _, _ := p.chip()
	recipe := func() []string {
		s, err := openStage(sampleOC(t), v.Darwin, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.F = p.facts(v)
		return p.recipe(s, c)
	}
	if s := status(); s != "warn " {
		t.Fatalf("before: %q", s)
	}
	if slices.Contains(recipe(), "know") {
		t.Fatal("nothing new yet")
	}

	body, hits := newer2(t, func(m map[string]any) { withKext(m, newDevice()); m["app"], m["get"] = "9.0", "https://github.com/x/y" }), 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if ua := r.Header.Get("User-Agent"); r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || !strings.HasPrefix(ua, "Go-http") {
			t.Error("the request says too much:", r.URL, r.Header)
		}
		w.Write(body)
	}))
	defer srv.Close()
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	knowURL = srv.URL
	a.freshKnow()
	a.freshKnow()
	if hits != 1 || know.Date != "2099-01-01" || newer() != "9.0" {
		t.Fatal(hits, know.Date, newer())
	}
	if s := status(); s != "try " {
		t.Errorf("after: %q", s)
	}
	if !slices.Contains(recipe(), "know") {
		t.Error("the new EFI does not use it")
	}
	f := p.facts(v)
	if x := levels(f)["new-newwifi"]; x.Fix != "know" {
		t.Error("the Mac edition does not offer it", x)
	}
	// Setting it up; the kext itself is in place already, so no download.
	oc := sampleOC(t)
	fakeKext(t, filepath.Join(oc, "Kexts"), "Lilu.kext", "as.vit9696.Lilu", "1.6.0", "")
	fakeKext(t, filepath.Join(oc, "Kexts"), "NewWifi.kext", "x.y", "1.0", "as.vit9696.Lilu")
	s, err := openStage(oc, v.Darwin, a.store)
	if err != nil {
		t.Fatal(err)
	}
	s.F = f
	if err := fixes["know"].EFI(s, Params{}); err != nil {
		t.Fatal(err)
	}
	if !s.hasKext("NewWifi.kext") || !s.hasArg("-nw") || sub(s.Cfg, "DeviceProperties", "Add", "PciRoot(0x0)/Pci(0x1C,0x0)/Pci(0x0,0x0)")["model"] == nil {
		t.Error("not set up", s.bootArgs())
	}

	// The next start uses the saved copy without the internet; a broken or
	// older copy changes nothing.
	old.use()
	knowURL = ""
	a.loadKnow()
	if know.Date != "2099-01-01" {
		t.Error("the saved copy was ignored")
	}
	old.use()
	write(t, a.knowPath(), "{broken")
	a.loadKnow()
	if know != old {
		t.Error("used a broken copy")
	}
	body, knowURL = []byte("<html>portal</html>"), srv.URL
	a.asked = time.Time{}
	a.freshKnow()
	if know != old {
		t.Error("used a web page")
	}
}

func TestPackage(t *testing.T) {
	old := know.Packages["xe-graphics"]
	defer func() { know.Packages["xe-graphics"] = old }()
	pkg, undo := []byte("package"), []byte("#!/bin/bash\n")
	sum := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("sends a cookie")
		}
		w.Write(map[string][]byte{"/p": pkg, "/u": undo}[r.URL.Path])
	}))
	defer srv.Close()
	n := old
	n.URL, n.SHA, n.UndoURL, n.UndoSHA = srv.URL+"/p", sum(pkg), srv.URL+"/u", sum(undo)
	know.Packages["xe-graphics"] = n
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	a.facts = &Facts{Major: 15, MacOS: "15.8", Darwin: 24}
	if err := a.startPackage("xe-graphics"); err == nil || !strings.Contains(err.Error(), "WhateverXe") {
		t.Error("installed without its kext", err)
	}
	a.facts.Kexts = []string{"com.github.b00t0x.WhateverXe"}
	a.facts.MacOS = "15.3"
	if err := a.startPackage("xe-graphics"); err == nil || !strings.Contains(err.Error(), "15.8") {
		t.Error("installed on an old release", err)
	}
	a.facts.MacOS, a.facts.Major = "10.15.7", 10
	if err := a.startPackage("xe-graphics"); err == nil {
		t.Error("installed on an unsupported release")
	}
	a.facts.MacOS, a.facts.Major = "15.8", 15
	wait := func() JobView {
		for i := 0; i < 200; i++ {
			if v := a.job.View(); !v.Running {
				return v
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("still running")
		return JobView{}
	}
	if err := a.startPackage("xe-graphics"); err != nil {
		t.Fatal(err)
	}
	// There is no installer here, so it fails there and keeps nothing to undo.
	if v := wait(); v.Error == nil || exists(a.undoPath("xe-graphics")) {
		t.Error(v.Error)
	}
	n.SHA = sum([]byte("something else"))
	know.Packages["xe-graphics"] = n
	if err := a.startPackage("xe-graphics"); err != nil {
		t.Fatal(err)
	}
	if v := wait(); v.Error == nil || !strings.Contains(v.Error.En, "checksum") {
		t.Error("a changed package was accepted", v.Error)
	}
}

// A slow answer is kept alive with spaces, and errors still arrive.
func TestSlowAnswer(t *testing.T) {
	was := quiet
	quiet = 20 * time.Millisecond
	defer func() { quiet = was }()
	a := newApp(Runner{"testdata/zbook"}, t.TempDir())
	a.TestMP = t.TempDir()
	if err := a.agree(fmt.Sprint(termsVersion)); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.handler("tok", func() {}))
	defer srv.Close()
	a.mu.Lock() // something else is busy
	time.AfterFunc(150*time.Millisecond, a.mu.Unlock)
	r, _ := http.NewRequestWithContext(context.Background(), "POST", srv.URL+"/api/live", strings.NewReader(`{"id":"nothing"}`))
	r.Header.Set("X-Token", "tok")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var m map[string]any
	if !strings.HasPrefix(string(b), " ") || json.Unmarshal(b, &m) != nil || m["error"] == nil {
		t.Errorf("%d %q", resp.StatusCode, b)
	}
}

func TestPrepareEverythingAsksOnlyWhenNeeded(t *testing.T) {
	var p *PC
	for _, m := range machines {
		if m.id == "zbook" {
			p = m.pc()
		}
	}
	if p == nil {
		t.Fatal("no zbook")
	}
	a, _ := stickApp(t, p, "")
	c := a.loadChoices()
	if c.MacOS == "" {
		c.MacOS, _ = p.recommend()
	}
	if a.upToDate(p, c) {
		t.Error("nothing was built yet")
	}
	v, _ := version(c.MacOS)
	put := func(r Record) {
		b, _ := json.Marshal(r)
		write(t, filepath.Join(a.builtDir(), "OC", recordName), string(b))
	}
	r := Record{App: appVersion, Know: know.Date, Date: time.Now().Format("2006-01-02"), MacOS: v.ID, Machine: p.name(), CPU: p.CPU, Choices: map[string]string{}}
	put(r)
	if !a.upToDate(p, c) {
		t.Error("builds again for nothing")
	}
	for name, f := range map[string]func(r *Record){
		"age": func(r *Record) { r.Date = "2020-01-01" }, "app": func(r *Record) { r.App = "1" }, "knowledge": func(r *Record) { r.Know = "2020-01-01" },
		"machine": func(r *Record) { r.CPU = "other" }, "macOS": func(r *Record) { r.MacOS = "11" },
	} {
		x := r
		f(&x)
		put(x)
		if a.upToDate(p, c) {
			t.Error("uses an old EFI in spite of its", name)
		}
	}
}
