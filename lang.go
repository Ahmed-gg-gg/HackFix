package main

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Texts are written in Arabic and English. Every other language is a file of
// lines "id<tab>text" in the folder lang, where en.txt says which English text
// an id stands for. A text that is missing there appears in English.
//
//go:embed lang
var langFS embed.FS

// Language is one the app speaks.
type Language struct {
	ID   string `json:"id"`
	Name string `json:"name"` // in the language itself
	RTL  bool   `json:"rtl"`
	Sep  string `json:"sep"` // between the items of a list
	En   string `json:"-"`   // for a message to an AI
	Mac  string `json:"-"`   // the installer's language, for prev-lang:kbd
	os   string // how systems write it, when that is not ID
}

var languages = []Language{
	{ID: "en", Name: "English", Sep: ", ", En: "English", Mac: "en-US:0"},
	{ID: "ar", Name: "العربية", RTL: true, Sep: "، ", En: "Egyptian Arabic", Mac: "ar:0"},
	{ID: "zh", Name: "简体中文", Sep: "、", En: "Simplified Chinese", Mac: "zh-Hans:0"},
	{ID: "zh-TW", Name: "繁體中文", Sep: "、", En: "Traditional Chinese (Taiwan)", Mac: "zh-Hant:0", os: "zh-hant zh-hk zh-mo"},
	{ID: "es", Name: "Español", Sep: ", ", En: "Spanish", Mac: "es-ES:0"},
	{ID: "hi", Name: "हिन्दी", Sep: ", ", En: "Hindi", Mac: "hi:0"},
	{ID: "pt", Name: "Português (Brasil)", Sep: ", ", En: "Brazilian Portuguese", Mac: "pt-BR:0"},
	{ID: "fr", Name: "Français", Sep: ", ", En: "French", Mac: "fr-FR:0"},
	{ID: "ru", Name: "Русский", Sep: ", ", En: "Russian", Mac: "ru-RU:0"},
	{ID: "de", Name: "Deutsch", Sep: ", ", En: "German", Mac: "de-DE:0"},
	{ID: "id", Name: "Bahasa Indonesia", Sep: ", ", En: "Indonesian", Mac: "id:0", os: "in"},
	{ID: "ja", Name: "日本語", Sep: "、", En: "Japanese", Mac: "ja-JP:0"},
	{ID: "tr", Name: "Türkçe", Sep: ", ", En: "Turkish", Mac: "tr-TR:0"},
	{ID: "ko", Name: "한국어", Sep: ", ", En: "Korean", Mac: "ko-KR:0"},
	{ID: "vi", Name: "Tiếng Việt", Sep: ", ", En: "Vietnamese", Mac: "vi:0"},
	{ID: "it", Name: "Italiano", Sep: ", ", En: "Italian", Mac: "it-IT:0"},
	{ID: "bn", Name: "বাংলা", Sep: ", ", En: "Bengali"},
	{ID: "ur", Name: "اردو", RTL: true, Sep: "، ", En: "Urdu"},
	{ID: "fa", Name: "فارسی", RTL: true, Sep: "، ", En: "Persian"},
}

func language(id string) *Language {
	for i := range languages {
		if languages[i].ID == id {
			return &languages[i]
		}
	}
	return nil
}

// matchLang finds the app's language for the ones a system prefers, such as
// "pt-PT" or "zh-Hant-TW".
func matchLang(want []string) *Language {
	for _, w := range want {
		w = strings.ToLower(strings.ReplaceAll(w, "_", "-"))
		for i := range languages {
			l := &languages[i]
			for _, id := range append(strings.Fields(l.os), strings.ToLower(l.ID)) {
				if strings.Contains(id, "-") && strings.HasPrefix(w, id) {
					return l
				}
			}
		}
		first, _, _ := strings.Cut(w, "-")
		for i := range languages {
			l := &languages[i]
			if l.ID == first || slices.Contains(strings.Fields(l.os), first) {
				return l
			}
		}
	}
	return &languages[0]
}

type pattern struct {
	re *regexp.Regexp
	to string
	n  int
}

// tongue translates from English into one language.
type tongue struct {
	Language
	m    map[string]string
	pats []pattern
}

var (
	placeRe = regexp.MustCompile(`\{\d\}`)
	latinRe = regexp.MustCompile(`[A-Za-z0-9]`)
	dictMu  sync.Mutex
	dicts   = map[string]*tongue{}
)

// readLang reads lines of "id<tab>text"; \n stands for a line break.
func readLang(id string) map[string]string {
	m := map[string]string{}
	b, _ := langFS.ReadFile("lang/" + id + ".txt")
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimRight(l, "\r"), "\t"); ok {
			m[k] = strings.ReplaceAll(v, `\n`, "\n")
		}
	}
	return m
}

// dictionary builds the dictionary of a language once. An updated list of
// solutions can bring translations of its own.
func dictionary(id string) *tongue {
	dictMu.Lock()
	defer dictMu.Unlock()
	if d := dicts[id]; d != nil {
		return d
	}
	l := language(id)
	if l == nil {
		l = &languages[0]
	}
	d := &tongue{Language: *l, m: map[string]string{}}
	if id != "en" && id != "ar" {
		en := readLang("en")
		for k, v := range readLang(id) {
			if en[k] != "" && v != "" {
				d.m[en[k]] = v
			}
		}
		for k, v := range know.Lang[id] {
			d.m[k] = v
		}
	}
	d.compile()
	dicts[id] = d
	return d
}

