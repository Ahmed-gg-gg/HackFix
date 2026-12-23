package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// rootTask is one piece of work on a Mac that needs administrator rights. The
// app starts a second copy of itself for it through the macOS password dialog
// and follows it through files in a private folder. The task itself is an
// argument, so what was approved is what runs.
type rootTask struct {
	Kind    string // erase, image, installer
	Fixture string
	Arm     bool
	Mac     string   // UUID of the partition that must survive
	IDs     []string // UUIDs to delete; none means only to join free space
	Keep    string   // where removed boot files go
	USB     usbDisk
	Files   []string // pieces of the image
	SHA     string   // of all pieces together
	App     string   // the macOS installer
}

// root runs a task as administrator and reports its progress to the job.
func (a *App) root(ctx context.Context, t rootTask) (map[string]any, error) {
	dir, err := os.MkdirTemp("", "hackfix-root-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	t.Fixture = a.Run.Fixture
	b, _ := json.Marshal(t)
	file := filepath.Join(dir, "task")
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	a.job.step(T{"ماك هيطلب الباسورد بتاعك", "macOS will ask for your password"}, 0, 0)
	go func() { done <- adminErr(a.Run.Admin(self, "-root", file, "-task", string(b))) }()
	stop := ctx.Done()
	for {
		select {
		case err := <-done:
			var end struct {
				Result map[string]any
				Error  *T
			}
			b, rerr := os.ReadFile(file + ".end")
			if rerr != nil || json.Unmarshal(b, &end) != nil {
				if err == nil {
					err = errors.New("the task ended without a result")
				}
				return nil, err
			}
			if ctx.Err() != nil && t.Kind != "erase" { // that one always finishes
				return nil, ctx.Err()
			}
			if end.Error != nil {
				return nil, tErr(*end.Error)
			}
			return end.Result, nil
		case <-stop:
			stop = nil
			os.WriteFile(file+".stop", nil, 0o600)
		case <-time.After(300 * time.Millisecond):
			var now JobView
			if b, err := os.ReadFile(file + ".now"); err == nil && json.Unmarshal(b, &now) == nil {
				a.job.step(now.Step, now.Done, now.Total)
			}
		}
	}
}

// putJSON replaces a file in one go, so a reader never sees half of it.
func putJSON(path string, v any) {
	b, _ := json.Marshal(v)
	os.Remove(path + "~")
	f, err := os.OpenFile(path+"~", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return
	}
	_, err = f.Write(b)
	if f.Close() == nil && err == nil {
		os.Rename(path+"~", path)
	}
}

// rootMain is the other side of root.
func rootMain(file, task string) {
	var t rootTask
	err := json.Unmarshal([]byte(task), &t)
	if err == nil && t.Fixture == "" { // the Mac must not fall asleep halfway
		exec.Command("/usr/bin/caffeinate", "-ims", "-w", strconv.Itoa(os.Getpid())).Start()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	last := time.Time{}
	say := func(s T, done, total int64) {
		if exists(file + ".stop") {
			cancel()
		}
		if time.Since(last) > 200*time.Millisecond || total == 0 || done == 0 {
			last = time.Now()
			putJSON(file+".now", JobView{Step: s, Done: done, Total: total})
		}
	}
	var res any
	if err == nil {
		r := Runner{t.Fixture}
		switch t.Kind {
		case "erase":
			res, err = t.erase(r, say)
		case "image":
			err = t.image(ctx, r, say)
		case "installer":
			res, err = t.installer(ctx, r, say)
		default:
			err = errors.New("unknown task")
		}
	}
	end := map[string]any{"Result": res}
	if err != nil {
		e := T{err.Error(), err.Error()}
		var x tErr
		if errors.As(err, &x) {
			e = T(x)
		}
		end = map[string]any{"Error": e}
	}
	putJSON(file+".end", end)
}

// withEFI mounts an EFI partition on a folder of its own for the time fn runs.
func withEFI(r Runner, dev string, readOnly bool, fn func(dir string) error) error {
	dir, err := os.MkdirTemp("", "hackfix-esp-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	args := []string{"mount"}
	if readOnly {
		args = append(args, "readOnly")
	}
	ctx := context.Background()
	if err := r.Do(ctx, nil, "/usr/sbin/diskutil", append(args, "-mountPoint", dir, dev)...); err != nil {
		return err
	}
	err = fn(dir)
	if e := r.Do(ctx, nil, "/usr/sbin/diskutil", "unmount", dev); e != nil {
		e = r.Do(ctx, nil, "/usr/sbin/diskutil", "unmount", "force", dev)
		err = errors.Join(err, e)
	}
	return err
}

// Folders that Linux installers make on an EFI partition.
var linuxDirs = []string{"ubuntu", "kubuntu", "fedora", "debian", "arch", "archlinux", "manjaro", "endeavouros", "cachyos", "linuxmint", "neon", "opensuse", "kali", "zorin", "gentoo", "nixos", "grub", "systemd", "linux", "loader"}

var linuxLoaders = [][]byte{[]byte("GRUB"), []byte("grub"), []byte("shim"), []byte("systemd-boot"), []byte("LoaderInfo")}

func dirNames(dir string) (out []string) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return
}

func isLinuxDir(n string) bool { return slices.Contains(linuxDirs, strings.ToLower(n)) }

// linuxESP tells whether an EFI partition holds nothing but Linux.
func linuxESP(dir string) bool {
	some := false
	for _, n := range dirNames(filepath.Join(dir, "EFI")) {
		switch {
		case isLinuxDir(n):
			some = true
		case strings.EqualFold(n, "BOOT"):
			for _, f := range dirNames(filepath.Join(dir, "EFI", n)) {
				if strings.EqualFold(f, "BOOTX64.EFI") && linuxLoader(filepath.Join(dir, "EFI", n, f)) {
					some = true
				}
			}
		default:
			return false
		}
	}
	return some
}

func linuxLoader(path string) bool {
	b, _ := os.ReadFile(path)
	return !bytes.Contains(b, []byte("OpenCore")) && slices.ContainsFunc(linuxLoaders, func(x []byte) bool { return bytes.Contains(b, x) })
}

// cleanESP takes the Linux boot files off the EFI partition that macOS and
// Windows share, after copying them to keep. If Linux had taken the place of
// the Windows loader, that one goes back.
func cleanESP(dir, keep string) error {
	ctx, efi := context.Background(), filepath.Join(dir, "EFI")
	move := func(rel string) error {
		from, to := filepath.Join(efi, rel), filepath.Join(keep, rel)
		if err := copyDir(ctx, from, to, func(int64) {}); err != nil {
			return err
		}
		return os.RemoveAll(from)
	}
	boot, windows := "", ""
	for _, n := range dirNames(efi) {
		switch {
		case isLinuxDir(n):
			if err := move(n); err != nil {
				return err
			}
		case strings.EqualFold(n, "BOOT"):
			boot = n
		case strings.EqualFold(n, "Microsoft"):
			for _, f := range []string{"Boot/bootmgfw.efi", "boot/bootmgfw.efi"} {
				if exists(filepath.Join(efi, n, f)) {
					windows = filepath.Join(efi, n, f)
				}
			}
		}
	}
	if boot == "" {
		return nil
	}
	for _, f := range dirNames(filepath.Join(efi, boot)) {
		if !strings.EqualFold(f, "BOOTX64.EFI") || !linuxLoader(filepath.Join(efi, boot, f)) {
			continue
		}
		if err := move(boot); err != nil {
			return err
		}
		if windows != "" {
			return copyFile(ctx, windows, filepath.Join(efi, boot, "bootx64.efi"), func(int64) {})
		}
	}
	return nil
}

// raw is where the bytes of a drive go. Tests use a plain file.
func raw(r Runner, dev string) string {
	if r.Fixture != "" {
		return filepath.Join(r.Fixture, "raw-"+dev)
	}
	return "/dev/r" + dev
}

type counter struct {
	n    int64
	said func(int64)
}

func (c *counter) Write(b []byte) (int, error) { c.n += int64(len(b)); c.said(c.n); return len(b), nil }

// image writes a system image over a USB drive and reads it back.
func (t *rootTask) image(ctx context.Context, r Runner, say func(T, int64, int64)) error {
	if err := sameUSB(r, t.USB); err != nil {
		return err
	}
	var in []io.Reader
	size := int64(0)
	for _, f := range t.Files {
		h, err := os.Open(f)
		if err != nil {
			return err
		}
		defer h.Close()
		st, err := h.Stat()
		if err != nil {
			return err
		}
		size += st.Size()
		in = append(in, h)
	}
	if size == 0 || size > t.USB.Size {
		return tErr{"الفلاشة أصغر من المطلوب", "The drive is too small"}
	}
	if err := r.Do(ctx, nil, "/usr/sbin/diskutil", "unmountDisk", "force", t.USB.Dev); err != nil {
		return err
	}
	out, err := os.OpenFile(raw(r, t.USB.Dev), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer out.Close()
	what := T{"الكتابة على الفلاشة", "Writing the drive"}
	buf, sum := make([]byte, 4<<20), sha256.New()
	src := io.TeeReader(io.MultiReader(in...), sum)
	for at := int64(0); ; {
		if ctx.Err() != nil {
			return tErr{"اتلغت. الفلاشة محتاجة تتعمل من الأول.", "Cancelled. The drive has to be made again."}
		}
		n, err := io.ReadFull(src, buf)
		if n > 0 {
			full := (n + 4095) / 4096 * 4096 // a raw device takes whole blocks only
			clear(buf[n:full])
			if _, err := out.WriteAt(buf[:full], at); err != nil {
				return err
			}
			at += int64(n)
			say(what, at, size)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if hex.EncodeToString(sum.Sum(nil)) != t.SHA {
		return errors.New("the image changed while it was written")
	}
	out.Sync()
	check, back := T{"مراجعة الفلاشة", "Checking the drive"}, sha256.New()
	for at := int64(0); at < size; {
		if ctx.Err() != nil {
			break
		}
		if _, err := out.ReadAt(buf, at); err != nil && err != io.EOF {
			return err
		}
		n := min(int64(len(buf)), size-at)
		back.Write(buf[:n])
		at += n
		say(check, at, size)
	}
	if ctx.Err() == nil && hex.EncodeToString(back.Sum(nil)) != t.SHA {
		return tErr{"الفلاشة رجّعت بيانات غلط. جرّب فلاشة تانية.", "The drive returned wrong data. Try another one."}
	}
	r.Do(context.Background(), nil, "/usr/sbin/diskutil", "eject", t.USB.Dev)
	return nil
}

var percentRe = regexp.MustCompile(`(\d+(?:\.\d+)?)%`)

// percent finds the last percentage in a piece of output.
func percent(s string) (int64, bool) {
	m := percentRe.FindAllStringSubmatch(s, -1)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[len(m)-1][1], 64)
	return int64(n), err == nil
}

const installerVolume = "HACKFIXMAC"

// installer makes a bootable macOS installer with Apple's own tool.
func (t *rootTask) installer(ctx context.Context, r Runner, say func(T, int64, int64)) (any, error) {
	if err := sameUSB(r, t.USB); err != nil {
		return nil, err
	}
	tool := filepath.Join(t.App, "Contents/Resources/createinstallmedia")
	if err := r.Do(ctx, nil, "/usr/bin/codesign", "--verify", "-R=anchor apple", tool); err != nil {
		return nil, tErr{"ملف التثبيت مش موقّع من Apple أو ناقص. امسحه من Applications ونزّله تاني.", "The installer is not signed by Apple or is incomplete. Delete it from Applications and download it again."}
	}
	what := T{"تجهيز الفلاشة", "Preparing the drive"}
	say(what, 0, 0)
	if err := r.Do(ctx, nil, "/usr/sbin/diskutil", "eraseDisk", "JHFS+", installerVolume, "GPT", t.USB.Dev); err != nil {
		return nil, err
	}
	what = T{"نسخ macOS على الفلاشة. بتاخد من 10 لـ 40 دقيقة.", "Copying macOS to the drive. This takes 10 to 40 minutes."}
	at := int64(0)
	said := func(s string) {
		if n, ok := percent(s); ok {
			at = n
		}
		say(what, at, 100)
	}
	say(what, 0, 100)
	if err := r.Do(ctx, said, tool, "--volume", "/Volumes/"+installerVolume, "--nointeraction"); err != nil {
		if ctx.Err() != nil {
			return nil, tErr{"اتلغت. الفلاشة محتاجة تتعمل من الأول.", "Cancelled. The drive has to be made again."}
		}
		return nil, err
	}
	return map[string]any{"name": strings.TrimSuffix(filepath.Base(t.App), ".app")}, nil
}
