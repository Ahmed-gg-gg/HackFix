// HackFix finds and repairs common problems on PCs running macOS.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed ui/common.css
var commonCSS string

//go:embed ui/common.js
var commonJS string

//go:embed ui/index.html
var macPage string

// inline puts the shared style and code into a page.
func inline(page string) []byte {
	return []byte(strings.NewReplacer("/*CSS*/", commonCSS, "/*JS*/", commonJS).Replace(page))
}

//go:embed data/codecs.json
var codecJSON []byte

//go:embed data/symptoms.json
var symptomJSON []byte

//go:embed scripts/efi_load.sh
var loadScript []byte

//go:embed scripts/efi_apply.sh
var applyScript []byte

//go:embed scripts/efi_install.sh
var installScript []byte

type Codec struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Vendor  string `json:"vendor"`
	Layouts []struct {
		ID int    `json:"id"`
		C  string `json:"c"`
	} `json:"layouts"`
}

var codecs []Codec

// App holds one user's session. mu serialises everything that touches state.
type App struct {
	Run    Runner
	Data   string // ~/Library/Application Support/HackFix
	TestMP string // mountpoint override, tests only
	TestTo string // the same for the partition an EFI is moved to
	mu     sync.Mutex
	facts  *Facts
	part   *EFIPart
	work   string // holds base/OC (as read) and new/OC (with fixes)
	stage  *Stage
	store  *Store
	job    *Job
	moved  bool      // the EFI went from the USB drive to the disk just now
	asked  time.Time // when newer knowledge was last looked for
	lang   string    // the language the page speaks

	// Apple computers
	mac *Mac
	ask asker
	got string // the macOS whose installer was downloaded just now, under ask.mu

	// Windows edition
	win    bool
	pc     *PC
	pcFile string // a saved scan, tests only
	macOS  string // what the opened EFI was built for
	sticks func() []Stick
}

func newApp(r Runner, data string) *App {
	return &App{Run: r, Data: data, store: &Store{Dir: filepath.Join(data, "downloads")}, job: &Job{}, sticks: usbDrives}
}

// script runs one of the bundled scripts as root. mp stands in for the
// mounted partition in tests.
func (a *App) script(body []byte, mp string, args ...string) error {
	dir, err := os.MkdirTemp("", "hackfix-sh-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(file, body, 0o700); err != nil {
		return err
	}
	if mp != "" {
		args = append(args, mp)
	}
	return adminErr(a.Run.Admin(append([]string{"/bin/bash", file}, args...)...))
}

func (a *App) partition(dev string) (*EFIPart, error) {
	for _, p := range listEFI(a.Run) {
		if p.Dev == dev {
			return &p, nil
		}
	}
	return nil, errors.New("unknown EFI partition")
}

func (a *App) load(dev string) error {
	if a.win {
		return a.loadStick(dev)
	}
	part, err := a.partition(dev)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "hackfix-efi-")
	if err != nil {
		return err
	}
	if err := a.script(loadScript, a.TestMP, dev, filepath.Join(work, "base"), fmt.Sprint(os.Getuid())); err != nil {
		return err
	}
	if _, err := openStage(filepath.Join(work, "base", "OC"), a.scanned().Darwin, a.store); err != nil {
		return err
	}
	a.dropWork()
	a.work, a.part = work, part
	return nil
}

func (a *App) dropWork() {
	if a.work != "" {
		os.RemoveAll(a.work)
	}
	a.work, a.part, a.stage, a.macOS = "", nil, nil, ""
}

func (a *App) scanned() *Facts {
	if a.facts == nil {
		a.facts = scan(a.Run)
	}
	return a.facts
}

type Plan struct {
	Changes  []T      `json:"changes"`
	Files    []string `json:"files"`
	Blockers []T      `json:"blockers"`
}

