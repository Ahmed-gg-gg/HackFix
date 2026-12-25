package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// soundFixture is the ZBook with working audio that goes to a television.
func soundFixture(t *testing.T) string {
	fx := filepath.Join(t.TempDir(), "fx")
	if d := os.Getenv("SAVE_SOUND"); d != "" {
		fx = d
	}
	if err := os.CopyFS(fx, os.DirFS("testdata/zbook")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(fx, "audio"), `{"SPAudioDataType":[{"_items":[
{"_name":"LG TV","coreaudio_default_audio_output_device":"spaudio_yes","coreaudio_device_output":2,"coreaudio_device_transport":"coreaudio_device_type_hdmi"},
{"_name":"Speakers","coreaudio_device_output":2,"coreaudio_device_transport":"coreaudio_device_type_builtin"},
{"_name":"Mic","coreaudio_device_input":2,"coreaudio_device_transport":"coreaudio_device_type_builtin"}]}]}`)
	return fx
}

func TestSoundComesBack(t *testing.T) {
	macOnly(t)
	a, oc := setup(t)
	fx := soundFixture(t)
	a.Run = Runner{fx}
	fakeKext(t, filepath.Join(oc, "Kexts"), "AppleALC.kext", "as.vit9696.AppleALC", "1.9.0", "as.vit9696.Lilu")
	f := a.scanned()
	if f.OutTo != "LG TV" || !f.BuiltinOut || !f.hpAmp() || levels(f)["sound-out"].Fix != "sound-on" {
		t.Fatalf("%q %v %v %+v", f.OutTo, f.BuiltinOut, f.hpAmp(), levels(f)["sound-out"])
	}
	for _, x := range troublesFor(false, true, nil, f.OutTo) {
		if x.ID == "soundlost" && (!x.Can || len(x.First) != 2 || !strings.Contains(x.First[0].En, "LG TV")) {
			t.Errorf("%+v", x)
		}
	}
	cfg := func() string { b, _ := os.ReadFile(filepath.Join(oc, "config.plist")); return string(b) }
	next := func(yes string) *HelpView {
		t.Helper()
		v, err := a.help("soundlost", "", yes)
		if err != nil {
			t.Fatal(err)
		}
		hear(v)
		return v
	}
	c0 := cfg()
	if v := next(""); !v.Now || v.What[0] != soundFixes["sound-on"].Title || !exists(a.undoPath("sound-on")) {
		t.Fatalf("%+v", v)
	}
	// Going to sleep is announced, and nothing happens without a yes.
	for range 2 {
		if v := next(""); v.Ask == nil || v.Yes != "sound-nap" || a.tries()["soundlost"].Live != "sound-on" {
			t.Fatalf("%+v", v)
		}
	}
	if v := next("sound-nap"); !v.Now || v.What[0] != soundFixes["sound-nap"].Title {
		t.Fatalf("%+v", v)
	}
	// Then the amplifier: first the EFI, and after a restart the chip itself.
	if v := next(""); v.Now || !strings.Contains(cfg(), "alcverbs=1") {
		t.Fatalf("%+v", v)
	}
	args, _ := os.ReadFile(filepath.Join(fx, "nv-args"))
	write(t, filepath.Join(fx, "nv-args"), strings.TrimSpace(string(args))+" alcverbs=1\n")
	kexts, _ := os.ReadFile(filepath.Join(fx, "kexts"))
	write(t, filepath.Join(fx, "kexts"), string(kexts)+" 43 0 0xf 0x1 0x1 as.vit9696.AppleALC (1.9.0) C <1>\n")
	a.facts = nil
	if !soundFixes["sound-amp"].Can(a) {
		t.Fatal("the amplifier is not offered after the restart")
	}
	tool := os.Getenv("STORE")
	if tool == "" { // no download here: it is skipped, and the EFI goes back
		a.store = &Store{Dir: t.TempDir(), releases: map[string]release{}}
		if v := next(""); v.End == nil || cfg() != c0 {
			t.Fatalf("%+v", v)
		}
		return
	}
	a.store = &Store{Dir: tool}
	if v := next(""); !v.Now || v.What[0] != soundFixes["sound-amp"].Title || !exists(a.undoPath("sound-amp")) {
		t.Fatalf("%+v", v)
	}
	b, err := a.store.verbTool()
	if err != nil || len(b) < 10000 || string(b[:4]) != "\xcf\xfa\xed\xfe" {
		t.Error("alc-verb", err, len(b))
	}
}

