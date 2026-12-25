package main

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const siteCSS = `:root{color-scheme:light dark;--bg:light-dark(#fff,#0a0d18);--ink:light-dark(#0b0f1c,#f1f4ff);--mute:light-dark(#4b5573,#a5afcc);--line:light-dark(#c9d3f5,#2a3353);--blue:light-dark(#1240e0,#8ea6ff)}
*{box-sizing:border-box;min-width:0}body{margin:0;background:var(--bg);color:var(--ink);font:18px/1.6 -apple-system,"SF Arabic","Segoe UI",Tahoma,sans-serif}
.in{max-width:1080px;margin:auto;padding-inline:max(5vw,20px)}
.top{background:#1240e0;color:#fff;padding-bottom:210px}.bar{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-block:18px}
.bar b{font-size:22px}select{font:inherit;font-size:16px;min-height:44px;max-width:60%;padding:6px 12px;border-radius:8px;border:1px solid #ffffff88;background:#1240e0;color:#fff}
h1{font-size:clamp(34px,6vw,62px);line-height:1.12;letter-spacing:-.015em;margin:40px 0 14px;max-width:17ch;text-wrap:balance}:lang(ar) h1,:lang(ur) h1,:lang(fa) h1,:lang(hi) h1,:lang(bn) h1{letter-spacing:0;line-height:1.3}
.lead{font-size:20px;margin:0 0 30px;max-width:48ch}
.get{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr));gap:14px;max-width:820px}
.get a{display:block;background:#fff;color:#0b0f1c;border-radius:12px;padding:16px 20px;text-decoration:none}.get b{display:block;font-size:20px;color:#1240e0}.get span{display:block;font-size:16px;line-height:1.5}
.get a:hover{background:#eef2ff}:focus-visible{outline:3px solid #ffb300;outline-offset:3px}
.shot{margin-top:-170px}.shot img{display:block;width:100%;height:auto;border-radius:14px;border:1px solid var(--line);box-shadow:0 24px 60px #0b0f1c33}
.ask{color:var(--mute);font-size:16px;max-width:76ch;margin:22px 0 0}
dl{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,260px),1fr));gap:34px 44px;margin:64px 0}dt{font-size:22px;font-weight:700;line-height:1.3;margin-bottom:6px}dd{margin:0;color:var(--mute)}
.new{border-block:1px solid var(--line);padding-block:26px}.new h2{font-size:26px;margin:0 0 4px}.new p{margin:0;max-width:66ch}
footer{padding-block:28px 60px;display:flex;flex-wrap:wrap;gap:8px 26px;font-size:16px}a{color:var(--blue)}`

