package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

var updateLang = flag.Bool("update", false, "write lang/en.txt from the texts in the source")

var (
	arabicRe = regexp.MustCompile(`[\x{0600}-\x{06ff}]`)
	wordsRe  = regexp.MustCompile(`[A-Za-z]{2}`)
	verbRe   = regexp.MustCompile(`%[-+0-9.]*[sdqXxvfg%]`)
	jsStr    = `'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`
	jsPair   = regexp.MustCompile(`\[(` + jsStr + `),(` + jsStr + `)\]`)
	jsLists  = regexp.MustCompile(`\[\[((?:(?:` + jsStr + `),?)+)\],\[((?:(?:` + jsStr + `),?)+)\]\]`)
	jsOne    = regexp.MustCompile(jsStr)
)

// template is the text of an expression, with "{}" for what is filled in.
func template(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return template(x.X)
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, err := strconv.Unquote(x.Value)
			return s, err == nil
		}
	case *ast.BinaryExpr:
		a, okA := template(x.X)
		b, okB := template(x.Y)
		return a + b, okA || okB
	case *ast.CallExpr:
		if s, ok := x.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Sprintf" {
			f, ok := template(x.Args[0])
			return unverb(f), ok
		}
	}
	return "{}", false
}

func unverb(f string) string {
	return verbRe.ReplaceAllStringFunc(f, func(v string) string {
		if v == "%%" {
			return "%"
		}
		return "{}"
	})
}

func number(s string) string {
	n := 0
	for strings.Contains(s, "{}") {
		n++
		s = strings.Replace(s, "{}", fmt.Sprintf("{%d}", n), 1)
	}
	return s
}

// appTexts collects every English text of the app, in the order of the source.
func appTexts(t *testing.T) (list []string) {
	seen := map[string]bool{}
	var add func(string)
	add = func(en string) {
		en = strings.TrimSpace(en)
		// What is filled in as a sentence of its own is a text of its own.
		en = strings.TrimPrefix(en, "{}. ")
		if strings.HasPrefix(en, "{} A ") {
			en = en[3:]
		}
		for _, end := range []string{".{}", ". {}"} {
			if e, ok := strings.CutSuffix(en, end); ok {
				en = e + "."
			}
		}
		if a, b, ok := strings.Cut(en, ".{} "); ok {
			add(a + ".")
			add(b)
			return
		}
		en = number(en)
		if bare := placeRe.ReplaceAllString(en, ""); wordsRe.MatchString(bare) && !seen[en] {
			seen[en] = true
			list = append(list, en)
		}
	}
	// The pages first: they hold what everyone sees.
	for _, f := range []string{"common.js", "index.html", "windows.html", "mac.html"} {
		b, err := os.ReadFile(filepath.Join("ui", f))
		if err != nil {
			t.Fatal(err)
		}
		un := strings.NewReplacer(`\'`, `'`, `\"`, `"`, `\n`, "\n")
		s := string(b)
		for _, m := range jsLists.FindAllStringSubmatch(s, -1) {
			for _, x := range jsOne.FindAllString(m[2], -1) {
				add(un.Replace(x[1 : len(x)-1]))
			}
		}
		for _, m := range jsPair.FindAllStringSubmatch(jsLists.ReplaceAllString(s, ""), -1) {
			if arabicRe.MatchString(m[1]) && !arabicRe.MatchString(m[2]) {
				add(un.Replace(m[2][1 : len(m[2])-1]))
			}
		}
	}
	files, _ := filepath.Glob("*.go")
	slices.SortFunc(files, func(a, b string) int { // the terms first
		if (a == "terms.go") != (b == "terms.go") {
			return map[bool]int{true: -1, false: 1}[a == "terms.go"]
		}
		return strings.Compare(a, b)
	})
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		p, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		pairs := func(l []ast.Expr) {
			for i := 0; i+1 < len(l); i++ {
				a, okA := template(l[i])
				b, okB := template(l[i+1])
				if okA && okB && arabicRe.MatchString(a) && !arabicRe.MatchString(b) {
					add(unverb(b))
				}
			}
		}
		ast.Inspect(p, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CompositeLit:
				pairs(x.Elts)
			case *ast.CallExpr:
				pairs(x.Args)
			case *ast.AssignStmt:
				pairs(x.Rhs)
				if v, ok := x.Lhs[0].(*ast.Ident); ok && len(x.Rhs) == 1 && (v.Name == "en" || strings.HasSuffix(v.Name, "En")) {
					if s, ok := template(x.Rhs[0]); ok {
						add(unverb(strings.TrimLeft(s, " ")))
					}
				}
			case *ast.ReturnStmt:
				pairs(x.Results)
			case *ast.ValueSpec:
				pairs(x.Values)
			}
			return true
		})
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			if ar, ok := x["ar"].(string); ok && arabicRe.MatchString(ar) {
				add(fmt.Sprint(x["en"]))
			}
			var k []string
			for n := range x {
				k = append(k, n)
			}
			slices.Sort(k)
			for _, n := range k {
				walk(x[n])
			}
		}
	}
	for _, b := range [][]byte{symptomJSON, knowJSON} {
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		walk(v)
	}
	return
}

func textID(en string) string {
	h := sha256.Sum256([]byte(en))
	return hex.EncodeToString(h[:4])
}

