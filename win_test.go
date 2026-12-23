package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWindowsFormats(t *testing.T) {
	if f, m, s := parseIdent("Intel64 Family 6 Model 158 Stepping 10"); f != 6 || m != 0x9e || s != 10 {
		t.Error(f, m, s)
	}
	for in, want := range map[string]string{
		"PCIROOT(0)#PCI(0200)":                              "PciRoot(0x0)/Pci(0x2,0x0)",
		"PCIROOT(0)#PCI(1C04)#PCI(0000)":                    "PciRoot(0x0)/Pci(0x1C,0x4)/Pci(0x0,0x0)",
		"ACPI(_SB_)#ACPI(PCI0)#ACPI(GFX0)":                  "",
		"PCIROOT(0)#PCI(1400)#USBROOT(0)#USB(1)":            "",
		"PCIROOT(0)#PCI(0301)#PCI(0000)#PCI(0000)#PCI(001)": "PciRoot(0x0)/Pci(0x3,0x1)/Pci(0x0,0x0)/Pci(0x0,0x0)/Pci(0x0,0x1)",
	} {
		if got := devicePath([]string{in}); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	p := &PC{}
	p.add(winDev{Bus: "PCI", Name: "Intel(R) UHD Graphics 630", HW: []string{`PCI\VEN_8086&DEV_3E9B&SUBSYS_842A103C&REV_00`}, Com: []string{`PCI\VEN_8086&DEV_3E9B&CC_030000`, `PCI\VEN_8086&CC_0300`},
		Paths: []string{"PCIROOT(0)#PCI(0200)", "ACPI(_SB_)#ACPI(PCI0)#ACPI(GFX0)"}})
	p.add(winDev{Bus: "PCI", HW: []string{`PCI\VEN_8086&DEV_A370&SUBSYS_00348086&REV_10`, `PCI\VEN_8086&DEV_A370&CC_028000`}})
	p.add(winDev{Bus: "USB", Class: "Bluetooth", Name: "Intel(R) Wireless", HW: []string{`USB\VID_8087&PID_0AAA&REV_0002`}})
	p.add(winDev{Bus: "USB", Name: "x", HW: []string{`USB\VID_04F2&PID_B63A&REV_0001&MI_00`}})
	p.add(winDev{Bus: "USB", HW: []string{`USB\ROOT_HUB30`}})
	p.add(winDev{Bus: "HDAUDIO", HW: []string{`HDAUDIO\FUNC_01&VEN_10EC&DEV_0285&SUBSYS_103C842A&REV_1000`}})
	p.add(winDev{Bus: "HDAUDIO", HW: []string{`HDAUDIO\FUNC_01&VEN_8086&DEV_280B&SUBSYS_80860101&REV_1000`}})
	p.add(winDev{Bus: "ACPI", HW: []string{`ACPI\VEN_SYNA&DEV_3094`, `ACPI\SYNA3094`, `*SYNA3094`}, Com: []string{`ACPI\PNP0C50`, `*PNP0C50`}})
	p.add(winDev{Bus: "ACPI"})
	if len(p.PCI) != 2 || p.PCI[0].Class != 0x030000 || p.PCI[0].Path != "PciRoot(0x0)/Pci(0x2,0x0)" || p.PCI[1].Class != 0x028000 || p.PCI[1].Device != 0xa370 {
		t.Errorf("%+v", p.PCI)
	}
	if len(p.USB) != 1 || p.USB[0].Name != "Intel(R) Wireless Bluetooth" || !slices.Equal(p.Codecs, []uint32{0x10ec0285}) || !slices.Equal(p.HIDs, []string{"SYNA3094", "PNP0C50"}) {
		t.Errorf("%+v %x %v", p.USB, p.Codecs, p.HIDs)
	}

	// SMBIOS: a type 0 with strings, then a type 3 that says notebook.
	raw := append(make([]byte, 8), 0, 5, 0, 0, 1, 'B', 'I', 'O', 'S', 0, 0, 3, 9, 1, 0, 1, 0x8a, 0, 0, 0, 0, 0)
	if c := chassis(raw); c != 10 || !portable(c) {
		t.Error("chassis", c)
	}
	if chassis(raw[:12]) != 0 || chassis(nil) != 0 {
		t.Error("damaged SMBIOS data should give nothing")
	}

	d := make([]byte, 80)
	binary.LittleEndian.PutUint32(d[12:], 40)
	binary.LittleEndian.PutUint32(d[16:], 50)
	binary.LittleEndian.PutUint32(d[28:], 17)
	copy(d[40:], "Samsung \x00")
	copy(d[50:], "SSD 970 EVO  \x00")
	if n, b := diskName(d); n != "Samsung SSD 970 EVO" || b != "NVMe" {
		t.Error(n, b)
	}

	// 100 MB ESP, MSR, a 200 GB Windows and 300 GB unallocated.
	const mb, gb = 1 << 20, 1 << 30
	l := make([]byte, 48+3*144)
	binary.LittleEndian.PutUint32(l, 1)
	binary.LittleEndian.PutUint32(l[4:], 3)
	for i, x := range []extent{{Start: 117 * mb, Size: 200 * gb}, {Start: 1 * mb, Size: 100 * mb, ESP: true}, {Start: 101 * mb, Size: 16 * mb}} {
		e := l[48+i*144:]
		binary.LittleEndian.PutUint64(e[8:], x.Start)
		binary.LittleEndian.PutUint64(e[16:], x.Size)
		if x.ESP {
			copy(e[32:], espType)
		}
	}
	gpt, parts := diskLayout(l)
	k := Disk{}
	k.fill(500*gb+117*mb, gpt, parts)
	apfs := slices.Clone(l) // 7C3457EF-0000-11AA-AA11-00306543ECAC
	copy(apfs[48+32:], []byte{0xef, 0x57, 0x34, 0x7c, 0, 0, 0xaa, 0x11, 0xaa, 0x11, 0, 0x30, 0x65, 0x43, 0xec, 0xac})
	if _, p := diskLayout(apfs); !p[0].Mac || p[1].Mac || k.Mac {
		t.Error("macOS partition")
	}
	if !k.GPT || k.ESP != 100 || k.ESPs != 1 || k.Free != 300 {
		t.Errorf("%+v", k)
	}
	if gpt, parts := diskLayout(l[:60]); !gpt || len(parts) != 0 {
		t.Error("a short answer must not be read past its end")
	}
}

// appleSigned makes a chunk list the way Apple does, with a test key.
func appleSigned(t *testing.T, image []byte, size int) []byte {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	old := recoveryKey
	recoveryKey = key.N
	t.Cleanup(func() { recoveryKey = old })
	var b bytes.Buffer
	n := (len(image) + size - 1) / size
	b.WriteString("CNKL")
	for _, v := range []any{uint32(0x24), uint8(1), uint8(1), uint8(1), uint8(0), uint64(n), uint64(0x24), uint64(0x24 + n*0x24)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	for p := range slices.Chunk(image, size) {
		binary.Write(&b, binary.LittleEndian, uint32(len(p)))
		h := sha256.Sum256(p)
		b.Write(h[:])
	}
	sum := sha256.Sum256(b.Bytes())
	m, _ := new(big.Int).SetString("1"+strings.Repeat("f", 404)+"003031300d060960864801650304020105000420"+hex.EncodeToString(sum[:]), 16)
	sig := new(big.Int).Exp(m, key.D, key.N).FillBytes(make([]byte, 256))
	slices.Reverse(sig)
	return append(b.Bytes(), sig...)
}

func TestRecovery(t *testing.T) {
	image := make([]byte, 5<<20+123)
	rand.Read(image)
	list := appleSigned(t, image, 1<<20)
	var asked string
	cuts, served := 2, image
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "other=1; path=/")
		w.Header().Add("Set-Cookie", "session=ABC~1; path=/")
	})
	var srv *httptest.Server
	mux.HandleFunc("POST /InstallationPayload/RecoveryImage", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		asked = string(b)
		if r.Header.Get("Cookie") != "session=ABC~1" || r.Header.Get("User-Agent") != "InternetRecovery/1.0" || r.Header.Get("Content-Type") != "text/plain" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, "AP: 041-00000\nAU: %s/img\nAH: 0\nAT: T1\nCU: %s/list\nCH: 0\nCT: T2\n", srv.URL, srv.URL)
	})
	mux.HandleFunc("GET /list", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "AssetToken=T2" {
			w.WriteHeader(403)
			return
		}
		w.Write(list)
	})
	mux.HandleFunc("GET /img", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "AssetToken=T1" {
			w.WriteHeader(403)
			return
		}
		if cuts > 0 { // the connection drops half way, twice
			cuts--
			at := 0
			fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &at)
			w.Header().Set("Content-Length", fmt.Sprint(len(served)-at))
			if at > 0 {
				w.WriteHeader(206)
			}
			w.Write(served[at : at+1<<20])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(served))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	srv.Config.ErrorLog = nil
	was, wait := recoveryServer, retryWait
	recoveryServer, retryWait = srv.URL, time.Millisecond
	defer func() { recoveryServer, retryWait = was, wait }()

	dir := t.TempDir()
	v, _ := version("15")
	j := &Job{}
	if err := getRecovery(context.Background(), v, dir, j); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "BaseSystem.dmg"))
	if !bytes.Equal(b, image) {
		t.Fatal("image differs")
	}
	f := strings.Split(asked, "\n")
	if len(f) != 6 || len(f[0]) != 4+16 || f[1] != "sn="+noMLB || f[2] != "bid="+v.Board || len(f[3]) != 2+64 || f[5] != "os=default" {
		t.Errorf("request: %q", asked)
	}
	// A second run finds the checked file and asks Apple nothing.
	asked = ""
	if err := getRecovery(context.Background(), v, dir, j); err != nil || asked != "" {
		t.Error("downloaded again", err)
	}
	// A damaged download is refused.
	served = bytes.Clone(image)
	served[3<<20] ^= 1
	if err := getRecovery(context.Background(), v, t.TempDir(), j); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Error("damage not noticed:", err)
	}
	// So is a list that Apple did not sign.
	list[50] ^= 1
	if err := getRecovery(context.Background(), v, t.TempDir(), j); err == nil || !strings.Contains(err.Error(), "not signed") {
		t.Error("bad signature accepted:", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := getRecovery(ctx, v, t.TempDir(), j); err == nil {
		t.Error("cancel ignored")
	}
}

func put(t *testing.T, root string, files map[string]string) {
	for n, c := range files {
		p := filepath.Join(root, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func read(p ...string) string { b, _ := os.ReadFile(filepath.Join(p...)); return string(b) }

func TestWriteStick(t *testing.T) {
	efi, rec, usb := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, efi, map[string]string{"BOOT/BOOTx64.efi": "boot", "OC/config.plist": "cfg"})
	put(t, rec, map[string]string{"BaseSystem.dmg": "dmg", "BaseSystem.chunklist": "list"})
	put(t, usb, map[string]string{"EFI/BOOT/BOOTx64.efi": "windows setup", "photo.jpg": "mine"})
	st := Stick{ID: "E:", Root: usb, FS: "FAT32", Free: 1 << 30, Size: 16e9}
	for i, old := range []string{"EFI-old", "EFI-old-2"} {
		if _, err := writeStick(context.Background(), st, efi, rec, map[string][]byte{"HackFix-AI.txt": []byte("ai")}, &Job{}); err != nil {
			t.Fatal(err)
		}
		if read(usb, "EFI/OC/config.plist") != "cfg" || read(usb, recoveryDir, "BaseSystem.dmg") != "dmg" || read(usb, "photo.jpg") != "mine" || read(usb, "HackFix-AI.txt") != "ai" || !exists(filepath.Join(usb, old)) {
			t.Fatal("run", i)
		}
	}
	if read(usb, "EFI-old/BOOT/BOOTx64.efi") != "windows setup" {
		t.Error("the old EFI folder was not kept")
	}
	st.FS = "exFAT"
	if _, err := writeStick(context.Background(), st, efi, rec, nil, &Job{}); err == nil {
		t.Error("exFAT accepted")
	}
	st.FS, st.Free = "FAT32", 100
	if _, err := writeStick(context.Background(), st, efi, "", nil, &Job{}); err == nil {
		t.Error("a full drive was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	st.Free = 1 << 30
	if _, err := writeStick(ctx, st, efi, rec, nil, &Job{}); err == nil || read(usb, "EFI/OC/config.plist") != "cfg" || exists(filepath.Join(usb, "EFI.new")) {
		t.Error("cancelling must leave the drive as it was", err)
	}
}

func TestSwapOC(t *testing.T) {
	oc, src := t.TempDir(), t.TempDir()
	put(t, oc, map[string]string{"config.plist": "old", "ACPI/A.aml": "a1", "Kexts/X.kext/Contents/Info.plist": "x1", "Kexts/X.kext/Contents/Old": "gone"})
	put(t, src, map[string]string{"config.plist": "new", "ACPI/A.aml": "a2", "Kexts/X.kext/Contents/Info.plist": "x2", "Kexts/N.kext/Contents/Info.plist": "n"})
	files := []string{"ACPI/A.aml", "Kexts/N.kext", "Kexts/X.kext", "config.plist"}
	if err := swapOC(oc, src, files, []byte("other")); err == nil || err.Error() != "ERR changed-since-scan" {
		t.Error(err)
	}
	if err := swapOC(oc, src, []string{"../x"}, []byte("old")); err == nil {
		t.Error("path outside OC accepted")
	}
	if err := swapOC(oc, src, []string{"ACPI/A.aml", "Kexts/missing.kext", "config.plist"}, []byte("old")); err == nil || read(oc, "ACPI/A.aml") != "a1" {
		t.Error("a missing file must stop everything", err)
	}
	if err := swapOC(oc, src, files, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if read(oc, "config.plist") != "new" || read(oc, "ACPI/A.aml") != "a2" || read(oc, "Kexts/X.kext/Contents/Info.plist") != "x2" || exists(filepath.Join(oc, "Kexts/X.kext/Contents/Old")) || read(oc, "Kexts/N.kext/Contents/Info.plist") != "n" {
		t.Error("not installed")
	}
	left, _ := filepath.Glob(filepath.Join(oc, "*", "*.hf*"))
	if len(left) > 0 {
		t.Error("left behind", left)
	}
}

func TestOptions(t *testing.T) {
	n := 0
	for _, m := range machines {
		p := m.pc()
		for _, v := range versions {
			if _, blocked := p.evaluate(v); blocked {
				continue
			}
			s, err := p.configure(v)
			if err != nil {
				t.Fatal(m.id, err)
			}
			for _, o := range s.optionViews() {
				if o.Kind == "choice" && (o.Value == "" || len(o.Choices) == 0) {
					t.Errorf("%s %s: %s has value %q of %d", m.id, v.ID, o.ID, o.Value, len(o.Choices))
				}
				try := []string{"on", "off"}
				if o.Kind == "choice" {
					try = nil
					for _, c := range o.Choices {
						try = append(try, c.V)
					}
				} else if o.Kind == "text" {
					try = []string{"igfxonln=1 -igfxblr", ""}
				}
				for _, x := range append(try, o.Value) {
					n++
					if err := s.setOptions(map[string]string{o.ID: x}); err != nil {
						t.Fatalf("%s %s: %s=%s: %v", m.id, v.ID, o.ID, x, err)
					}
					if got := s.option(o.ID); got != x {
						t.Errorf("%s %s: %s=%s reads back as %s", m.id, v.ID, o.ID, x, got)
					}
				}
			}
			for _, bad := range []map[string]string{{"smbios": "iPhone"}, {"args": "a;b"}, {"args": "-v"}, {"verbose": "maybe"}, {"nothing": "x"}} {
				if s.setOptions(bad) == nil {
					t.Errorf("accepted %v", bad)
				}
			}
		}
	}
	t.Log(n, "changes")
}

func TestAI(t *testing.T) {
	p := machines[0].pc()
	v, _ := version("15")
	s, err := p.configure(v)
	if err != nil {
		t.Fatal(err)
	}
	g := sub(s.Cfg, "PlatformInfo", "Generic")
	g["SystemSerialNumber"], g["MLB"], g["SystemUUID"] = "C02TESTSERIAL", "C02TESTBOARDMLB01", "11111111-2222-3333-4444-555555555555"
	parts, _ := p.evaluate(v)
	c, _, _ := p.chip()
	r := p.record(s, c, v, parts)
	x := aiPrompt(aiInput{Stage: "boot", Text: "وقف على EXITBS", Lang: "Egyptian Arabic", Rec: &r, S: s, PC: p, F: s.F, Log: "line C02TESTSERIAL\nmac aa:bb:cc:dd:ee:ff\nguid 11111111-2222-3333-4444-555555555555\nEB|#LOG:EXITBS:START"})
	for _, bad := range []string{"C02TEST", "11111111-2222", "aa:bb:cc", "%!"} {
		if strings.Contains(x, bad) {
			t.Errorf("the prompt holds %q", bad)
		}
	}
	for _, good := range []string{"وقف على EXITBS", "Egyptian Arabic", "8086:3e9b", "MacBookPro15,1", "#LOG:EXITBS:START", "npci:", "HACKFIX", "HP ZBook 15 G5 (laptop)"} {
		if !strings.Contains(x, good) {
			t.Errorf("the prompt lacks %q", good)
		}
	}
	ids, opts, notes, err := s.readAnswer("Try this:\n```\nHACKFIX\nfix: npci\nfix: rm -rf\noption: audio=21\noption: audio=9999\narg+: igfxonln=1 -wegnoegpu\narg-: -v\nquirk: Booter.SetupVirtualMap=off\nquirk: Misc.Vault=on\nEND\n```\nGood luck")
	if err != nil || !slices.Equal(ids, []string{"npci"}) || len(notes) != 3 {
		t.Errorf("%v %v %v", ids, notes, err)
	}
	want := map[string]string{"audio": "21", "args": "igfxonln=1", "no-dgpu": "on", "verbose": "off", "q-Booter-SetupVirtualMap": "off"}
	if fmt.Sprint(opts) != fmt.Sprint(want) {
		t.Errorf("%v", opts)
	}
	if err := s.setOptions(opts); err != nil {
		t.Error(err)
	}
	if _, _, _, err := s.readAnswer("just talk"); err == nil {
		t.Error("an answer without a block was accepted")
	}
}

func TestGuideForEveryMachine(t *testing.T) {
	for _, m := range machines {
		for _, disks := range [][]Disk{nil, {{Number: 0, GB: 512, GPT: true, ESP: 100, ESPs: 1, Windows: true, WinFree: 200, Bus: "NVMe"}}, {{Number: 0, GB: 512, Windows: true, WinFree: 20}},
			{{Number: 0, GB: 512, GPT: true, ESP: 260, Windows: true, WinFree: 200}, {Number: 1, GB: 1000, Name: "WD Blue", Bus: "SATA"}}} {
			p := m.pc()
			p.Disks, p.BitLocker, p.FastStart, p.SecureBoot = disks, 1, 1, 1
			hear(p.preflight())
			hear(p.guide(versions[1]))
			for _, x := range p.preflight() {
				if x.Text.Ar == "" || x.Text.En == "" || x.Status == "" {
					t.Errorf("%s: %+v", m.id, x)
				}
			}
			for _, s := range p.guide(versions[1]) {
				for _, st := range s.Steps {
					if st.T.Ar == "" || st.T.En == "" {
						t.Errorf("%s: %+v", m.id, st)
					}
					// A disk number must never be guessed.
					if strings.Contains(st.Code, "select disk") && len(disks) == 0 && !strings.Contains(st.Code, "select disk N") {
						t.Error(st.Code)
					}
				}
			}
			if h := guideHTML(p, versions[1], dictionary("fr")); !bytes.Contains(h, []byte("</html>")) {
				t.Error("guide page")
			}
		}
	}
}

func TestSavedScanRoundTrip(t *testing.T) {
	p := machines[0].pc()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	q := &PC{}
	if err := json.Unmarshal(b, q); err != nil || fmt.Sprint(p) != fmt.Sprint(q) {
		t.Error("a saved scan does not load back", err)
	}
}