// Saying no skips one try and goes on with the next.
func TestSkipATry(t *testing.T) {
	macOnly(t)
	a, _ := setup(t)
	a.Run = Runner{soundFixture(t)}
	a.help("soundlost", "", "")
	v, err := a.help("soundlost", "", "no sound-nap")
	if err != nil || v.Ask != nil || !slices.Contains(a.tries()["soundlost"].Done, "sound-nap") {
		t.Errorf("%v %+v", err, v)
	}
}

func TestAmpScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("part of the Mac edition")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "amp.sh"), strings.NewReplacer("sleep 5; done; }", "sleep 0.1; done; }", "sleep 5;", "sleep 0.1;", "sleep 2;", "").Replace(string(ampScript)))
	// The first answer is a failure, as when the driver is not ready yet.
	write(t, filepath.Join(dir, "alc-verb"), "#!/bin/sh\necho \"$@\" >> '"+dir+"/log'\n[ -f '"+dir+"/ready' ] || { touch '"+dir+"/ready'; echo 'Failed to find ALCUserClientProvider services.' >&2; exit; }\necho 0x00000000\n")
	os.Chmod(filepath.Join(dir, "alc-verb"), 0o755)
	c := exec.Command("/bin/sh", filepath.Join(dir, "amp.sh"))
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	c.Process.Kill()
	c.Wait()
	b, _ := os.ReadFile(filepath.Join(dir, "log"))
	want := "-q 0x20 0x500 0x65\n-q 0x20 0x400 0x0\n"
	if string(b) != want+want {
		t.Errorf("%q", b)
	}
	if out, err := exec.Command("/bin/sh", "-n", "scripts/amp.sh").CombinedOutput(); err != nil {
		t.Error(string(out))
	}
}

const firmwareList = "\r\nFirmwarestart-Manager\r\n---------------------\r\nBezeichner              {fwbootmgr}\r\ndisplayorder            {bootmgr}\r\n                        {11111111-2222-3333-4444-555555555555}\r\ntimeout                 0\r\n\r\n" +
	"Windows-Start-Manager\r\n---------------------\r\nBezeichner              {bootmgr}\r\npath                    \\EFI\\Microsoft\\Boot\\bootmgfw.efi\r\n\r\n"

func TestOpenCoreFirst(t *testing.T) {
	const id, other = "{aaaaaaaa-0000-1111-2222-333333333333}", "{bbbbbbbb-0000-1111-2222-333333333333}"
	try := func(list string, file bool) (log []string, err error) {
		mounted := ""
		err = ocFirst(func(name string, a ...string) (string, error) {
			s := strings.Join(a, " ")
			log = append(log, s)
			switch {
			case s == "/enum firmware":
				return list, nil
			case name == "mountvol.exe" && a[1] == "/S":
				if a[0] == "S:" {
					return "", errors.New("in use")
				}
				mounted = a[0]
			case name == "mountvol.exe":
				mounted = ""
			case a[0] == "/copy":
				return "Der Eintrag wurde erfolgreich in " + other + " kopiert.\r\n", nil
			}
			return "", nil
		}, func(p string) bool { return file && mounted != "" && p == mounted+ocPath })
		return
	}
	log, err := try(firmwareList+"Firmwareanwendung (101fffff)\r\n-------------------------------\r\nBezeichner              "+id+"\r\npath                    \\EFI\\OC\\OPENCORE.EFI\r\ndescription             OpenCore\r\n", true)
	if err != nil || strings.Join(log, "|") != "/enum firmware|/set {fwbootmgr} displayorder "+id+" /addfirst" {
		t.Error(err, log)
	}
	log, err = try(firmwareList, true)
	if err != nil || strings.Join(log[1:], "|") != `S: /S|T: /S|T: /D|/copy {bootmgr} /d OpenCore|/set `+other+` path \EFI\OC\OpenCore.efi|/set {fwbootmgr} displayorder `+other+` /addfirst` {
		t.Error(err, log)
	}
	if log, err = try(firmwareList, false); err == nil || strings.Contains(strings.Join(log, "|"), "/set") {
		t.Error("changed the list without OpenCore on the disk", log)
	}
}

