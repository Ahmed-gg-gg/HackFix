package main

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What changes faster than the app is kept as data: which outside projects
// drive which hardware, the releases to use and how to set them up. The app
// carries a copy and can read a newer one, so a new driver reaches people
// without a new version of the app.

//go:embed data/know.json
var knowJSON []byte

// knowURL is where newer copies are published. It is set while building
// (-ldflags "-X main.knowURL=https://..."); without it the app only uses the
// copy it carries.
var knowURL string

const knowFormat = 1

// route is an outside project that drives hardware Apple never wrote a driver
// for. All of them are young, so the app always calls them experimental.
type route struct {
	Key    string   `json:"key"`
	Name   string   `json:"name"`
	Link   string   `json:"link"`
	IDs    []string `json:"ids"`   // 8086:9a49, 10de:1e00-2fff, usb:0bda:b85b, hda:10ec0285
	First  int      `json:"first"` // Darwin versions the project says it covers
	Last   int      `json:"last"`
	State  T        `json:"state"` // what to expect, said before anything is built
	Before []Step   `json:"before,omitempty"`
	After  []Step   `json:"after,omitempty"`

	// How the app sets it up. Empty when the user installs it by hand.
	Area  T                            `json:"area,omitzero"` // devices only
	Kexts []string                     `json:"kexts,omitempty"`
	Off   []string                     `json:"off,omitempty"` // kexts it cannot run with
	Args  []string                     `json:"args,omitempty"`
	CSR   uint32                       `json:"csr,omitempty"`
	Props map[string]map[string]string `json:"props,omitempty"`
}

type packageInfo struct {
	Title   T                 `json:"title"`
	Route   string            `json:"route"`
	Kext    string            `json:"kext"` // must be loaded first
	Link    string            `json:"link"`
	Version string            `json:"version"`
	URL     string            `json:"url"`
	SHA     string            `json:"sha"`
	UndoURL string            `json:"undo_url"`
	UndoSHA string            `json:"undo_sha"`
	Needs   map[string]string `json:"needs"` // lowest release of each macOS
}

type knowledge struct {
	Format int      `json:"format"`
	Date   string   `json:"date"`
	App    string   `json:"app"` // the newest version of the app
	Get    string   `json:"get"` // and where to download it
	Routes []*route `json:"routes"`
	Soon   []struct {
		IDs  []string `json:"ids"`
		Why  T        `json:"why"`
		Link string   `json:"link"`
	} `json:"soon"`
	APU   []string `json:"apu"` // graphics inside AMD processors
	Kexts map[string]struct {
		Product, Path, Version, URL, SHA string
	} `json:"kexts"`
	Packages map[string]packageInfo `json:"packages"`
	Devices  []*route               `json:"devices"`
	// Translations of texts that this list brings: language, English, text.
	Lang     map[string]map[string]string `json:"lang"`
	Codecs   []Codec                      `json:"codecs"`
	Symptoms []json.RawMessage            `json:"symptoms"`
	Mac      *macInfo                     `json:"mac"`
}

var (
	know     *knowledge
	routes   map[string]*route
	symptoms []json.RawMessage
)

func init() {
	k, err := readKnow(knowJSON)
	if err != nil {
		panic(err)
	}
	k.use()
}

// use makes k the knowledge in effect.
func (k *knowledge) use() {
	if k.Mac == nil && know != nil { // a list from before the app knew about these
		k.Mac = know.Mac
	}
	know, routes = k, map[string]*route{}
	for _, r := range k.Routes {
		routes[r.Key] = r
	}
	for n, x := range k.Kexts {
		catalog[n], pinned[x.Product] = kextSrc{x.Product, x.Path}, release{x.Version, x.URL, x.SHA}
	}
	var own []Codec
	if err := json.Unmarshal(codecJSON, &own); err != nil {
		panic(err)
	}
	codecs = mergeCodecs(own, k.Codecs)
	symptoms = nil
	if err := json.Unmarshal(symptomJSON, &symptoms); err != nil {
		panic(err)
	}
	symptoms = append(symptoms, k.Symptoms...)
	troubles = gather(symptoms)
	forgetDicts()
	for id, p := range k.Packages {
		fixes[id] = Fix{Title: p.Title, Test: true, Live: func(a *App) error { return a.startPackage(id) }}
	}
}

// mergeCodecs adds new layouts, and codecs that were not there at all.
func mergeCodecs(own, more []Codec) []Codec {
	for _, c := range more {
		i := slices.IndexFunc(own, func(x Codec) bool { return x.ID == c.ID })
		if i < 0 {
			own = append(own, c)
			continue
		}
		for _, l := range c.Layouts {
			has := false
			for _, y := range own[i].Layouts {
				has = has || y.ID == l.ID
			}
			if !has {
				own[i].Layouts = append(own[i].Layouts, l)
			}
		}
	}
	return own
}

