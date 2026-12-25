package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed ui/windows.html
var winPage string

// Choice of macOS and options, kept between runs of the Windows edition.
type saved struct {
	MacOS   string            `json:"macos"`
	Options map[string]string `json:"options"`
}

func (a *App) savedPath() string { return filepath.Join(a.Data, "choices.json") }
func (a *App) builtDir() string  { return filepath.Join(a.Data, "build", "EFI") }

func (a *App) loadChoices() saved {
	var s saved
	b, _ := os.ReadFile(a.savedPath())
	json.Unmarshal(b, &s)
	if s.Options == nil {
		s.Options = map[string]string{}
	}
	return s
}

func (a *App) saveChoices(s saved) {
	b, _ := json.Marshal(s)
	os.WriteFile(a.savedPath(), b, 0o600)
}

// machine scans once; later calls reuse the result.
func (a *App) machine() (*PC, error) {
	if a.pc != nil {
		return a.pc, nil
	}
	if a.pcFile != "" {
		b, err := os.ReadFile(a.pcFile)
		if err != nil {
			return nil, err
		}
		p := &PC{}
		if err := json.Unmarshal(b, p); err != nil {
			return nil, err
		}
		a.pc = p
		return p, nil
	}
	p, err := scanPC()
	if err != nil {
		return nil, err
	}
	a.pc = p
	return p, nil
}

// hw is the hardware as the fixes see it: this Mac, or in the Windows
// edition this PC with the macOS it is being prepared for.
func (a *App) hw() *Facts {
	if !a.win {
		return a.scanned()
	}
	p, err := a.machine()
	if err != nil {
		return &Facts{Darwin: versions[1].Darwin}
	}
	v, ok := version(a.macOS)
	if !ok {
		if v, ok = version(a.loadChoices().MacOS); !ok {
			v = versions[1]
		}
	}
	return p.facts(v)
}

type verView struct {
	macVer
	Blocked bool   `json:"blocked"`
	Parts   []Part `json:"parts"`
}

func (a *App) pcView() (any, error) {
	p, err := a.machine()
	if err != nil {
		return nil, err
	}
	var vs []verView
	for _, v := range versions {
		parts, blocked := p.evaluate(v)
		vs = append(vs, verView{v, blocked, parts})
	}
	best, why := p.recommend()
	c, _, _ := p.chip()
	s := a.loadChoices()
	if v, ok := version(s.MacOS); ok {
		if _, blocked := p.evaluate(v); blocked {
			s.MacOS = ""
		}
	}
	if s.MacOS == "" {
		s.MacOS = best
	}
	titles := map[string]any{}
	for id, x := range fixes {
		if x.EFI != nil {
			titles[id] = map[string]any{"title": x.Title, "test": x.Test}
		}
	}
	var keys [2]string
	keys[0], keys[1] = biosKeys(p.Maker, p.Product)
	var built any
	if r, _ := readRecord(filepath.Join(a.builtDir(), "OC")); r != nil && r.CPU == p.CPU {
		built = r
	}
	return map[string]any{"machine": p.name(), "cpu": p.CPU, "chip": c.Name, "laptop": p.Laptop, "ram": p.RAM, "windows": p.Windows,
		"versions": vs, "best": best, "why": why, "verdict": p.verdict(best, why), "preflight": p.preflight(), "saved": s, "notes": p.Notes, "built": built,
		"fixes": titles, "stages": aiStages, "codecs": codecs, "found": p.Codecs,
		"troubles": troublesFor(true, p.Laptop, nil, ""), "pending": a.pending(), "keys": keys, "know": know.Date, "newer": newer(), "get": know.Get}, nil
}

// preview applies choices to a config.plist in memory and returns the options
// with their values, plus the guide for that version.
func (a *App) preview(s saved) (any, error) {
	p, err := a.machine()
	if err != nil {
		return nil, err
	}
	v, ok := version(s.MacOS)
	if !ok {
		return nil, errors.New("unknown macOS version")
	}
	st, err := p.configure(v)
	if err != nil {
		return nil, err
	}
	def := st.optionViews()
	defaults := map[string]string{}
	for _, o := range def {
		defaults[o.ID] = o.Value
	}
	keep := map[string]string{}
	for id, val := range s.Options { // a choice made for another version may not exist here
		if o := option(id); o != nil && o.valid(st, val) && defaults[id] != val {
			keep[id] = val
		}
	}
	if err := st.setOptions(keep); err != nil {
		return nil, err
	}
	a.saveChoices(saved{s.MacOS, keep})
	return map[string]any{"options": st.optionViews(), "defaults": defaults, "guide": p.guide(v), "hardWay": hardWay, "saved": keep}, nil
}

