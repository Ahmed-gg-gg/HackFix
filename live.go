package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// pref is one macOS preference.
type pref struct {
	host             bool // per-machine copy
	domain, key, typ string
	val              string
}

func (p pref) cmd(verb string, more ...string) []string {
	c := []string{"defaults"}
	if p.host {
		c = append(c, "-currentHost")
	}
	return append(append(c, verb, p.domain, p.key), more...)
}

// prefFix writes preferences after recording how to put the old values back.
func prefFix(id string, ps ...pref) func(*App) error {
	return func(a *App) error {
		var undo, set [][]string
		for _, p := range ps {
			c := p.cmd("read")
			old := strings.TrimSpace(a.Run.Out("defaults-"+p.key, c[0], c[1:]...))
			if p.typ == "-bool" && old != "" {
				old = map[bool]string{true: "true", false: "false"}[old == "1"]
			}
			if old == "" {
				undo = append(undo, p.cmd("delete"))
			} else {
				undo = append(undo, p.cmd("write", p.typ, old))
			}
			set = append(set, p.cmd("write", p.typ, p.val))
		}
		if err := a.saveUndo(id, undo, false); err != nil {
			return err
		}
		return a.runAll(set)
	}
}

func adminFix(argv ...string) func(*App) error {
	return func(a *App) error { return adminErr(a.Run.Admin(argv...)) }
}

const netDir = "/Library/Preferences/SystemConfiguration"

var liveFixes = map[string]Fix{
	"tap-click": {Title: T{"اللمس للضغط", "Tap to click"}, Live: prefFix("tap-click",
		pref{false, "com.apple.AppleMultitouchTrackpad", "Clicking", "-bool", "true"},
		pref{false, "com.apple.driver.AppleBluetoothMultitouch.trackpad", "Clicking", "-bool", "true"},
		pref{true, "NSGlobalDomain", "com.apple.mouse.tapBehavior", "-int", "1"})},
	"fn-keys": {Title: T{"زراير F1 لـ F12 تشتغل عادي من غير Fn", "Use F1 to F12 as standard keys"}, Live: prefFix("fn-keys",
		pref{false, "NSGlobalDomain", "com.apple.keyboard.fnState", "-bool", "true"})},
	"scroll": {Title: T{"السكرول زي الويندوز", "Scroll the way Windows does"}, Live: prefFix("scroll",
		pref{false, "NSGlobalDomain", "com.apple.swipescrolldirection", "-bool", "false"})},
	"key-hold": {Title: T{"تكرار الحرف لما تفضل دايس", "Repeat a letter while its key is held"}, Live: prefFix("key-hold",
		pref{false, "NSGlobalDomain", "ApplePressAndHoldEnabled", "-bool", "false"})},
	"restart-audio":     {Title: T{"إعادة تشغيل الصوت", "Restart audio"}, Live: adminFix("/usr/bin/killall", "coreaudiod")},
	"restart-bluetooth": {Title: T{"إعادة تشغيل البلوتوث", "Restart Bluetooth"}, Live: adminFix("/usr/bin/killall", "bluetoothd")},
	"clock":             {Title: T{"ظبط الساعة من الإنترنت", "Set the clock from the internet"}, Live: adminFix("/usr/bin/sntp", "-sS", "time.apple.com")},
	"dns":               {Title: T{"تنضيف ذاكرة DNS", "Clear the DNS cache"}, Live: adminFix("/bin/sh", "-c", "/usr/bin/dscacheutil -flushcache; /usr/bin/killall -HUP mDNSResponder")},
	"spotlight":         {Title: T{"إعادة بناء فهرس البحث", "Rebuild the Spotlight index"}, Live: adminFix("/usr/bin/mdutil", "-E", "/")},
	"net-reset": {Title: T{"مسح إعدادات كروت الشبكة", "Reset network interfaces"}, Live: func(a *App) error {
		// macOS writes both files again at the next start. The copies kept
		// next to them are what undo puts back.
		files := []string{"NetworkInterfaces.plist", "preferences.plist"}
		var undo [][]string
		sh := "set -e; cd " + netDir + "; "
		for _, f := range files {
			sh += fmt.Sprintf("[ -f %s.hackfix ] || cp -p %s %s.hackfix; ", f, f, f)
			undo = append(undo, []string{"/bin/mv", "-f", netDir + "/" + f + ".hackfix", netDir + "/" + f})
		}
		if err := a.saveUndo("net-reset", undo, true); err != nil {
			return err
		}
		if a.Run.Fixture != "" {
			return nil
		}
		return adminErr(a.Run.Admin("/bin/sh", "-c", sh+"rm -f "+strings.Join(files, " ")))
	}},
	"sleep": {Title: T{"ظبط إعدادات النوم", "Fix sleep settings"}, Live: func(a *App) error {
		undo, set := pmPlan(a.Run.Out("pmset-custom", "pmset", "-g", "custom"))
		if len(set) == 0 {
			return tErr{"إعدادات النوم مظبوطة أصلًا", "No sleep setting needs changing"}
		}
		if err := a.saveUndo("sleep", undo, true); err != nil {
			return err
		}
		return adminErr(a.Run.Admin(set...))
	}},
}