var (
	kextRe = regexp.MustCompile(`^[A-Za-z0-9_+-]{1,60}\.kext$`)
	keyRe  = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	idRe   = regexp.MustCompile(`^((usb:)?[0-9a-f]{4}:[0-9a-f]{4}(-[0-9a-f]{4})?|hda:[0-9a-f]{8})$`)
	propRe = regexp.MustCompile(`^PciRoot\(0x[0-9A-Fa-f]+\)(/Pci\(0x[0-9A-Fa-f]+,0x[0-9A-Fa-f]+\))+$`)
	linkRe = regexp.MustCompile(`^https://[A-Za-z0-9.-]+/[^\s"'<>]*$`)
	fileRe = regexp.MustCompile(`^https://(github\.com|raw\.githubusercontent\.com)/[^\s"'<>]+$`)
)

// readKnow parses knowledge and refuses anything it should not hold, because
// a newer copy comes from the internet and ends up in boot files.
func readKnow(b []byte) (*knowledge, error) {
	k := &knowledge{}
	if err := json.Unmarshal(b, k); err != nil {
		return nil, err
	}
	if k.Format != knowFormat {
		return nil, fmt.Errorf("know: format %d", k.Format)
	}
	var bad []string
	check := func(ok bool, what ...any) {
		if !ok {
			bad = append(bad, fmt.Sprint(what...))
		}
	}
	both := func(t T) bool { return t.Ar != "" && t.En != "" }
	sha := func(s string) bool { b, err := hex.DecodeString(s); return err == nil && len(b) == 32 }
	_, err := time.Parse("2006-01-02", k.Date)
	check(err == nil, "date ", k.Date)
	check(k.Get == "" || linkRe.MatchString(k.Get), "get ", k.Get)
	for l, m := range k.Lang {
		for en, x := range m {
			check(language(l) != nil && en != "" && x != "" && !strings.ContainsAny(x, "<>"), "text in ", l, ": ", en)
		}
	}
	ids := func(l []string, who string) {
		check(len(l) > 0, who, " has no ids")
		for _, x := range l {
			check(idRe.MatchString(x), who, " id ", x)
		}
	}
	for n, x := range k.Kexts {
		path := x.Path == "" || filepath.IsLocal(x.Path) && !strings.Contains(x.Path, "\\")
		check(kextRe.MatchString(n) && x.Product != "" && path && fileRe.MatchString(x.URL) && sha(x.SHA), "kext ", n)
	}
	for n, x := range k.Packages {
		_, taken := fixes[n] // must not stand in for a fix of the app itself
		if know != nil && taken {
			_, was := know.Packages[n]
			taken = !was
		}
		check(!taken, "package name ", n)
		check(keyRe.MatchString(n) && both(x.Title) && fileRe.MatchString(x.URL) && sha(x.SHA) && fileRe.MatchString(x.UndoURL) && sha(x.UndoSHA) &&
			strings.HasSuffix(x.URL, ".pkg") && linkRe.MatchString(x.Link) && x.Kext != "" && len(x.Needs) > 0, "package ", n)
	}
	seen := map[string]bool{}
	recipe := func(r *route, device bool) {
		if r == nil {
			check(false, "empty entry")
			return
		}
		check(keyRe.MatchString(r.Key) && !seen[r.Key] && r.Name != "" && linkRe.MatchString(r.Link) && both(r.State) && r.First > 0 && r.Last >= r.First, "entry ", r.Key)
		check(!device || both(r.Area) && len(r.Kexts) > 0, r.Key, " needs an area and kexts")
		seen[r.Key] = true
		ids(r.IDs, r.Key)
		for _, s := range append(slices.Clone(r.Before), r.After...) {
			check(both(s.T) && (!strings.HasPrefix(s.Code, "http") || linkRe.MatchString(s.Code)), r.Key, " step ", s.T.En)
		}
		for _, x := range r.Kexts {
			_, mine := k.Kexts[x]
			_, known := catalog[x]
			check(kextRe.MatchString(x) && (mine || known), r.Key, " kext ", x)
		}
		for _, x := range r.Off {
			check(kextRe.MatchString(x), r.Key, " off ", x)
		}
		for _, x := range r.Args {
			check(argRe.MatchString(x), r.Key, " argument ", x)
		}
		for p, m := range r.Props {
			check(propRe.MatchString(p), r.Key, " path ", p)
			for n, v := range m {
				_, err := hex.DecodeString(v)
				check(err == nil && n != "" && len(n) < 64, r.Key, " property ", n)
			}
		}
	}
	for _, r := range k.Routes {
		recipe(r, false)
	}
	for _, r := range k.Devices {
		recipe(r, true)
	}
	for _, x := range []string{"xe", "nvidia"} { // the code has steps of its own for these
		check(seen[x], "no route ", x)
	}
	for _, x := range k.Soon {
		ids(x.IDs, "soon")
		check(both(x.Why) && linkRe.MatchString(x.Link), "soon ", x.Link)
	}
	ids(k.APU, "apu")
	for _, c := range k.Codecs {
		ok := c.ID > 0 && c.Name != "" && c.Vendor != "" && len(c.Layouts) > 0
		for _, l := range c.Layouts {
			ok = ok && l.ID > 0
		}
		check(ok, "codec ", c.Name)
	}
	for _, x := range k.Symptoms {
		var s struct {
			ID, On, Link string
			T            T
			S            []T
			Fix          []string
		}
		check(json.Unmarshal(x, &s) == nil && s.ID != "" && s.On != "" && both(s.T) && len(s.S) > 0 && s.Fix != nil && (s.Link == "" || linkRe.MatchString(s.Link)), "symptom ", s.ID)
	}
	if m := k.Mac; m != nil {
		major := regexp.MustCompile(`^(10\.\d\d|\d\d)$`)
		check(major.MatchString(m.Latest) && m.Names[m.Latest] != "", "mac latest ", m.Latest)
		check(regexp.MustCompile(`^\d\d\.\d\d$`).MatchString(m.Ubuntu), "mac ubuntu ", m.Ubuntu)
		check(len(m.Boards) > 0 && len(m.T2) > 0 && len(m.Asahi) > 0, "mac lists")
		for v, l := range m.Boards {
			check(major.MatchString(v) && len(l) > 0, "mac boards ", v)
		}
	}
	if len(bad) > 0 {
		return nil, errors.New("know: " + strings.Join(bad, "; "))
	}
	return k, nil
}