// lang/en.txt must hold exactly the texts of the app.
func TestLangSource(t *testing.T) {
	list := appTexts(t)
	var b strings.Builder
	seen := map[string]string{}
	for _, x := range list {
		id := textID(x)
		if seen[id] != "" {
			t.Fatalf("two texts with the id %s: %q and %q", id, seen[id], x)
		}
		seen[id] = x
		fmt.Fprintf(&b, "%s\t%s\n", id, strings.ReplaceAll(x, "\n", `\n`))
	}
	if *updateLang {
		if err := os.WriteFile("lang/en.txt", []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, _ := os.ReadFile("lang/en.txt")
	if string(have) != b.String() {
		t.Error("lang/en.txt is out of date: run  go test -run LangSource -update .  and translate what is new")
	}
	t.Log(len(list), "texts,", b.Len(), "bytes")
	// The same terms, for people who want to read them before downloading.
	page := func(list []Term, title string, get func(T) string) string {
		out := "# " + title + "\n"
		for i, x := range list {
			out += fmt.Sprintf("\n### %d. %s\n%s\n", i+1, get(x.Title), get(x.Text))
		}
		return out
	}
	for file, x := range map[string]struct {
		list   []Term
		en, ar string
	}{"TERMS.md": {terms, "Terms of use", "شروط الاستخدام"}, "PRIVACY.md": {privacy, "Privacy policy", "سياسة الخصوصية"}} {
		doc := page(x.list, x.en, func(t T) string { return t.En }) + "\n---\n\n<div dir=\"rtl\">\n\n" + page(x.list, x.ar, func(t T) string { return t.Ar }) + "\n</div>\n"
		if *updateLang {
			if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if have, _ := os.ReadFile(file); string(have) != doc {
			t.Error(file, "is out of date: run  go test -run LangSource -update .")
		}
	}
}

// heard collects the texts the app really shows while the other tests run.
var heard = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func hear(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var x any
	json.Unmarshal(b, &x)
	heard.Lock()
	defer heard.Unlock()
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			ar, ok := x["ar"].(string)
			if en, ok2 := x["en"].(string); ok && ok2 && ar != en {
				heard.m[en] = true
				return
			}
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(x)
}

// unheard returns what a language with every text of en.txt would still show
// in English. Names of parts and files are meant to stay.
func unheard() (left []string) {
	d := &tongue{Language: Language{ID: "xx"}, m: map[string]string{}}
	for _, en := range readLang("en") {
		var b strings.Builder
		b.WriteString("§")
		for _, p := range placeRe.FindAllString(en, -1) {
			b.WriteString(p + "§")
		}
		d.m[en] = b.String()
	}
	d.compile()
	word, setting := regexp.MustCompile(`(^|[ (])[a-z]{3,}($|[^=a-z])`), regexp.MustCompile(`\S+[-=]\S+`)
	for x := range heard.m {
		if r := d.tr(x); word.MatchString(setting.ReplaceAllString(r, "")) {
			left = append(left, r+"   <-   "+x)
		}
	}
	slices.Sort(left)
	return
}

// Everything a page receives for every machine is a text of en.txt.
func TestPagesSpeak(t *testing.T) {
	for _, m := range machines {
		a, _ := stickApp(t, m.pc(), "")
		if err := a.agree(fmt.Sprint(termsVersion)); err != nil {
			t.Fatal(err)
		}
		h := a.handler("tok", func() {})
		ask := func(path, body string) {
			r := httptest.NewRequest("POST", "http://127.0.0.1:1/api/"+path, strings.NewReader(body))
			r.Header.Set("X-Token", "tok")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var v any
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
				t.Errorf("%s %s: %d %.200s", m.id, path, w.Code, w.Body)
			}
			hear(v)
		}
		ask("pc/scan", "{}")
		for _, v := range versions {
			if _, blocked := m.pc().evaluate(v); !blocked {
				ask("pc/options", `{"macos":"`+v.ID+`"}`)
			}
		}
	}
	for _, d := range []string{"zbook", "latitude", "ryzen"} {
		f := scan(Runner{"testdata/" + d})
		hear(diagnose(f))
	}
	for _, x := range fixes {
		hear(x.Title)
	}
	for _, x := range troubles {
		hear([]any{x.Title, x.First, x.Words, x.End})
	}
	hear(aiStages)
	hear(terms)
	for _, k := range []string{"arm", "t2", "intel"} {
		mac := &Mac{Kind: k, Other: true, Name: "Mac"}
		hear(mac.guide(mac.last(), nil))
	}
}

// Every language holds every text, with everything that is filled in and with
// the names nobody should translate.
func TestTranslations(t *testing.T) {
	en := readLang("en")
	name := regexp.MustCompile(`[\w-]+\.(?:kext|efi|plist|com|zip|html)\b|EFI/[\w/]+|HACKFIX|EXITBS|-wegnoegpu|sntp -sS|OpenCore|HackFix|\b[0-9A-Fa-f]{8}\b`)
	places := func(s string) []string {
		l := placeRe.FindAllString(s, -1)
		slices.Sort(l)
		return l
	}
	files, err := langFS.ReadDir("lang")
	if err != nil || len(files) != len(languages)-1 { // Arabic is in the source
		t.Errorf("%d files for %d languages (%v)", len(files), len(languages), err)
	}
	for _, l := range languages {
		if l.ID == "en" || l.ID == "ar" {
			continue
		}
		have := readLang(l.ID)
		for id, x := range en {
			y := have[id]
			if y == "" {
				t.Errorf("%s: %s is missing: %.60s", l.ID, id, x)
				continue
			}
			if !slices.Equal(places(x), places(y)) || strings.Contains(y, "<") && !strings.Contains(x, "<") {
				t.Errorf("%s: %s does not fit: %.80q", l.ID, id, y)
			}
			for _, n := range name.FindAllString(x, -1) {
				if !strings.Contains(y, n) {
					t.Errorf("%s: %s lost %s: %.80q", l.ID, id, n, y)
				}
			}
		}
		for id := range have {
			if en[id] == "" {
				t.Errorf("%s: %s belongs to no text", l.ID, id)
			}
		}
	}
}