// compile prepares the texts that have something filled in.
func (d *tongue) compile() {
	for k, to := range d.m {
		if parts := placeRe.Split(k, -1); len(parts) > 1 {
			n := 0
			for i := range parts {
				n += len(parts[i])
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			d.pats = append(d.pats, pattern{regexp.MustCompile("(?s)^" + strings.Join(parts, "(.*?)") + "$"), to, n})
		}
	}
	slices.SortFunc(d.pats, func(a, b pattern) int {
		if a.n != b.n {
			return b.n - a.n
		}
		return strings.Compare(a.re.String(), b.re.String())
	})
}

func forgetDicts() {
	dictMu.Lock()
	clear(dicts)
	dictMu.Unlock()
}

func (d *tongue) fill(s string, a []string) string {
	return placeRe.ReplaceAllStringFunc(s, func(p string) string {
		n, _ := strconv.Atoi(p[1:2])
		if n < 1 || n > len(a) {
			return p
		}
		if d.RTL && latinRe.MatchString(a[n-1]) && !strings.HasPrefix(a[n-1], "\u2068") {
			return "\u2068" + a[n-1] + "\u2069"
		}
		return a[n-1]
	})
}

// known translates a whole text. Unless loose, nothing filled in may hold the
// end of a sentence, which would mean that two texts were put together.
func (d *tongue) known(x string, loose bool) (string, bool) {
	if r, ok := d.m[x]; ok {
		return r, true
	}
	for _, p := range d.pats {
		if g := p.re.FindStringSubmatch(x); g != nil {
			a := g[1:]
			if !loose && slices.ContainsFunc(a, func(s string) bool { return strings.Contains(s, ". ") }) {
				continue
			}
			for i := range a {
				a[i] = d.tr(a[i])
			}
			return d.fill(p.to, a), true
		}
	}
	return "", false
}

// tr translates an English text. ui/common.js does the same.
func (d *tongue) tr(x string) string {
	if d.ID == "en" || x == "" {
		return x
	}
	if y := strings.TrimLeft(x, " "); y != x {
		return x[:len(x)-len(y)] + d.tr(y)
	}
	if r, ok := d.known(x, false); ok {
		return r
	}
	for _, s := range []string{". ", ": ", " "} {
		keep := 0
		if s == ". " {
			keep = 1
		}
		for i := 1; i < len(x); i++ {
			if !strings.HasPrefix(x[i:], s) {
				continue
			}
			a, b := x[:i+keep], x[i+len(s):]
			ta, okA := d.known(a, false)
			tb, okB := d.known(b, false)
			if !okA && !okB {
				continue
			}
			if !okA {
				ta = d.tr(a)
			}
			if !okB {
				tb = d.tr(b)
			}
			return ta + s[keep:] + tb
		}
	}
	if r, ok := d.known(x, true); ok {
		return r
	}
	return x
}

// text is a message in the dictionary's language.
func (d *tongue) text(t T) string {
	if d.ID == "ar" {
		return t.Ar
	}
	return d.tr(t.En)
}

// --- What the app remembers about its user ---

type settings struct {
	Lang  string `json:"lang,omitempty"`
	Terms int    `json:"terms,omitempty"` // the version that was accepted
	Date  string `json:"date,omitempty"`
}

func (a *App) settingsFile() string { return filepath.Join(a.Data, "settings.json") }

func (a *App) loadSettings() (s settings) {
	b, _ := os.ReadFile(a.settingsFile())
	json.Unmarshal(b, &s)
	return
}

func (a *App) saveSettings(s settings) error {
	b, _ := json.Marshal(s)
	return os.WriteFile(a.settingsFile(), b, 0o600)
}

// speech is the language of the user: the one they chose, or the system's.
func (a *App) speech() *tongue {
	if a.lang == "" {
		a.lang = a.loadSettings().Lang
	}
	if language(a.lang) == nil {
		return dictionary("en")
	}
	return dictionary(a.lang)
}

func (a *App) agreed() bool { return a.loadSettings().Terms == termsVersion }

func (a *App) agree(version string) error {
	if version != strconv.Itoa(termsVersion) {
		return tErr{"الشروط اتغيرت. افتح الصفحة من جديد واقراها.", "The terms have changed. Open the page again and read them."}
	}
	s := a.loadSettings()
	s.Terms, s.Date = termsVersion, time.Now().Format("2006-01-02")
	return a.saveSettings(s)
}

func (a *App) langView(d *tongue) map[string]any {
	return map[string]any{"lang": d.Language, "dict": d.m}
}

// hello is the first thing a page asks for.
func (a *App) hello(want []string) map[string]any {
	d := a.speech()
	if language(a.lang) == nil {
		a.lang = matchLang(want).ID // not saved: the system's may change
		d = dictionary(a.lang)
	}
	m := a.langView(d)
	m["languages"], m["agreed"], m["terms"], m["privacy"], m["version"] = languages, a.agreed(), terms, privacy, strconv.Itoa(termsVersion)
	return m
}

func (a *App) speak(id string) (map[string]any, error) {
	if language(id) == nil {
		return nil, tErr{"اللغة دي مش موجودة", "This language is not available"}
	}
	a.lang = id
	s := a.loadSettings()
	s.Lang = id
	return a.langView(dictionary(id)), a.saveSettings(s)
}