func anyID(list []string, id string) bool {
	id = strings.ToLower(id)
	for _, x := range list {
		if x == id {
			return true
		}
		// a range covers the last four digits
		if lo, hi, ok := strings.Cut(x, "-"); ok && len(lo) == len(id) && lo[:len(lo)-4] == id[:len(id)-4] {
			n, _ := strconv.ParseUint(id[len(id)-4:], 16, 16)
			a, _ := strconv.ParseUint(lo[len(lo)-4:], 16, 16)
			b, _ := strconv.ParseUint(hi, 16, 16)
			if n >= a && n <= b {
				return true
			}
		}
	}
	return false
}

func (r *route) covers(id string) bool { return anyID(r.IDs, id) }

// found is a device a newer solution covers.
type found struct {
	R    *route
	Name string
}

// solved lists this machine's devices that an entry under "devices" covers.
func (f *Facts) solved() (out []found) {
	for _, r := range know.Devices {
		if f.Darwin < r.First || f.Darwin > r.Last {
			continue
		}
		add := func(id, name string) {
			if r.covers(id) && !slices.ContainsFunc(out, func(x found) bool { return x.R == r }) {
				if name == "" {
					name = id
				}
				out = append(out, found{r, name})
			}
		}
		for _, p := range f.PCI {
			add(p.ID(), p.Name)
		}
		for _, u := range f.USB {
			add(fmt.Sprintf("usb:%04x:%04x", u.Vendor, u.Product), u.Name)
		}
		for _, c := range f.Codecs {
			add(fmt.Sprintf("hda:%08x", c), "")
		}
	}
	return
}

// apply sets up what the entry describes.
func (r *route) apply(s *Stage) error {
	if len(r.Off) > 0 {
		s.disable(T{"بيتعارض مع " + r.Name, "conflicts with " + r.Name}, r.Off...)
	}
	for _, k := range r.Kexts {
		if err := s.addKext(k); err != nil {
			return err
		}
		if _, common := catalog[k]; common && pinned[catalog[k].Product].URL == "" {
			continue // Lilu and the like serve other kexts too
		}
		for _, e := range s.kexts() {
			if str(e, "BundlePath") == k {
				e["MinKernel"], e["MaxKernel"] = fmt.Sprintf("%d.0.0", r.First), fmt.Sprintf("%d.99.99", r.Last)
			}
		}
	}
	for _, a := range r.Args {
		name, _, _ := strings.Cut(a, "=")
		s.setBootArgs(isArg(name), a)
	}
	for _, p := range slices.Sorted(maps.Keys(r.Props)) {
		s.props(p, r.Props[p])
	}
	if r.CSR != 0 {
		s.csr(r.CSR)
	}
	return nil
}