func (a *App) plan(ids []string, p Params, opts map[string]string) (*Plan, error) {
	if a.work == "" {
		return nil, errors.New("open an EFI partition first")
	}
	return a.planWith(filepath.Join(a.work, "base"), func(s *Stage) error {
		// The typed boot arguments replace the whole line, so they come before
		// fixes that add to it.
		rest := maps.Clone(opts)
		if v, ok := opts["args"]; ok {
			delete(rest, "args")
			if err := s.setOptions(map[string]string{"args": v}); err != nil {
				return err
			}
		}
		for _, id := range ids {
			f, ok := fixes[id]
			if !ok || f.EFI == nil {
				return fmt.Errorf("unknown EFI fix %q", id)
			}
			if err := f.EFI(s, p); err != nil {
				if t, ok := err.(tErr); ok {
					return tErr{f.Title.Ar + ": " + t.Ar, f.Title.En + ": " + t.En}
				}
				return fmt.Errorf("%s: %w", f.Title.En, err)
			}
		}
		return s.setOptions(rest)
	})
}

// planWith copies the EFI in base and lets do change the copy.
func (a *App) planWith(base string, do func(*Stage) error) (*Plan, error) {
	a.stage = nil
	next := filepath.Join(a.work, "new")
	if err := os.RemoveAll(next); err != nil {
		return nil, err
	}
	if err := os.CopyFS(next, os.DirFS(base)); err != nil {
		return nil, err
	}
	f := a.hw()
	s, err := openStage(filepath.Join(next, "OC"), f.Darwin, a.store)
	if err != nil {
		return nil, err
	}
	s.F = f
	before, args := clone(s.Cfg), strings.Join(s.bootArgs(), " ")
	if err := do(s); err != nil {
		return nil, err
	}
	s.repair()
	if v := strings.Join(s.bootArgs(), " "); v != args {
		s.say("boot-args هتبقى: \u2066%s\u2069", "boot-args becomes: %s", v)
	}
	if !same(before, s.Cfg) {
		if err := s.save(); err != nil {
			return nil, err
		}
	}
	a.stage = s
	return &Plan{Changes: append([]T{}, s.Log...), Files: s.list(), Blockers: append([]T{}, s.blockers()...)}, nil
}

type Backup struct {
	ID    string `json:"id"`
	Disk  string `json:"disk"`
	UUID  string `json:"uuid"`
	Notes []T    `json:"notes"`
}