func adminErr(out string, err error) error {
	if err == nil || err == errCancelled {
		return err
	}
	return fmt.Errorf("%s", strings.TrimSpace(out+" "+err.Error()))
}

// Settings that wake a PC or write its memory to disk for no benefit.
var pmKeys = []string{"hibernatemode", "powernap", "tcpkeepalive", "proximitywake", "womp", "standby", "autopoweroff"}

// pmPlan reads "pmset -g custom" and returns the commands that restore the
// present values, per power source, and the one that turns the settings off.
func pmPlan(custom string) (undo [][]string, set []string) {
	want := map[string]bool{}
	for _, k := range pmKeys {
		want[k] = true
	}
	src, seen := "", map[string]bool{}
	for _, l := range strings.Split(custom, "\n") {
		switch {
		case strings.HasPrefix(l, "Battery"):
			src = "-b"
		case strings.HasPrefix(l, "AC"):
			src = "-c"
		}
		w := strings.Fields(l)
		if src == "" || len(w) != 2 || !want[w[0]] || w[1] == "0" {
			continue
		}
		undo = append(undo, []string{"/usr/bin/pmset", src, w[0], w[1]})
		if !seen[w[0]] {
			seen[w[0]] = true
			set = append(set, w[0], "0")
		}
	}
	if len(set) > 0 {
		set = append([]string{"/usr/bin/pmset", "-a"}, set...)
	}
	return
}

type undoRec struct {
	Cmds  [][]string
	Admin bool
}

func (a *App) undoPath(id string) string { return filepath.Join(a.Data, "undo", id+".json") }

// saveUndo keeps the first saved state, so repeating a fix can't lose it.
func (a *App) saveUndo(id string, cmds [][]string, admin bool) error {
	p := a.undoPath(id)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(undoRec{cmds, admin})
	return os.WriteFile(p, b, 0o600)
}

func (a *App) undo(id string) error {
	b, err := os.ReadFile(a.undoPath(id))
	if err != nil {
		return err
	}
	var u undoRec
	if err := json.Unmarshal(b, &u); err != nil {
		return err
	}
	if u.Admin {
		// One password prompt: run all commands in a single shell.
		var lines []string
		for _, c := range u.Cmds {
			for i := range c {
				c[i] = "'" + strings.ReplaceAll(c[i], "'", `'\''`) + "'"
			}
			lines = append(lines, strings.Join(c, " "))
		}
		err = adminErr(a.Run.Admin("/bin/sh", "-c", strings.Join(lines, " && ")))
	} else {
		err = a.runAll(u.Cmds)
	}
	if err != nil {
		return err
	}
	return os.Remove(a.undoPath(id))
}

func (a *App) runAll(cmds [][]string) error {
	for _, c := range cmds {
		if err := a.Run.User(c[0], c[1:]...); err != nil {
			return err
		}
	}
	return nil
}