func init() {
	fixes["know"] = Fix{Title: T{"تعريفات جديدة لقطع في جهازك", "New drivers for parts of this machine"}, Test: true, EFI: func(s *Stage, _ Params) error {
		n := 0
		if _, r := s.F.trial(); r != nil && r.Key != "xe" && len(r.Kexts) > 0 {
			if err := r.apply(s); err != nil {
				return err
			}
			n++
		}
		for _, x := range s.F.solved() {
			if err := x.R.apply(s); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return tErr{"مفيش تعريف جديد لحاجة في الجهاز ده", "There is no new driver for anything in this machine"}
		}
		return nil
	}}
}

func (a *App) knowPath() string { return filepath.Join(a.Data, "know.json") }

// loadKnow uses the copy downloaded last time, if it is newer than the one
// built in.
func (a *App) loadKnow() {
	b, err := os.ReadFile(a.knowPath())
	if err != nil {
		return
	}
	if k, err := readKnow(b); err == nil && k.Date > know.Date {
		k.use()
		a.store.forget()
	}
}

// freshKnow looks for newer knowledge, at most once in six hours. The caller
// holds the App's lock; nothing changes while a build is running.
func (a *App) freshKnow() {
	if knowURL == "" || time.Since(a.asked) < 6*time.Hour || a.job.View().Running {
		return
	}
	a.asked = time.Now()
	b, err := getWithin(knowURL, 8*time.Second)
	if err != nil {
		return // offline: what is here still works
	}
	k, err := readKnow(b)
	if err != nil || k.Date <= know.Date {
		return
	}
	k.use()
	a.store.forget()
	os.WriteFile(a.knowPath(), b, 0o600)
}

// newer returns the version to offer when this app is out of date.
func newer() string {
	if cmpv(parseVer(know.App), parseVer(appVersion)) > 0 && know.Get != "" {
		return know.App
	}
	return ""
}

// startPackage installs a graphics package that belongs to a route: a
// download checked against its hash, then Apple's own installer.
func (a *App) startPackage(id string) error {
	p, ok := know.Packages[id]
	if !ok {
		return errors.New("unknown package")
	}
	f := a.scanned()
	if !f.kext(p.Kext) {
		return tErr{p.Kext + " لازم يكون شغال الأول. ضيفه للـ EFI واعمل إعادة تشغيل.", p.Kext + " has to be running first. Add it to the EFI and restart."}
	}
	need, ok := p.Needs[strconv.Itoa(f.Major)]
	if !ok {
		return tErr{"التعريف ده لسه مش بيدعم نسخة ماك بتاعتك (" + f.MacOS + ").", "This driver does not support your version of macOS yet (" + f.MacOS + ")."}
	}
	if cmpv(parseVer(f.MacOS), parseVer(need)) < 0 {
		return tErr{"حدّث ماك الأول: افتح System Settings ثم General ثم Software Update. التعريف محتاج " + need + " أو أحدث، وعندك " + f.MacOS + ".",
			"Update macOS first: open System Settings > General > Software Update. The driver needs " + need + " or later, and this is " + f.MacOS + "."}
	}
	return a.job.start("package", func(ctx context.Context) (any, error) {
		dir := filepath.Join(a.Data, "packages")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		undo, err := a.store.file(p.UndoURL, p.UndoSHA)
		if err != nil {
			return nil, netErr(err)
		}
		sh := filepath.Join(dir, id+"-undo.sh")
		if err := os.WriteFile(sh, undo, 0o600); err != nil {
			return nil, err
		}
		pkg := filepath.Join(dir, p.SHA[:16]+".pkg")
		if fileHash(pkg) != p.SHA {
			what := T{"تنزيل " + p.Title.Ar, "Downloading: " + p.Title.En}
			if err := fetchBig(ctx, p.URL, "", pkg, func(d, t int64) { a.job.step(what, d, t) }); err != nil {
				return nil, netErr(err)
			}
			if fileHash(pkg) != p.SHA {
				os.Remove(pkg)
				return nil, errors.New("checksum mismatch, download rejected")
			}
		}
		a.job.step(T{"التركيب. ماك هيطلب الباسورد بتاعك.", "Installing. macOS will ask for your password."}, 0, 0)
		if err := a.saveUndo(id, [][]string{{"/bin/bash", sh}}, true); err != nil {
			return nil, err
		}
		if out, err := a.Run.Admin("/usr/sbin/installer", "-pkg", pkg, "-target", "/"); err != nil {
			os.Remove(a.undoPath(id))
			return nil, adminErr(out, err)
		}
		os.Remove(pkg)
		return map[string]any{"restart": true}, nil
	})
}
