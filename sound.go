package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Sound that worked and then stopped. The driver is there, so other settings
// for it would only make things worse; it is the output, the sound service or
// the amplifier behind the speakers that has to be brought back.

const (
	audioDir  = "/Library/Preferences/Audio"
	ampDir    = "/Library/Application Support/HackFix"
	ampDaemon = "/Library/LaunchDaemons/app.hackfix.sound.plist"
)

//go:embed scripts/amp.sh
var ampScript []byte

const ampPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>app.hackfix.sound</string>
<key>ProgramArguments</key><array><string>/bin/sh</string><string>` + ampDir + `/amp.sh</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><true/>
</dict></plist>
`

// ampInstall runs as the administrator. What was copied is compared with what
// the app downloaded before anything of it may start.
const ampInstall = `set -e; D='` + ampDir + `'; P='` + ampDaemon + `'
/bin/launchctl bootout system "$P" 2>/dev/null || true
/bin/rm -rf "$D"; /bin/mkdir -p "$D"
/usr/bin/install -o root -g wheel -m 755 "$1/alc-verb" "$D/alc-verb"
/usr/bin/install -o root -g wheel -m 644 "$1/amp.sh" "$D/amp.sh"
/usr/bin/install -o root -g wheel -m 644 "$1/app.hackfix.sound.plist" "$P"
printf '%s' "$2" | /usr/bin/shasum -a 256 -c - >/dev/null || { /bin/rm -rf "$D" "$P"; echo "ERR checksum mismatch"; exit 1; }
/bin/launchctl bootstrap system "$P"`

const ampRemove = "/bin/launchctl bootout system " + ampDaemon + " 2>/dev/null; /bin/rm -rf '" + ampDaemon + "' '" + ampDir + "'"

func speakers(a *App) bool { return a.scanned().BuiltinOut }

// hpAmp tells whether the speakers hang on an amplifier that Linux has to
// switch on for this chip on HP laptops (ALC285_FIXUP_HP_GPIO_AMP_INIT).
func (f *Facts) hpAmp() bool {
	m := strings.ToLower(f.Machine)
	c := f.codec()
	return f.Laptop && c != nil && c.ID == 0x10ec0285 && (strings.HasPrefix(m, "hp ") || strings.Contains(m, "hewlett"))
}

// amps prepares for sound-amp, which talks to the audio chip through
// AppleALC once that has been told to allow it.
func amps(s *Stage, _ string) []remedy {
	if !s.F.hpAmp() || !s.hasKext("AppleALC.kext") {
		return nil
	}
	return []remedy{tryArg("alcverbs=1")}
}

var soundFixes = map[string]Fix{
	"sound-on": {Title: T{"رجوع الصوت للسماعات", "Bring the sound back to the speakers"}, Can: speakers, Live: soundOn},
	"sound-nap": {Title: T{"نوم وصحيان عشان كارت الصوت يبدأ من جديد", "A short sleep, so the audio chip starts afresh"}, Can: speakers,
		Warn: T{"احفظ شغلك الأول. الجهاز هينام حوالي نص دقيقة ويصحى لوحده. لو ماصحيش، دوس على زرار الباور مرة واحدة.",
			"Save your work first. The machine goes to sleep for about half a minute and wakes up by itself. If it does not, press the power button once."},
		Live: func(a *App) error {
			if a.Run.Fixture != "" {
				return nil
			}
			return adminErr(a.Run.Admin("/bin/sh", "-c", "/usr/bin/pmset relative wake 30; /usr/bin/pmset sleepnow; sleep 5"))
		}},
	"sound-amp": {Title: T{"تشغيل مكبّر السماعات مع كل فتح وكل صحيان (HP)", "Switch the speaker amplifier on at every start and wake (HP)"}, Test: true, Back: true, Live: soundAmp,
		Can: func(a *App) bool {
			f := a.scanned()
			return f.hpAmp() && f.kext("as.vit9696.AppleALC") && f.arg("alcverbs=1")
		}},
}

// soundOn sets macOS's own sound settings aside, which makes it choose the
// built-in speakers again, restarts the sound service and turns the volume up.
func soundOn(a *App) error {
	var undo [][]string
	sh := "cd " + audioDir + " && "
	for _, f := range []string{"com.apple.audio.DeviceSettings.plist", "com.apple.audio.SystemSettings.plist"} {
		sh += "{ [ ! -f " + f + " ] || { [ -f " + f + ".hackfix ] || cp -p " + f + " " + f + ".hackfix; rm -f " + f + "; }; }; "
		undo = append(undo, []string{"/bin/sh", "-c", "[ ! -f " + audioDir + "/" + f + ".hackfix ] || /bin/mv -f " + audioDir + "/" + f + ".hackfix " + audioDir + "/" + f})
	}
	if err := a.saveUndo("sound-on", append(undo, []string{"/usr/bin/killall", "coreaudiod"}), true); err != nil {
		return err
	}
	if a.Run.Fixture != "" {
		return nil
	}
	if err := adminErr(a.Run.Admin("/bin/sh", "-c", sh+"/usr/bin/killall coreaudiod; sleep 2")); err != nil {
		return err
	}
	return a.Run.User("/usr/bin/osascript", "-e", "set volume output volume 60 without output muted")
}

// verbTool takes the program that talks to the audio chip out of the same
// release that AppleALC comes from.
func (s *Store) verbTool() ([]byte, error) {
	b, err := s.release("AppleALC")
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	f, err := z.Open("alc-verb")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 8<<20))
}

// ampFiles writes what the service needs and returns the checksums of where
// it goes.
func ampFiles(dir string, tool []byte) (sums string, err error) {
	for _, x := range []struct {
		name, to string
		b        []byte
	}{{"alc-verb", ampDir + "/alc-verb", tool}, {"amp.sh", ampDir + "/amp.sh", ampScript}, {"app.hackfix.sound.plist", ampDaemon, []byte(ampPlist)}} {
		if err := os.WriteFile(filepath.Join(dir, x.name), x.b, 0o600); err != nil {
			return "", err
		}
		h := sha256.Sum256(x.b)
		sums += hex.EncodeToString(h[:]) + "  " + x.to + "\n"
	}
	return
}

// soundAmp installs a small service that repeats what Linux does for these
// laptops. It lives in a folder only the administrator can write to.
func soundAmp(a *App) error {
	tool, err := a.store.verbTool()
	if err != nil {
		return netErr(err)
	}
	dir, err := os.MkdirTemp("", "hackfix-amp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	sums, err := ampFiles(dir, tool)
	if err != nil {
		return err
	}
	if err := a.saveUndo("sound-amp", [][]string{{"/bin/sh", "-c", ampRemove}}, true); err != nil {
		return err
	}
	if a.Run.Fixture != "" {
		return nil
	}
	out, err := a.Run.Admin("/bin/sh", "-c", ampInstall, "sh", dir, sums)
	if err != nil {
		os.Remove(a.undoPath("sound-amp"))
	}
	return adminErr(out, err)
}

// --- The other new solutions ---

// outputs walks through what makes an external monitor on Intel graphics
// work: the kind of connector first, then the number it is wired to.
func outputs(s *Stage, _ string) (l []remedy) {
	work, _ := s.F.screens()
	for _, g := range work {
		if navi(g) {
			l = append(l, tryFix("navi"))
		}
	}
	g := s.F.intelGPU()
	if o := option("igpu"); g == nil || !o.show(s) || s.ownGraphics() != "" {
		return l
	}
	set := func(id string, m map[string]string) {
		m["framebuffer-patch-enable"] = "01000000"
		l = append(l, remedy{id, func(s *Stage) error {
			if err := s.addGreen(); err != nil {
				return err
			}
			d := sub(s.Cfg, "DeviceProperties", "Add", igpuPath)
			for k := range d { // left by an earlier try
				if strings.HasPrefix(k, "framebuffer-con") {
					delete(d, k)
				}
			}
			s.props(igpuPath, m)
			return nil
		}})
	}
	hdmi := map[string]string{}
	first := map[bool]int{true: 1, false: 0}[s.F.Laptop] // a laptop's panel is number 0
	for i := first; i < 3; i++ {
		c := "framebuffer-con" + strconv.Itoa(i)
		hdmi[c+"-enable"], hdmi[c+"-type"] = "01000000", "00080000"
	}
	set("outputs hdmi", hdmi)
	gen, _, _ := intelGPU(g.Device)
	if !s.F.Laptop || gen == "Ice Lake" {
		o, now := option("igpu"), ""
		now = o.get(s)
		for _, c := range o.list(s) {
			if c.V != now {
				l = append(l, tryOpts("igpu "+c.V, map[string]string{"igpu": c.V}))
			}
		}
		return l
	}
	for _, kind := range [][2]string{{"hdmi", "00080000"}, {"dp", "00040000"}} {
		for _, bus := range []string{"05", "04", "06", "01", "02"} {
			set("output "+kind[0]+" "+bus, map[string]string{
				"framebuffer-con1-enable": "01000000", "framebuffer-con1-index": "01", "framebuffer-con1-busid": bus, "framebuffer-con1-type": kind[1],
				"framebuffer-con2-enable": "01000000", "framebuffer-con2-index": "02", "framebuffer-con2-busid": "00"})
		}
	}
	return l
}

// models tries the Mac models this macOS supports, newest first.
func models(s *Stage, _ string) (l []remedy) {
	if o := option("smbios"); o.show == nil || o.show(s) {
		now, all := o.get(s), o.list(s)
		for i := len(all) - 1; i >= 0 && len(l) < 3; i-- {
			if all[i].V != now {
				l = append(l, tryOpts("smbios "+all[i].V, map[string]string{"smbios": all[i].V}))
			}
		}
	}
	return append(l, tryArg("-no_compat_check"))
}

// cables adds the driver of every network card the app knows.
func cables(s *Stage, _ string) (l []remedy) {
	for _, p := range s.F.pci(0x0200) {
		id := "ethernet-" + strings.ToLower(ethKext(p))
		if p.Vendor == 0x1d6a {
			id = "ethernet-aquantia"
		}
		if _, ok := fixes[id]; ok {
			l = append(l, tryFix(id))
		}
	}
	return
}

// fixShutdown makes macOS cut the power of the USB controller at the end. The
// firmware's own method is renamed and called from the new one.
func fixShutdown(s *Stage, _ Params) error {
	m := readACPI(s.F.DSDT)
	usb, pts := m.child(0x140000), m.get(`\_PTS`)
	if bytes.Contains(s.F.DSDT, []byte("ZPTS")) || usb == "" || m.get(usb+".PMEE") == nil || pts == nil || pts.Kind != "method" {
		return tErr{"الـ BIOS بتاع الجهاز ده مش من النوع اللي الإصلاح ده بيشتغل معاه", "The firmware of this machine is not the kind this fix works with"}
	}
	i := pts.Start + bytes.Index(s.F.DSDT[pts.Start:pts.End], []byte("_PTS"))
	if i+5 > len(s.F.DSDT) || s.F.DSDT[i+4]&7 != 1 {
		return errors.New("_PTS takes no argument here")
	}
	find := append([]byte{}, s.F.DSDT[i:i+5]...)
	if err := s.addSSDT("SSDT-Shutdown.aml", ssdtShutdown(usb)); err != nil {
		return err
	}
	acpi := sub(s.Cfg, "ACPI")
	l := entries(acpi, "Patch")
	for _, e := range l {
		if b, _ := e["Find"].([]byte); bytes.Equal(b, find) {
			e["Enabled"] = true
			return nil
		}
	}
	setEntries(acpi, "Patch", append(l, acpiPatch("_PTS to ZPTS", string(find), "Z"+string(find[1:]), dict{"TableSignature": []byte("DSDT")})))
	s.say("تغيير اسم %s إلى %s", "Rename %s to %s", "_PTS", "ZPTS")
	return nil
}

func ssdtShutdown(usb string) []byte {
	off := append([]byte{0x70, 0}, amlName(usb+".PMEE")...)
	when := append(append([]byte{0x90}, isDarwin...), 0x93, 0x68, 0x0a, 5) // macOS, and Arg0 says shutdown
	return amlTable("ZPTS", amlMethod("_PTS", 1, append([]byte("ZPTS"), 0x68), amlPkg([]byte{0xa0}, when, off)))
}

// fixDellKeys chooses the profile for Dell laptops inside VoodooPS2Keyboard,
// for machines that never report a key being let go.
func fixDellKeys(s *Stage, _ Params) error {
	m, at := readACPI(s.F.DSDT), ""
	for _, n := range []string{"PS2K", "KBC", "KBD", "KBC0"} {
		if p := m.lpc() + "." + n; at == "" && m.lpc() != "" && m.get(p) != nil && m.get(p+"._DSM") == nil {
			at = p
		}
	}
	if !strings.HasPrefix(s.F.Machine, "Dell") || !s.F.Laptop || at == "" {
		return tErr{"الإصلاح ده للابتوبات Dell بس", "This fix is only for Dell laptops"}
	}
	if err := addPS2(s, Params{}); err != nil {
		return err
	}
	return s.addSSDT("SSDT-DellKeys.aml", ssdtDellKeys(at))
}

func ssdtDellKeys(at string) []byte {
	return amlTable("DELLKEY", amlMethod(at+"._DSM", 4, amlPkg([]byte{0xa0}, isDarwin,
		amlPkg([]byte{0xa0}, []byte{0x93, 0x6a, 0}, amlRet(amlPkg([]byte{0x11}, []byte{1, 3}))),
		amlRet(amlPkg([]byte{0x12}, []byte{4}, amlStr("RM,oem-id"), amlStr("DELL"), amlStr("RM,oem-table-id"), amlStr("WN09")))),
		amlRet(amlPkg([]byte{0x11}, []byte{1, 0}))))
}