// TestSite writes the project's web page in every language to docs/, which
// GitHub Pages can serve, and checks that it is up to date.
func TestSite(t *testing.T) {
	repo, ok := strings.CutSuffix(know.Get, "/releases/latest")
	dir := "docs"
	if !ok {
		if repo, dir = "https://github.com/OWNER/HackFix", os.Getenv("SITE"); dir == "" {
			t.Skip("data/know.json does not say yet where the project lives")
		}
	}
	p := strings.Split(repo, "/")
	base := "https://" + strings.ToLower(p[3]) + ".github.io/" + p[4] + "/"
	put := func(name, s string) {
		t.Helper()
		f := filepath.Join(dir, name)
		if *updateLang || dir != "docs" {
			os.MkdirAll(filepath.Dir(f), 0o755)
			if err := os.WriteFile(f, []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if have, _ := os.ReadFile(f); string(have) != s {
			t.Error(f, "is out of date: run  go test -run Site -update .")
		}
	}
	at := func(id string) string {
		if id == "en" {
			return ""
		}
		return id + "/"
	}
	// The app's own texts, looked up by their English beginning.
	own := func(d *tongue, en string) string {
		if d.ID == "ar" {
			b, _ := os.ReadFile("ui/common.js")
			w, _ := os.ReadFile("ui/windows.html")
			s := string(b) + string(w)
			if i := strings.Index(s, "','"+strings.ReplaceAll(en, "'", `\'`)+"']"); i > 0 {
				return s[strings.LastIndex(s[:i], "['")+2 : i]
			}
			t.Fatal("no Arabic for ", en)
		}
		return d.tr(en)
	}
	links, options := "", ""
	for _, l := range languages {
		links += fmt.Sprintf("<link rel=\"alternate\" hreflang=\"%s\" href=\"%s%s\">\n", l.ID, base, at(l.ID))
		options += fmt.Sprintf(`<option value="%s" lang="%s">%s</option>`, at(l.ID), l.ID, l.Name)
	}
	links += fmt.Sprintf("<link rel=\"alternate\" hreflang=\"x-default\" href=\"%s\">\n", base)
	smap := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">\n"
	for _, l := range languages {
		d := dictionary(l.ID)
		h := func(x T) string { return html.EscapeString(d.text(x)) }
		o := func(en string) string { return html.EscapeString(own(d, en)) }
		up, rtl, move := "../", "ltr", ""
		if l.ID == "en" {
			// Somebody who comes for the first time gets their own language.
			var ids []string
			for _, x := range languages[1:] {
				ids = append(ids, `"`+x.ID+`"`)
			}
			up, move = "", `if(!sessionStorage.seen){sessionStorage.seen=1;const h=[`+strings.Join(ids, ",")+`];for(const n of navigator.languages){const a=n.toLowerCase(),i=/^zh-(tw|hk|mo|hant)/.test(a)?"zh-TW":a.split("-")[0];if(i==="en")break;if(h.includes(i)){location.replace(i+"/");break}}}`
		}
		if l.RTL {
			rtl = "rtl"
		}
		item := func(title, text string) string {
			return "<div><dt>" + title + "</dt><dd>" + text + "</dd></div>\n"
		}
		put(at(l.ID)+"index.html", `<!DOCTYPE html>
<html lang="`+l.ID+`" dir="`+rtl+`">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>HackFix: `+h(site.title)+`</title>
<meta name="description" content="`+h(site.winT)+" "+h(site.macT)+" "+h(site.lead)+`">
<meta property="og:title" content="HackFix"><meta property="og:description" content="`+h(site.title)+`"><meta property="og:image" content="`+base+`img/card.png"><meta property="og:url" content="`+base+at(l.ID)+`"><meta name="twitter:card" content="summary_large_image">
<link rel="canonical" href="`+base+at(l.ID)+`"><link rel="icon" href="`+up+`img/icon.png">
`+links+`<style>`+siteCSS+`</style>
</head>
<body>
<div class="top"><div class="in"><div class="bar"><b>HackFix</b><select id="lang" aria-label="`+o("Language")+`">`+strings.Replace(options, `value="`+at(l.ID)+`"`, `value="`+at(l.ID)+`" selected`, 1)+`</select></div>
<h1>`+h(site.title)+`</h1><p class="lead">`+h(site.lead)+`</p>
<div class="get"><a href="`+repo+`/releases/latest/download/HackFix-Windows.zip"><b>`+h(site.win)+`</b><span>`+h(site.winT)+`</span></a><a href="`+repo+`/releases/latest/download/HackFix-Mac.zip"><b>`+h(site.mac)+`</b><span>`+h(site.macT)+`</span></a></div>
</div></div>
<main class="in"><div class="shot"><img src="`+up+`img/`+l.ID+`.webp" width="1650" height="1140" alt="HackFix"></div>
<p class="ask">`+h(site.ask)+`</p>
<dl>
`+item(o("Prepare the USB drive"), o("HackFix knows every part of your machine and gives each one its driver by itself. There is nothing for you to choose."))+
			item(o("What does not work?"), o("Press what you see. HackFix tries the solution that suits your machine, and the next one if that does not help."))+
			item(o("Privacy policy"), h(privacy[0].Text))+`</dl>
<section class="new"><h2>`+h(site.new)+`</h2><p>`+h(site.tell)+` <a href="`+repo+`/issues">GitHub Issues</a></p></section>
<footer><a href="`+repo+`">`+h(site.source)+`</a><a href="`+repo+`/blob/main/TERMS.md">`+o("Terms of use")+`</a><a href="`+repo+`/blob/main/PRIVACY.md">`+o("Privacy policy")+`</a></footer>
</main>
<script>document.getElementById("lang").onchange=e=>{location.href="`+strings.TrimSuffix(up+"x", "x")+`"+e.target.value||"./"};`+move+`</script>
</body>
</html>
`)
		smap += "<url><loc>" + base + at(l.ID) + "</loc></url>\n"
	}
	put("sitemap.xml", smap+"</urlset>\n")
	put(".nojekyll", "")
}