func (a *App) backups() []Backup {
	out := []Backup{}
	es, _ := os.ReadDir(filepath.Join(a.Data, "backups"))
	for _, e := range es {
		var b Backup
		j, err := os.ReadFile(filepath.Join(a.Data, "backups", e.Name(), "info.json"))
		if err == nil && json.Unmarshal(j, &b) == nil {
			b.ID = e.Name()
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func (a *App) backup(notes []T) (string, error) {
	id := time.Now().Format("2006-01-02_15-04-05.000")
	dir := filepath.Join(a.Data, "backups", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	base := filepath.Join(a.work, "base")
	if err := os.CopyFS(filepath.Join(dir, "EFI"), os.DirFS(base)); err != nil {
		return "", err
	}
	if !treeEqual(filepath.Join(dir, "EFI", "OC"), filepath.Join(base, "OC")) {
		return "", errors.New("the backup does not match the original; nothing was changed")
	}
	j, _ := json.Marshal(Backup{Disk: a.part.Disk, UUID: a.part.UUID, Notes: notes})
	if err := os.WriteFile(filepath.Join(dir, "info.json"), j, 0o600); err != nil {
		return "", err
	}
	a.prune()
	return id, nil
}

const keepBackups = 20

// prune removes old backups, which would fill the disk after many tries. The
// newest stay, and so does the oldest of each EFI: how it was before HackFix.
func (a *App) prune() {
	l := a.backups() // newest first
	first, used := map[string]string{}, map[string]bool{}
	for _, b := range l {
		first[b.UUID] = b.ID
	}
	for _, x := range a.tries() {
		used[x.Backup] = true
	}
	for i, b := range l {
		if i >= keepBackups && first[b.UUID] != b.ID && !used[b.ID] {
			os.RemoveAll(filepath.Join(a.Data, "backups", b.ID))
		}
	}
}

func (a *App) install(src string, files []string, notes []T) (string, error) {
	if len(files) == 0 {
		return "", errors.New("nothing to change")
	}
	id, err := a.backup(notes)
	if err != nil {
		return "", err
	}
	base := filepath.Join(a.work, "base", "OC", "config.plist")
	if a.win {
		expect, err := os.ReadFile(base)
		if err != nil {
			return "", err
		}
		st, err := a.stick(a.part.Dev)
		if err != nil {
			return "", err
		}
		if err := swapOC(filepath.Join(st.Root, "EFI", "OC"), src, files, expect); err != nil {
			return "", err
		}
		a.dropWork()
		return id, nil
	}
	list := filepath.Join(a.work, "list")
	if err := os.WriteFile(list, []byte(strings.Join(files, "\n")+"\n"), 0o600); err != nil {
		return "", err
	}
	if err := a.script(applyScript, a.TestMP, a.part.Dev, src, list, base); err != nil {
		return "", err
	}
	a.dropWork() // the partition has moved on; it must be opened again
	return id, nil
}

func (a *App) apply() (string, error) {
	if a.stage == nil {
		return "", errors.New("preview the changes first")
	}
	if b := a.stage.blockers(); len(b) > 0 {
		return "", errors.New(b[0].En)
	}
	return a.install(a.stage.Dir, a.stage.list(), a.stage.Log)
}

func (a *App) restore(id string) (string, error) {
	if a.work == "" {
		return "", errors.New("open an EFI partition first")
	}
	for _, b := range a.backups() {
		if b.ID != id {
			continue
		}
		if !strings.EqualFold(b.UUID, a.part.UUID) {
			return "", errors.New("this backup belongs to a different EFI partition")
		}
		src := filepath.Join(a.Data, "backups", id, "EFI", "OC")
		files, err := diffTrees(src, filepath.Join(a.work, "base", "OC"))
		if err != nil {
			return "", err
		}
		return a.install(src, files, []T{{"قبل الرجوع لنسخة " + id, "Before restoring " + id}})
	}
	return "", errors.New("backup not found")
}

// move puts the opened EFI on an internal disk, so the machine starts without
// the USB drive it was installed from.
func (a *App) move(dev string) error {
	if a.work == "" {
		return errors.New("open an EFI partition first")
	}
	to, err := a.partition(dev)
	if err != nil {
		return err
	}
	if !to.Inside || to.Dev == a.part.Dev {
		return errors.New("not an internal EFI partition")
	}
	if !exists(filepath.Join(a.work, "base", "BOOT", "BOOTx64.efi")) {
		return errors.New("ERR source")
	}
	// The machine has started, so the boot text can go, and the menu no longer
	// has to wait for someone.
	opts := map[string]string{"bios-entry": "on", "verbose": "off"}
	if s, err := openStage(filepath.Join(a.work, "base", "OC"), 0, a.store); err == nil && s.option("picker") == "0" {
		opts["picker"] = "10"
	}
	pl, err := a.plan(nil, Params{}, opts)
	if err != nil {
		return err
	}
	if len(pl.Blockers) > 0 {
		return tErr{pl.Blockers[0].Ar, pl.Blockers[0].En}
	}
	id := time.Now().Format("2006-01-02_15-04-05.000")
	keep := filepath.Join(a.Data, "backups", id)
	if err := os.MkdirAll(filepath.Join(keep, "EFI"), 0o700); err != nil {
		return err
	}
	src := filepath.Join(a.work, "new")
	err = a.script(installScript, a.TestTo, dev, src, filepath.Join(keep, "EFI"), fmt.Sprint(os.Getuid()))
	if !exists(filepath.Join(keep, "EFI", "OC", "config.plist")) {
		// Nothing to go back to with one click. A saved BOOTx64.efi stays.
		os.Remove(filepath.Join(keep, "EFI"))
		os.Remove(keep)
	} else if j, e := json.Marshal(Backup{Disk: to.Disk, UUID: to.UUID, Notes: []T{{"قبل نقل الـ EFI للهارد", "Before moving the EFI to this disk"}}}); e == nil {
		os.WriteFile(filepath.Join(keep, "info.json"), j, 0o600)
	}
	if err == nil {
		a.dropWork()
	}
	return err
}

func (a *App) report() string {
	f := a.scanned()
	var b strings.Builder
	fmt.Fprintf(&b, "HackFix report\nmacOS %s (%s)\nSMBIOS %s\nMachine %s\nCPU %s\nOpenCore %s\nboot-args %s\n\nPCI\n", f.MacOS, f.Build, f.Model, f.Machine, f.CPU, f.OpenCore, f.BootArgs)
	for _, p := range f.PCI {
		fmt.Fprintf(&b, "  %s %06x %s %s\n", p.ID(), p.Class, p.Name, p.Path)
	}
	b.WriteString("\nUSB\n")
	for _, u := range f.USB {
		fmt.Fprintf(&b, "  %04x:%04x %s\n", u.Vendor, u.Product, u.Name)
	}
	fmt.Fprintf(&b, "\nLaptop %t, codecs %x, interfaces %v, SIP %s, XCPM %d, free %d GB, USB ports %d, DSDT %d bytes\n",
		f.Laptop, f.Codecs, f.Nets, f.SIP, f.XCPM, f.FreeGB, f.USBMax, len(f.DSDT))
	for _, p := range f.Panics {
		fmt.Fprintf(&b, "Panic %s %s %s\n", p.File, p.Cause, p.Kext)
	}
	fmt.Fprintf(&b, "\nKexts\n  %s\n\nFindings\n", strings.Join(f.Kexts, "\n  "))
	for _, x := range diagnose(f) {
		fmt.Fprintf(&b, "  [%s] %s: %s\n", x.Level, x.Title.En, x.Text.En)
	}
	return b.String()
}

// --- HTTP ---

// quiet is how long the page waits for an answer without a sign of life.
var quiet = 15 * time.Second

func (a *App) handler(token string, quit func()) http.Handler {
	mux := http.NewServeMux()
	page := func(w http.ResponseWriter, body string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Write(inline(body))
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		if a.win {
			page(w, winPage)
			return
		}
		page(w, macPage)
	})
	// Nothing but the first screen answers before the terms are accepted.
	open := []string{"POST /api/hello", "POST /api/lang", "POST /api/agree", "GET /api/ping", "POST /api/quit"}
	api := func(pattern string, fn func(body []byte) (any, error)) {
		if work := fn; !slices.Contains(open, pattern) {
			fn = func(body []byte) (any, error) {
				if !a.agreed() {
					return nil, tErr{"وافق على شروط الاستخدام الأول", "Agree to the terms of use first"}
				}
				return work(body)
			}
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(token)) != 1 {
				http.Error(w, "forbidden", 403)
				return
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			w.Header().Set("Content-Type", "application/json")
			// A password dialog or a download can take minutes, longer than some
			// browsers wait in silence. Spaces before the answer keep them there.
			type result struct {
				v   any
				err error
			}
			done := make(chan result, 1)
			go func() {
				a.mu.Lock()
				defer a.mu.Unlock()
				defer func() {
					if x := recover(); x != nil {
						done <- result{nil, fmt.Errorf("internal error: %v", x)}
					}
				}()
				v, err := fn(body)
				done <- result{v, err}
			}()
			var res result
			sent := false
			for waiting := true; waiting; {
				select {
				case res = <-done:
					waiting = false
				case <-time.After(quiet):
					io.WriteString(w, " ")
					sent = true
					if f, ok := w.(http.Flusher); ok {
						f.Flush()
					}
				}
			}
			v, err := res.v, res.err
			if err != nil {
				if !sent {
					w.WriteHeader(400)
				}
				m := map[string]string{"error": err.Error()}
				if t, ok := err.(tErr); ok {
					m["ar"] = t.Ar
				}
				v = m
			}
			json.NewEncoder(w).Encode(v)
		})
	}
	type req struct {
		ID  string   `json:"id"`
		Dev string   `json:"dev"`
		IDs []string `json:"ids"`
		Params
		Options map[string]string `json:"options"`
		Stage   string            `json:"stage"`
		Text    string            `json:"text"`
		Word    string            `json:"word"`
		Yes     string            `json:"yes"`
	}
	in := func(b []byte) (q req, err error) { err = json.Unmarshal(b, &q); return }
	ok := map[string]bool{"ok": true}

	mux.HandleFunc("GET /mac", func(w http.ResponseWriter, _ *http.Request) { page(w, applePage) })
	a.winAPI(api)
	a.macAPI(api)
	api("POST /api/scan", func([]byte) (any, error) {
		a.freshKnow()
		a.facts = scan(a.Run)
		f := a.facts
		titles := map[string]any{}
		for id, x := range fixes {
			titles[id] = map[string]any{"title": x.Title, "live": x.Live != nil, "test": x.Test}
		}
		undo := []string{}
		es, _ := os.ReadDir(filepath.Join(a.Data, "undo"))
		for _, e := range es {
			undo = append(undo, strings.TrimSuffix(e.Name(), ".json"))
		}
		var stick any
		restart := a.moved
		if from, to := a.onStick(); from != nil && to != nil && !a.moved {
			stick = map[string]any{"from": from, "to": to}
		}
		for _, p := range listEFI(a.Run) {
			restart = restart || p.Booted && a.restart(p.UUID)
		}
		return map[string]any{"findings": diagnose(f), "fixes": titles, "codecs": codecs, "found": f.Codecs, "undo": undo,
			"macos": f.MacOS, "model": f.Model, "cpu": f.CPU, "machine": f.Machine, "laptop": f.Laptop, "stages": aiStages,
			"troubles": troublesFor(false, f.Laptop, f.SleepBlockers, f.OutTo), "pending": a.pending(), "stick": stick, "restart": restart, "know": know.Date, "newer": newer(), "get": know.Get,
			"packages": slices.Sorted(maps.Keys(know.Packages))}, nil
	})
	api("GET /api/report", func([]byte) (any, error) { return map[string]string{"text": a.report()}, nil })
	api("POST /api/live", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		f := fixes[q.ID]
		if f.Live == nil {
			return nil, errors.New("unknown fix")
		}
		return ok, f.Live(a)
	})
	api("POST /api/undo", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		if fixes[q.ID].Live == nil {
			return nil, errors.New("unknown fix")
		}
		return ok, a.undo(q.ID)
	})
	api("GET /api/efi", func([]byte) (any, error) {
		parts := []EFIPart{}
		if a.win {
			parts = a.stickParts()
		} else {
			parts = listEFI(a.Run)
		}
		return map[string]any{"parts": parts, "backups": a.backups()}, nil
	})
	api("POST /api/efi/open", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		if err := a.load(q.Dev); err != nil {
			return nil, err
		}
		f := a.hw()
		oc := filepath.Join(a.work, "base", "OC")
		s, err := openStage(oc, f.Darwin, a.store)
		if err != nil {
			return nil, err
		}
		s.F = f
		rec, _ := readRecord(oc)
		return map[string]any{"part": a.part, "blockers": append([]T{}, s.blockers()...), "repairs": append([]T{}, s.repairable()...),
			"findings": diagnoseEFI(s), "options": s.optionViews(), "record": rec}, nil
	})
	api("POST /api/ai", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		x := a.aiSource()
		x.Stage, x.Text, x.Lang = q.Stage, q.Text, a.speech().En
		return map[string]string{"text": aiPrompt(x)}, nil
	})
	api("POST /api/ai/read", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		if a.work == "" {
			return nil, tErr{"افتح الـ EFI الأول عشان التعديلات تتطبق عليه", "Open the EFI first, so the changes have somewhere to go"}
		}
		s := a.aiSource().S
		ids, opts, notes, err := s.readAnswer(q.Text)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ids": append([]string{}, ids...), "options": opts, "notes": append([]T{}, notes...)}, nil
	})
	api("POST /api/efi/plan", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return a.plan(q.IDs, q.Params, q.Options)
	})
	api("POST /api/efi/apply", func([]byte) (any, error) {
		id, err := a.apply()
		return map[string]string{"backup": id}, err
	})
	api("POST /api/efi/move", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return ok, a.move(q.Dev)
	})
	api("POST /api/efi/restore", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		id, err := a.restore(q.ID)
		return map[string]string{"backup": id}, err
	})
	api("POST /api/help", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return a.help(q.ID, q.Word, q.Yes)
	})
	api("POST /api/help/ok", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return ok, a.settle(q.ID)
	})
	api("POST /api/undo-last", func([]byte) (any, error) { _, err := a.undoLast(); return ok, err })
	if !a.win {
		api("POST /api/fixall", func(b []byte) (any, error) {
			q, err := in(b)
			if err != nil {
				return nil, err
			}
			return a.fixAll(q.IDs)
		})
		api("POST /api/home", func([]byte) (any, error) { return ok, a.moveHome() })
		api("POST /api/beep", func([]byte) (any, error) {
			return ok, a.Run.User("/usr/bin/afplay", "/System/Library/Sounds/Glass.aiff")
		})
	}
	api("POST /api/hello", func(b []byte) (any, error) {
		var q struct {
			Langs []string `json:"langs"`
		}
		if err := json.Unmarshal(b, &q); err != nil {
			return nil, err
		}
		return a.hello(q.Langs), nil
	})
	api("POST /api/lang", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return a.speak(q.ID)
	})
	api("POST /api/agree", func(b []byte) (any, error) {
		q, err := in(b)
		if err != nil {
			return nil, err
		}
		return ok, a.agree(q.ID)
	})
	api("GET /api/ping", func([]byte) (any, error) { return ok, nil })
	api("POST /api/quit", func([]byte) (any, error) {
		a.job.stop()
		a.dropWork()
		time.AfterFunc(300*time.Millisecond, quit)
		return ok, nil
	})
	// The job has its own lock, so progress shows while the App is busy.
	mux.HandleFunc("/api/job", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(token)) != 1 {
			http.Error(w, "forbidden", 403)
			return
		}
		if r.Method == "DELETE" {
			a.job.stop()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(a.job.View())
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Refuse other host names so a website cannot reach us by DNS rebinding.
		if h, _, err := net.SplitHostPort(r.Host); err != nil || h != "127.0.0.1" {
			http.Error(w, "forbidden", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

var urlRe = regexp.MustCompile(`^http://127\.0\.0\.1:\d+/#([0-9a-f]{64})$`)

// alive returns the address of a copy that is already running.
func alive(state string) string {
	b, _ := os.ReadFile(state)
	u := string(b)
	m := urlRe.FindStringSubmatch(u)
	if m == nil {
		return ""
	}
	r, _ := http.NewRequest("GET", strings.Split(u, "#")[0]+"api/ping", nil)
	r.Header.Set("X-Token", m[1])
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(r)
	if err != nil {
		return ""
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return ""
	}
	return u
}

func main() {
	serve := flag.Bool("serve", false, "run the server in the foreground")
	fixture := flag.String("fixture", "", "answer system commands from this folder (tests)")
	testMP := flag.String("test-mount", "", "use this folder as the EFI mount point (needs -fixture)")
	testTo := flag.String("test-target", "", "use this folder as the EFI partition to move to (needs -fixture)")
	pcFile := flag.String("pc", "", "Windows edition with a saved scan (tests)")
	stick := flag.String("test-usb", "", "use this folder as the USB drive (needs -pc)")
	dump := flag.String("dump", "", "save the hardware scan to this file and quit")
	data := flag.String("data", "", "data folder")
	rootFile, rootJob := flag.String("root", "", "file to report to while doing -task as administrator (the app does this by itself)"), flag.String("task", "", "")
	flag.CommandLine.Init("hackfix", flag.ContinueOnError)
	flag.CommandLine.Parse(os.Args[1:])
	if (*testMP != "" || *testTo != "") && *fixture == "" || *stick != "" && *pcFile == "" {
		fatal("-test-mount and -test-target need -fixture, and -test-usb needs -pc")
	}
	if *rootFile != "" && onWindows {
		winRoot(*rootFile, *rootJob)
		return
	}
	if *rootFile != "" {
		rootMain(*rootFile, *rootJob)
		return
	}
	if *dump != "" {
		p, err := scanPC()
		if p == nil {
			fatal(fmt.Sprint(err))
		}
		b, _ := json.MarshalIndent(p, "", " ")
		if err := os.WriteFile(*dump, b, 0o600); err != nil {
			fatal(err.Error())
		}
		return
	}
	if *data == "" {
		var err error
		if *data, err = dataDir(); err != nil {
			fatal(err.Error())
		}
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		fatal(err.Error())
	}
	state := filepath.Join(*data, "running")

	// Opened by the user: hand over to a background copy and exit, so that
	// opening the app again always works.
	if !*serve {
		u := alive(state)
		if u == "" {
			os.Remove(state)
			self, err := os.Executable()
			if err == nil {
				c := exec.Command(self, "-serve")
				detach(c)
				err = c.Start()
			}
			if err != nil {
				fatal(err.Error())
			}
			for i := 0; i < 100 && u == ""; i++ {
				time.Sleep(100 * time.Millisecond)
				u = alive(state)
			}
		}
		if u == "" {
			fatal("HackFix did not start")
		}
		if err := openURL(u); err != nil {
			fatal("Open this address in a browser: " + u)
		}
		return
	}

	app := newApp(Runner{*fixture}, *data)
	app.TestMP, app.TestTo, app.pcFile = *testMP, *testTo, *pcFile
	app.win = onWindows || *pcFile != ""
	app.loadKnow()
	if *stick != "" {
		app.sticks = func() []Stick {
			return []Stick{{ID: "E:", Root: *stick, Name: "SanDisk Ultra", Label: "MACUSB", FS: "FAT32", Size: 16e9, Free: 15e9, Serial: "0BADF00D",
				OC: exists(filepath.Join(*stick, "EFI", "OC", "config.plist"))}}
		}
	}
	raw := make([]byte, 32)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal(err.Error())
	}
	u := fmt.Sprintf("http://%s/#%s", ln.Addr(), token)
	if err := os.WriteFile(state, []byte(u), 0o600); err != nil {
		fatal(err.Error())
	}
	if *fixture != "" || *pcFile != "" {
		fmt.Println(u)
	}
	quit := func() { os.Remove(state); os.Exit(0) }
	h := app.handler(token, quit)
	var idle *time.Timer
	idle = time.AfterFunc(30*time.Minute, func() {
		if app.job.View().Running {
			idle.Reset(30 * time.Minute)
			return
		}
		app.mu.Lock()
		app.dropWork()
		quit()
	})
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		idle.Reset(30 * time.Minute)
		h.ServeHTTP(w, r)
	}))
}
