package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The tests in this file let Apple's own tools change disks that are only
// files. They take HF_REAL=1 and root, on a Mac nobody works on.

// say goes out at once, so that a step that hangs can be seen.
func say(f string, a ...any) {
	fmt.Println(time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
}

func tool(t *testing.T, name string, args ...string) string {
	t.Helper()
	say("%s %v", name, args)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.WaitDelay = 5 * time.Second
	b, err := c.CombinedOutput()
	say("done: %v", err)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, b)
	}
	return string(b)
}

// realDisk attaches a new disk with an EFI partition and the given parts, three
// words for each, as diskutil wants them.
func realDisk(t *testing.T, size string, parts ...string) string {
	t.Helper()
	if os.Getenv("HF_REAL") == "" {
		t.Skip("set HF_REAL=1, as root")
	}
	img := filepath.Join(t.TempDir(), "disk.sparseimage")
	tool(t, "hdiutil", "create", "-size", size, "-type", "SPARSE", "-layout", "NONE", img)
	dev := strings.TrimPrefix(strings.Fields(tool(t, "hdiutil", "attach", "-nomount", img))[0], "/dev/")
	t.Cleanup(func() { exec.Command("hdiutil", "detach", "-force", "/dev/"+dev).Run() })
	tool(t, "diskutil", append([]string{"partitionDisk", dev, strconv.Itoa(len(parts) / 3), "GPT"}, parts...)...)
	tool(t, "newfs_msdos", "-F", "32", "-v", "EFI", "/dev/r"+dev+"s1")
	t.Log(tool(t, "diskutil", "list", dev))
	return dev
}

// realRunner answers from Apple's tools, except that macOS seems to live on
// the volume root. bless must not touch the computer the test runs on.
func realRunner(t *testing.T, root string) Runner {
	dir := t.TempDir()
	sh := func(n, body string) {
		write(t, filepath.Join(dir, "bin", n), "#!/bin/bash\n"+body)
		os.Chmod(filepath.Join(dir, "bin", n), 0o755)
	}
	sh("bless", "exit 0\n")
	sh("diskutil", `[ -z "$HF_LOG" ] || echo "$(date +%T) diskutil $*" >> "$HF_LOG"
if [ "$*" = "info -plist /" ]; then set -- info -plist "/Volumes/`+root+`"; fi
exec /usr/sbin/diskutil "$@"
`)
	return Runner{dir}
}

const linuxFS, linuxSwap, espGUID = "%0FC63DAF-8483-4772-8E79-3D69D8477DE4%", "%0657FD6D-A4AB-43C4-84E5-0933C84B4F4F%", "%C12A7328-F81F-11D2-BA4B-00A0C93EC93B%"

func realErase(t *testing.T, vol string, arm bool, want int, disk string) (Runner, map[string]any, string) {
	t.Helper()
	r, keep := realRunner(t, vol), filepath.Join(t.TempDir(), "keep")
	data := make([]byte, 40<<20)
	rand.Read(data)
	write(t, "/Volumes/"+vol+"/mine", string(data))
	l, err := readLayout(r, arm)
	if err != nil || !l.sure || l.Disk != disk {
		t.Fatalf("%v %+v", err, l)
	}
	w, err := l.linux(arm)
	if err != nil || len(w.Delete) != want || w.Apart {
		t.Fatalf("%v %+v\n%+v", err, w, l)
	}
	task := rootTask{Kind: "erase", Arm: arm, Mac: l.Parts[l.mac].UUID, IDs: w.ids(), Keep: keep}
	v, err := task.erase(r, func(s T, _, _ int64) { t.Log(s.En) })
	if err != nil {
		t.Fatal(err)
	}
	res := v.(map[string]any)
	if n := res["notes"].([]T); len(n) > 0 {
		t.Error(n)
	}
	if n := res["grew"].(int64); n < w.Frees-1e9 {
		t.Errorf("macOS grew by %d of %d", n, w.Frees)
	}
	after, err := readLayout(r, arm)
	if err != nil || after.has("linux") || after.has("stub") || after.gap() != 0 {
		t.Errorf("%v %+v", err, after)
	}
	if b, _ := os.ReadFile("/Volumes/" + vol + "/mine"); !bytes.Equal(b, data) {
		t.Error("a file of macOS changed")
	}
	tool(t, "diskutil", "verifyVolume", "/Volumes/"+vol)
	t.Log(tool(t, "diskutil", "list", disk))
	return r, res, keep
}