// Both editions offer every trouble, and every one leads somewhere.
func TestNoDeadEnds(t *testing.T) {
	var raw []symptom
	for _, r := range symptoms {
		var x symptom
		if err := json.Unmarshal(r, &x); err != nil {
			t.Fatal(err)
		}
		raw = append(raw, x)
		id := "s-" + x.ID
		if x.As != "" {
			id = x.As
		}
		if tr, ok := troubleOf(id); !ok || x.As != "" && !strings.Contains(tr.Find, x.T.En) {
			t.Error("lost", x.ID)
		}
	}
	for _, laptop := range []bool{true, false} {
		mac, win := troublesFor(false, laptop, nil, ""), troublesFor(true, laptop, nil, "")
		if len(mac) != len(win) || len(mac) < 60 {
			t.Error(len(mac), len(win))
		}
		can := 0
		for i, x := range mac {
			if x.ID != win[i].ID {
				t.Error(x.ID, win[i].ID)
			}
			if x.Can {
				can++
			} else if len(x.First) == 0 && x.End == nil {
				t.Error("nothing to do about", x.ID)
			}
		}
		t.Log(len(mac), "troubles, of which the Mac edition tries", can)
	}
}

func TestOutputs(t *testing.T) {
	for _, m := range machines {
		p := m.pc()
		best, _ := p.recommend()
		v, ok := version(best)
		if !ok {
			continue
		}
		s, err := openStage(sampleOC(t), v.Darwin, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.F = p.facts(v)
		s.props(igpuPath, map[string]string{"AAPL,ig-platform-id": "0900A53E"})
		l := outputs(s, "")
		if m.id == "zbook" && len(l) != 11 {
			t.Error("zbook", len(l))
		}
		for _, r := range l {
			if p.Laptop && strings.HasPrefix(r.ID, "output") {
				d := sub(clone(s.Cfg).(dict), "DeviceProperties", "Add", igpuPath)
				if _, ok := d["framebuffer-con0-type"]; ok {
					t.Error(m.id, "touches the panel")
				}
			}
		}
	}
}

func TestBrokenDownload(t *testing.T) {
	defer func(d time.Duration) { pause = d }(pause)
	pause = 0
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n++; r.URL.Path == "/gone" {
			http.NotFound(w, r)
		} else if n < 3 { // the connection ends in the middle
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("half"))
		} else {
			w.Write([]byte("whole"))
		}
	}))
	defer srv.Close()
	if b, err := get(srv.URL); err != nil || string(b) != "whole" || n != 3 {
		t.Error(string(b), err, n)
	}
	n = 0
	if _, err := get(srv.URL + "/gone"); err == nil || n != 1 {
		t.Error("asked again for a file that is not there", err, n)
	}
}

// dellFirmware is a Dell laptop whose firmware has what the fixes for the
// shutdown and for stuck keys look for.
func dellFirmware() *Facts {
	hid := func(v uint32) []byte { return amlNamed("_HID", amlDword(v)) }
	adr := func(v uint32) []byte { return amlNamed("_ADR", amlDword(v)) }
	field := amlPkg([]byte{0x5b, 0x81}, amlName("XPRT"), []byte{0}, []byte("PMEE"), []byte{1})
	return &Facts{Machine: "Dell Inc. Latitude 7490", Laptop: true, Darwin: 24, Major: 15, DSDT: amlTable("FIRMWARE",
		amlMethod("_PTS", 1, []byte{0x70, 0x68, 0x60}),
		amlScope(`\_SB`, amlDevice("PCI0", hid(0x080ad041),
			amlDevice("LPCB", adr(0x1f0000), amlDevice("PS2K", hid(0x0303d041))),
			amlDevice("XHC", adr(0x140000), field))))}
}

func TestFirmwareFixes(t *testing.T) {
	s, err := openStage(sampleOC(t), 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.F = dellFirmware()
	if err := fixShutdown(s, Params{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "ACPI", "SSDT-Shutdown.aml"))
	if !strings.Contains(string(b), "ZPTSh") || !strings.Contains(string(b), "_SB_PCI0XHC_PMEE") {
		t.Errorf("%q", b)
	}
	l := entries(sub(s.Cfg, "ACPI"), "Patch")
	if p := l[len(l)-1]; string(p["Find"].([]byte)) != "_PTS\x01" || string(p["Replace"].([]byte)) != "ZPTS\x01" || string(p["TableSignature"].([]byte)) != "DSDT" {
		t.Error(p)
	}
	if at := readACPI(s.F.DSDT).lpc() + ".PS2K"; at != `\_SB.PCI0.LPCB.PS2K` || !strings.Contains(string(ssdtDellKeys(at)), "WN09") {
		t.Error(at)
	}
	// Once renamed, and on other machines, there is nothing to do.
	s.F.DSDT = []byte(strings.Replace(string(s.F.DSDT), "_PTS", "ZPTS", 1))
	if fixShutdown(s, Params{}) == nil {
		t.Error("renamed twice")
	}
	if s.F.Machine = "HP ZBook"; fixDellKeys(s, Params{}) == nil {
		t.Error("the Dell mode is not for others")
	}
}