// buildEFI builds the EFI folder for the present choices.
func (a *App) buildEFI(ctx context.Context, p *PC, s saved) error {
	v, ok := version(s.MacOS)
	if !ok {
		return errors.New("unknown macOS version")
	}
	next := a.builtDir() + ".new"
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	defer os.RemoveAll(next)
	if _, err := p.build(v, s.Options, next, a.store, func(n, of int, what T) { a.job.step(what, int64(n), int64(of)) }); err != nil {
		return netErr(err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := os.RemoveAll(a.builtDir()); err != nil {
		return err
	}
	return os.Rename(next, a.builtDir())
}

func (a *App) startBuild() error {
	p, err := a.machine()
	if err != nil {
		return err
	}
	s := a.loadChoices()
	return a.job.start("build", func(ctx context.Context) (any, error) {
		if err := a.buildEFI(ctx, p, s); err != nil {
			return nil, err
		}
		return readRecord(filepath.Join(a.builtDir(), "OC"))
	})
}

// upToDate tells whether the EFI built last is what a new build would give.
func (a *App) upToDate(p *PC, s saved) bool {
	r, err := readRecord(filepath.Join(a.builtDir(), "OC"))
	if err != nil || r == nil {
		return false
	}
	day, err := time.Parse("2006-01-02", r.Date)
	return err == nil && time.Since(day) < 7*24*time.Hour && r.App == appVersion && r.Know == know.Date && r.CPU == p.CPU && r.Machine == p.name() &&
		r.MacOS == s.MacOS && maps.Equal(r.Choices, s.Options)
}

func (a *App) stick(id string) (Stick, error) {
	for _, s := range a.sticks() {
		if s.ID == id {
			return s, nil
		}
	}
	return Stick{}, tErr{"الفلاشة دي مش موصّلة", "This drive is not connected"}
}

// startWrite fills the USB drive. The simple way ("all") also builds the EFI
// first when it has to; the expert page does each part on its own.
func (a *App) startWrite(id string, all, withMac bool) error {
	p, err := a.machine()
	if err != nil {
		return err
	}
	st, err := a.stick(id)
	if err != nil {
		return err
	}
	if !strings.EqualFold(st.FS, "FAT32") {
		return tErr{"الفلاشة لازم تكون FAT32. افرمتها الأول.", "The drive must be FAT32. Format it first."}
	}
	if withMac && st.Size < 1800<<20 {
		return tErr{"الفلاشة صغيرة. محتاج 4 جيجا أو أكتر.", "The drive is too small. Use one of 4 GB or more."}
	}
	s := a.loadChoices()
	fresh := all && !a.upToDate(p, s)
	if !fresh {
		if rec, err := readRecord(filepath.Join(a.builtDir(), "OC")); err != nil || rec == nil {
			return tErr{"ابني الـ EFI الأول", "Build the EFI first"}
		}
	}
	return a.job.start("write", func(ctx context.Context) (any, error) {
		if all {
			a.job.phase(1, 3)
		}
		if fresh {
			if err := a.buildEFI(ctx, p, s); err != nil {
				return nil, err
			}
		}
		rec, err := readRecord(filepath.Join(a.builtDir(), "OC"))
		if err != nil {
			return nil, err
		}
		v, ok := version(rec.MacOS)
		if !ok {
			return nil, errors.New("unknown macOS version")
		}
		oc, err := openStage(filepath.Join(a.builtDir(), "OC"), v.Darwin, a.store)
		if err != nil {
			return nil, err
		}
		oc.F = p.facts(v)
		prompt := aiPrompt(aiInput{Stage: "other", Lang: a.speech().En, Rec: rec, S: oc, PC: p, F: oc.F})
		extra := map[string][]byte{
			"HackFix-AI.txt":     []byte("\ufeff" + strings.ReplaceAll(prompt, "\n", "\r\n")),
			"HackFix-Guide.html": guideHTML(p, v, a.speech()),
		}
		if len(macZip) > 0 {
			extra["HackFix-Mac.zip"] = macZip
		}
		dir := ""
		if withMac {
			if all {
				a.job.phase(2, 3)
			}
			dir = filepath.Join(a.Data, "recovery", v.ID)
			if err := getRecovery(ctx, v, dir, a.job); err != nil {
				return nil, netErr(err)
			}
		}
		if all {
			a.job.phase(3, 3)
		}
		log, err := writeStick(ctx, st, a.builtDir(), dir, extra, a.job)
		if err != nil {
			return nil, err
		}
		os.Remove(a.triesPath()) // a new EFI starts with a clean slate
		return map[string]any{"log": log, "built": rec}, nil
	})
}

// netErr puts connection trouble into words.
func netErr(err error) error {
	m := err.Error()
	for _, x := range []string{"dial tcp", "no such host", "TLS handshake", "connection reset", "unexpected EOF", "timeout", "proxyconnect"} {
		if strings.Contains(m, x) {
			return tErr{"مشكلة في النت والتنزيل وقف. اتأكد من الاتصال وجرّب تاني. (" + m + ")", "The download stopped because of the connection. Check it and try again. (" + m + ")"}
		}
	}
	return err
}

// guideHTML is the same guide as a page that opens on a phone or a Mac.
func guideHTML(p *PC, v macVer, d *tongue) []byte {
	return sectionsHTML(d, p.guide(v), T{"macOS " + v.ID + " على " + p.name(), "macOS " + v.ID + " on " + p.name()})
}

// sectionsHTML writes it in the user's language, and in English below that for
// anyone who helps.
func sectionsHTML(d *tongue, l []Section, title T) []byte {
	var b bytes.Buffer
	dir := func(rtl bool) string {
		if rtl {
			return "rtl"
		}
		return "ltr"
	}
	fmt.Fprintf(&b, `<!DOCTYPE html><html lang=%q dir=%q>`, d.ID, dir(d.RTL))
	b.WriteString(`<meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>HackFix</title>
<style>:root{color-scheme:light dark}body{font:17px/1.7 system-ui,Tahoma,sans-serif;max-width:720px;margin:auto;padding:20px}h1{font-size:26px}h2{font-size:22px;margin-top:36px}li{margin:10px 0;overflow-wrap:anywhere}pre{direction:ltr;text-align:left;background:light-dark(#eef2ff,#141a2e);padding:12px;border-radius:8px;overflow:auto;white-space:pre-wrap}hr{margin:48px 0}</style>`)
	list := func(m func(T) string, steps []Step) {
		b.WriteString("<ol>")
		for _, x := range steps {
			fmt.Fprintf(&b, "<li>%s", html.EscapeString(m(x.T)))
			if strings.HasPrefix(x.Code, "https://") {
				fmt.Fprintf(&b, "<br><a href=%q>%s</a>", x.Code, html.EscapeString(x.Code))
			} else if x.Code != "" {
				fmt.Fprintf(&b, "<pre>%s</pre>", html.EscapeString(x.Code))
			}
			b.WriteString("</li>")
		}
		b.WriteString("</ol>")
	}
	page := func(d *tongue) {
		m := d.text
		fmt.Fprintf(&b, "<section lang=%q dir=%q><h1>%s</h1>", d.ID, dir(d.RTL), html.EscapeString(m(title)))
		for _, s := range l {
			fmt.Fprintf(&b, "<h2>%s</h2><p>%s</p>", html.EscapeString(m(s.Title)), html.EscapeString(m(s.Text)))
			if len(s.Limits) > 0 {
				b.WriteString("<ul>")
				for _, x := range s.Limits {
					fmt.Fprintf(&b, "<li>%s</li>", html.EscapeString(m(x)))
				}
				b.WriteString("</ul>")
			}
			list(m, s.Steps)
			if len(s.Hard) > 0 {
				h := s.HardT
				if h.En == "" {
					h = hardWay
				}
				fmt.Fprintf(&b, "<h3>%s</h3>", html.EscapeString(m(h)))
				list(m, s.Hard)
			}
			if s.Link != "" {
				fmt.Fprintf(&b, "<p><a href=%q>%s</a></p>", s.Link, html.EscapeString(s.Link))
			}
		}
		b.WriteString("</section>")
	}
	page(d)
	if d.ID != "en" {
		b.WriteString("<hr>")
		page(dictionary("en"))
	}
	b.WriteString("</html>")
	return b.Bytes()
}

// aiSource gathers what the AI helper needs. It never changes anything.
func (a *App) aiSource() (in aiInput) {
	in.F = a.hw()
	for _, t := range troubles {
		for _, x := range a.tries() {
			if x.ID == t.ID && len(x.Done) > 0 {
				in.Tried = append(in.Tried, t.Title.En+" "+x.Word+": "+strings.Join(x.Done, "; "))
			}
		}
	}
	oc := ""
	if a.work != "" {
		oc = filepath.Join(a.work, "base", "OC")
		b, _ := os.ReadFile(filepath.Join(a.work, "base", "oc.log"))
		in.Log = string(b)
	} else if a.win {
		oc = filepath.Join(a.builtDir(), "OC")
		for _, s := range a.sticks() {
			if s.OC && in.Log == "" {
				in.Log = ocLog(s.Root)
			}
		}
	}
	if a.win {
		in.PC, _ = a.machine()
	} else {
		in.Found = diagnose(in.F)
	}
	if oc == "" {
		return
	}
	in.Rec, _ = readRecord(oc)
	if s, err := openStage(oc, in.F.Darwin, a.store); err == nil {
		s.F = in.F
		in.S = s
		in.Found = append(in.Found, diagnoseEFI(s)...)
	}
	return
}

// loadStick is load for the Windows edition.
func (a *App) loadStick(id string) error {
	st, err := a.stick(id)
	if err != nil {
		return err
	}
	src := filepath.Join(st.Root, "EFI", "OC")
	if !exists(filepath.Join(src, "config.plist")) {
		return errors.New("ERR no-opencore")
	}
	work, err := os.MkdirTemp("", "hackfix-efi-")
	if err != nil {
		return err
	}
	base := filepath.Join(work, "base", "OC")
	if err := copyDir(context.Background(), src, base, func(int64) {}); err != nil {
		os.RemoveAll(work)
		return err
	}
	if _, err := openStage(base, 0, a.store); err != nil {
		os.RemoveAll(work)
		return err
	}
	if l := ocLog(st.Root); l != "" {
		os.WriteFile(filepath.Join(work, "base", "oc.log"), []byte(l), 0o600)
	}
	a.dropWork()
	if r, _ := readRecord(base); r != nil {
		a.macOS = r.MacOS
	}
	a.work, a.part = work, &EFIPart{Dev: st.ID, UUID: st.Serial, Disk: st.title()}
	return nil
}

func (s Stick) title() string {
	n := strings.TrimSpace(s.Label + " " + s.Name)
	return strings.TrimSpace(fmt.Sprintf("%s %s %d GB", s.ID, n, s.Size/1e9))
}

func (a *App) stickParts() []EFIPart {
	out := []EFIPart{}
	for _, s := range a.sticks() {
		if s.OC {
			out = append(out, EFIPart{Dev: s.ID, UUID: s.Serial, Disk: s.title()})
		}
	}
	return out
}

func (a *App) winAPI(api func(string, func([]byte) (any, error))) {
	ok := map[string]bool{"ok": true}
	type req struct {
		saved
		Dev string `json:"dev"`
		Mac bool   `json:"mac"`
		All bool   `json:"all"`
	}
	post := func(path string, fn func(req) (any, error)) {
		api("POST /api/"+path, func(b []byte) (any, error) {
			var q req
			if err := json.Unmarshal(b, &q); err != nil {
				return nil, err
			}
			return fn(q)
		})
	}
	post("pc/scan", func(req) (any, error) { a.freshKnow(); return a.pcView() })
	post("pc/rescan", func(req) (any, error) { a.pc = nil; a.freshKnow(); return a.pcView() })
	post("pc/options", func(q req) (any, error) { return a.preview(q.saved) })
	post("pc/build", func(req) (any, error) { return ok, a.startBuild() })
	post("pc/usb", func(req) (any, error) {
		s := a.sticks()
		slices.SortFunc(s, func(x, y Stick) int { return strings.Compare(x.ID, y.ID) })
		return map[string]any{"sticks": s}, nil
	})
	post("pc/format", func(q req) (any, error) { return ok, formatDialog(q.Dev) })
	post("pc/guide", func(req) (any, error) {
		p, err := a.machine()
		if err != nil {
			return nil, err
		}
		v, ok := version(a.loadChoices().MacOS)
		if !ok {
			return nil, errors.New("unknown macOS version")
		}
		return map[string]string{"html": string(guideHTML(p, v, a.speech()))}, nil
	})
	post("pc/write", func(q req) (any, error) { return ok, a.startWrite(q.Dev, q.All, q.All || q.Mac) })
	post("pc/windows", func(q req) (any, error) { return ok, windowsTask(q.Dev) })
}

// --- What the Windows edition can do about a trouble outside the EFI ---

var winFixes = map[string]Fix{
	"oc-first": {Title: T{"OpenCore بقى أول واحد في قايمة الإقلاع", "OpenCore is first in the boot list"}, Live: func(a *App) error { return a.elevated("oc-first") }},
}

// elevated runs a task in a second copy of the app that Windows asks
// permission for, and waits for what it reports.
func (a *App) elevated(task string) error {
	dir, err := os.MkdirTemp("", "hackfix-root-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "task")
	if err := elevate("-root \"" + file + "\" -task " + task); err != nil {
		return err
	}
	for range 240 {
		var end struct{ Error *T }
		if b, err := os.ReadFile(file + ".end"); err == nil && json.Unmarshal(b, &end) == nil {
			if end.Error != nil {
				return tErr(*end.Error)
			}
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("the task ended without a result")
}

// winRoot is the other side of elevated.
func winRoot(file, task string) {
	err := errors.New("unknown task")
	if task == "oc-first" {
		err = ocFirst(func(name string, args ...string) (string, error) {
			b, err := hidden(name, args...).CombinedOutput()
			return string(b), err
		}, exists)
	}
	end := map[string]any{}
	if err != nil {
		e := T{err.Error(), err.Error()}
		var x tErr
		if errors.As(err, &x) {
			e = T(x)
		}
		end["Error"] = e
	}
	putJSON(file+".end", end)
}

const ocPath = `\EFI\OC\OpenCore.efi`

var bcdRe = regexp.MustCompile(`\{[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\}`)

// ocFirst puts OpenCore at the top of the firmware's boot list, where Windows
// likes to put itself. The names in what bcdedit prints depend on the language
// of Windows, so only paths and identifiers count.
func ocFirst(run func(string, ...string) (string, error), there func(string) bool) error {
	bcd := func(args ...string) (string, error) {
		out, err := run("bcdedit.exe", args...)
		if err != nil {
			err = errors.New(strings.TrimSpace("bcdedit: " + err.Error() + " " + out))
		}
		return out, err
	}
	list, err := bcd("/enum", "firmware")
	if err != nil {
		return err
	}
	id := ""
	for _, b := range strings.Split(strings.ReplaceAll(list, "\r", ""), "\n\n") {
		if strings.Contains(strings.ToLower(b), strings.ToLower(ocPath)) {
			id = bcdRe.FindString(b)
		}
	}
	if id == "" { // the firmware forgot it: make a new entry, if the file is there
		disk := ""
		for _, l := range []string{"S:", "T:", "U:", "V:", "Y:"} {
			if there(l + `\`) {
				continue
			}
			if _, err := run("mountvol.exe", l, "/S"); err == nil {
				disk = l
				break
			}
		}
		found := disk != "" && there(disk+ocPath)
		if disk != "" {
			run("mountvol.exe", disk, "/D")
		}
		if !found {
			return tErr{"OpenCore مش موجود على هارد الجهاز. قوم من الفلاشة، ودوس «انقله للهارد» في نسخة الماك.", "OpenCore is not on the disk of this machine. Start from the USB drive and press Move it to the disk in the Mac edition."}
		}
		out, err := bcd("/copy", "{bootmgr}", "/d", "OpenCore")
		if err != nil {
			return err
		}
		if id = bcdRe.FindString(out); id == "" {
			return errors.New("bcdedit made no entry: " + strings.TrimSpace(out))
		}
		if _, err := bcd("/set", id, "path", ocPath); err != nil {
			bcd("/delete", id)
			return err
		}
	}
	_, err = bcd("/set", "{fwbootmgr}", "displayorder", id, "/addfirst")
	return err
}