func TestRealLinuxGoesIntel(t *testing.T) {
	d := realDisk(t, "12g", "APFS", "HFINTEL", "5g", linuxFS, "%noformat%", "1g", linuxSwap, "%noformat%", "1g", linuxFS, "%noformat%", "R")
	r := Runner{}
	files := map[string]string{"ubuntu/shimx64.efi": "shim", "ubuntu/grub.cfg": "x", "BOOT/BOOTX64.EFI": "GRUB", "Microsoft/Boot/bootmgfw.efi": "Windows"}
	if err := withEFI(r, d+"s1", false, func(dir string) error {
		for n, s := range files {
			write(t, filepath.Join(dir, "EFI", n), s)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r, _, keep := realErase(t, "HFINTEL", false, 3, d)
	for _, n := range []string{"ubuntu/shimx64.efi", "BOOT/BOOTX64.EFI"} {
		if b, _ := os.ReadFile(filepath.Join(keep, n)); string(b) != files[n] {
			t.Error(n, "was not kept")
		}
	}
	if err := withEFI(r, d+"s1", true, func(dir string) error {
		if exists(filepath.Join(dir, "EFI/ubuntu")) {
			t.Error("Linux still starts from the EFI partition")
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "EFI/BOOT/bootx64.efi")); string(b) != "Windows" {
			t.Errorf("the Windows loader did not come back: %q", b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRealLinuxGoesApple(t *testing.T) {
	d := realDisk(t, "14g", "APFS", "HFARM", "5g", "APFS", "HFSTUB", "2500m", espGUID, "%noformat%", "500m", linuxFS, "%noformat%", "1g", linuxFS, "%noformat%", "R")
	realErase(t, "HFARM", true, 4, d)
}

// The three scripts, with real partitions instead of folders.
func TestRealEFI(t *testing.T) {
	a, oc := setup(t)
	from, to := realDisk(t, "1g", "ExFAT", "HFONE", "R")+"s1", ""
	put := func(dir string) error { return os.CopyFS(filepath.Join(dir, "EFI"), os.DirFS(filepath.Dir(oc))) }
	write(t, filepath.Join(filepath.Dir(oc), "BOOT/BOOTx64.efi"), "OpenCore")
	write(t, filepath.Join(oc, "OpenCore.efi"), "OpenCore")
	if err := withEFI(Runner{}, from, false, put); err != nil {
		t.Fatal(err)
	}
	a.Run, a.TestMP = realRunner(t, "none"), ""
	os.CopyFS(filepath.Join(a.Run.Fixture, "x"), os.DirFS("testdata/zbook"))
	for _, n := range dirNames("testdata/zbook") {
		os.Rename(filepath.Join(a.Run.Fixture, "x", n), filepath.Join(a.Run.Fixture, n))
	}
	config := func() (s string) {
		withEFI(Runner{}, from, true, func(dir string) error {
			b, err := os.ReadFile(filepath.Join(dir, "EFI/OC/config.plist"))
			s = string(b)
			return err
		})
		return
	}
	orig := config()
	if err := a.load(from); err != nil || orig == "" {
		t.Fatal(err)
	}
	if _, err := a.plan([]string{"clean-boot"}, Params{}, nil); err != nil {
		t.Fatal(err)
	}
	id, err := a.apply()
	if err != nil {
		t.Fatal(err)
	}
	if c := config(); c == orig || c == "" {
		t.Error("nothing was written")
	}
	if err := a.load(from); err != nil {
		t.Fatal(err)
	}
	if _, err := a.restore(id); err != nil {
		t.Fatal(err)
	}
	if config() != orig {
		t.Error("restore did not bring back the original")
	}
	// Moving to another disk, where Windows already is.
	to = realDisk(t, "1g", "ExFAT", "HFTWO", "R") + "s1"
	if err := withEFI(Runner{}, to, false, func(dir string) error {
		write(t, filepath.Join(dir, "EFI/Microsoft/Boot/bootmgfw.efi"), "Windows")
		write(t, filepath.Join(dir, "EFI/BOOT/BOOTx64.efi"), "Windows")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.load(from); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(t.TempDir(), "keep")
	if err := a.script(installScript, "", to, filepath.Join(a.work, "base"), keep, "0"); err != nil {
		t.Fatal(err)
	}
	if err := withEFI(Runner{}, to, true, func(dir string) error {
		for n, s := range map[string]string{"OC/config.plist": orig, "BOOT/BOOTx64.efi": "OpenCore", "Microsoft/Boot/bootmgfw.efi": "Windows"} {
			if b, _ := os.ReadFile(filepath.Join(dir, "EFI", n)); string(b) != s {
				t.Errorf("%s is wrong after the move", n)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(keep, "BOOT/BOOTx64.efi")); string(b) != "Windows" {
		t.Error("the old loader was not kept")
	}
}

// Writing a Linux image to a raw device, which only takes whole blocks.
func TestRealImage(t *testing.T) {
	d := realDisk(t, "1g", "ExFAT", "HFUSB", "R")
	r := realRunner(t, "none")
	write(t, filepath.Join(r.Fixture, "bin/diskutil"), `#!/bin/bash
if [ "$1" = info ]; then /usr/sbin/diskutil "$@" | sed 's/>Disk Image</>USB</; s/>Virtual</>Physical</'
elif [ "$1" = eject ]; then exit 0
else exec /usr/sbin/diskutil "$@"; fi
`)
	os.Symlink("/dev/r"+d, filepath.Join(r.Fixture, "raw-"+d))
	var u usbDisk
	for _, x := range macUSB(r) {
		if x.Dev == d {
			u = x
		}
	}
	if u.Dev == "" || strings.Join(u.Holds, ",") != "HFUSB" {
		t.Fatalf("%+v", macUSB(r))
	}
	data := make([]byte, 30<<20+12345)
	rand.Read(data)
	dir, sum := t.TempDir(), sha256.Sum256(data)
	write(t, filepath.Join(dir, "1"), string(data[:10<<20+77]))
	write(t, filepath.Join(dir, "2"), string(data[10<<20+77:]))
	task := rootTask{USB: u, Files: []string{filepath.Join(dir, "1"), filepath.Join(dir, "2")}, SHA: hex.EncodeToString(sum[:])}
	if err := task.image(context.Background(), r, func(T, int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("/dev/r" + d)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := make([]byte, 32<<20)
	if n, err := f.ReadAt(got, 0); n < len(data) || !bytes.Equal(got[:len(data)], data) {
		t.Error("the drive holds something else", n, err)
	}
}

// The service for the speaker amplifier, with a stand-in for the program that
// talks to the audio chip.
func TestRealAmp(t *testing.T) {
	if os.Getenv("HF_REAL") == "" {
		t.Skip("set HF_REAL=1, as root")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	sums, err := ampFiles(dir, []byte("#!/bin/sh\necho \"$@\" >> '"+log+"'\necho 0x00000000\n"))
	if err != nil {
		t.Fatal(err)
	}
	tool(t, "plutil", "-lint", filepath.Join(dir, "app.hackfix.sound.plist"))
	t.Cleanup(func() { exec.Command("/bin/sh", "-c", ampRemove).Run() })
	if b, err := exec.Command("/bin/sh", "-c", ampInstall, "sh", dir, strings.Replace(sums, sums[:4], "0000", 1)).CombinedOutput(); err == nil || exists(ampDir) || !strings.Contains(string(b), "checksum mismatch") {
		t.Errorf("a changed file was installed: %v %s", err, b)
	}
	tool(t, "/bin/sh", "-c", ampInstall, "sh", dir, sums)
	for range 40 {
		if b, _ := os.ReadFile(log); strings.HasPrefix(string(b), "-q 0x20 0x500 0x65\n-q 0x20 0x400 0x0\n") {
			tool(t, "/bin/sh", "-c", ampRemove)
			if exists(ampDir) || exists(ampDaemon) {
				t.Error("something is left behind")
			}
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Error("the service did not run")
}
