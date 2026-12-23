package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Stick is a USB drive that may be written to.
type Stick struct {
	ID     string `json:"id"` // drive letter
	Root   string `json:"-"`
	Name   string `json:"name"`
	Label  string `json:"label"`
	FS     string `json:"fs"`
	Size   int64  `json:"size"`
	Free   int64  `json:"free"`
	OC     bool   `json:"oc"` // already holds OpenCore
	Serial string `json:"-"`
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func treeSize(dirs ...string) (n int64) {
	for _, d := range dirs {
		filepath.WalkDir(d, func(_ string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if i, err := e.Info(); err == nil {
					n += i.Size()
				}
			}
			return nil
		})
	}
	return
}

// copyFile copies, flushes to the drive, and reads the copy back.
func copyFile(ctx context.Context, src, dst string, wrote func(int64)) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	want, buf := sha256.New(), make([]byte, 4<<20)
	for err == nil {
		if err = ctx.Err(); err != nil {
			break
		}
		var n int
		n, err = in.Read(buf)
		if n > 0 {
			want.Write(buf[:n])
			if _, werr := out.Write(buf[:n]); werr != nil {
				err = werr
			}
			wrote(int64(n))
		}
	}
	if err == io.EOF {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	back, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer back.Close()
	got := sha256.New()
	if _, err := io.CopyBuffer(got, back, buf); err != nil {
		return err
	}
	if !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
		return fmt.Errorf("%s was not written correctly; the drive may be faulty", filepath.Base(dst))
	}
	return nil
}

func copyDir(ctx context.Context, src, dst string, wrote func(int64)) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if e.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		if !e.Type().IsRegular() {
			return nil
		}
		return copyFile(ctx, p, filepath.Join(dst, rel), wrote)
	})
}

// freeName returns base, or base-2, base-3... whichever is unused.
func freeName(base string) string {
	n := base
	for i := 2; exists(n); i++ {
		n = fmt.Sprintf("%s-%d", base, i)
	}
	return n
}

// writeStick puts the EFI, macOS recovery and extra files on the drive. What
// was in the way is renamed, never deleted.
func writeStick(ctx context.Context, st Stick, efi, recovery string, extra map[string][]byte, j *Job) ([]T, error) {
	if !strings.EqualFold(st.FS, "FAT32") {
		return nil, tErr{"الفلاشة لازم تكون FAT32. افرمتها الأول من الزرار اللي جنبها.", "The drive must be FAT32. Format it first with the button next to it."}
	}
	need := treeSize(efi, recovery) + 8<<20
	for _, b := range extra {
		need += int64(len(b))
	}
	recDst := filepath.Join(st.Root, recoveryDir)
	replacing := treeSize(recDst)
	if st.Free+replacing < need {
		return nil, tErr{fmt.Sprintf("المساحة الفاضية على الفلاشة قليلة: محتاج %d ميجا", need>>20), fmt.Sprintf("Not enough free space on the drive: %d MB needed", need>>20)}
	}
	var log []T
	say := func(ar, en string, a ...any) { log = append(log, T{fmt.Sprintf(ar, a...), fmt.Sprintf(en, a...)}) }
	total, done := treeSize(efi, recovery), int64(0)
	step := T{"نسخ الملفات للفلاشة", "Copying files to the drive"}
	wrote := func(n int64) { done += n; j.step(step, done, total) }

	// The EFI folder goes in under another name and is renamed when complete.
	tmp := filepath.Join(st.Root, "EFI.new")
	if err := os.RemoveAll(tmp); err != nil {
		return nil, err
	}
	if err := copyDir(ctx, efi, tmp, wrote); err != nil {
		os.RemoveAll(tmp)
		return nil, err
	}
	dst := filepath.Join(st.Root, "EFI")
	if exists(dst) {
		old := freeName(filepath.Join(st.Root, "EFI-old"))
		if err := os.Rename(dst, old); err != nil {
			os.RemoveAll(tmp)
			return nil, err
		}
		say("كان فيه فولدر EFI على الفلاشة، واتغير اسمه لـ %s", "The drive already had an EFI folder; it is now called %s", filepath.Base(old))
	}
	if err := os.Rename(tmp, dst); err != nil {
		return nil, err
	}
	say("EFI جاهز على الفلاشة", "EFI is on the drive")
	if recovery != "" {
		if err := os.RemoveAll(recDst); err != nil { // Apple's own files, which can be downloaded again
			return nil, err
		}
		if err := copyDir(ctx, recovery, recDst, wrote); err != nil {
			os.RemoveAll(recDst)
			return nil, err
		}
		say("ملف تسطيب ماك جاهز على الفلاشة", "The macOS installer is on the drive")
	}
	for _, name := range slices.Sorted(mapKeys(extra)) {
		if err := os.WriteFile(filepath.Join(st.Root, name), extra[name], 0o644); err != nil {
			return nil, err
		}
		say("%s", "%s", name)
	}
	return log, nil
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// swapOC is efi_apply.sh for drives this user can write to directly: every
// file is copied next to the original and compared, then swapped in, with
// config.plist last; any failure puts the originals back.
func swapOC(oc, src string, files []string, expect []byte) (err error) {
	for _, f := range files {
		if !filepath.IsLocal(f) || f != "config.plist" && !strings.HasPrefix(f, "ACPI/") && !strings.HasPrefix(f, "Kexts/") {
			return errors.New("ERR path")
		}
	}
	now, err := os.ReadFile(filepath.Join(oc, "config.plist"))
	if err != nil {
		return errors.New("ERR no-opencore")
	}
	if !bytes.Equal(now, expect) {
		return errors.New("ERR changed-since-scan")
	}
	at := func(f, ext string) string { return filepath.Join(oc, filepath.FromSlash(f)) + ext }
	defer func() {
		for _, f := range files {
			os.RemoveAll(at(f, ".hfnew"))
		}
	}()
	ctx := context.Background()
	for _, f := range files {
		from := filepath.Join(src, filepath.FromSlash(f))
		if err := errors.Join(os.RemoveAll(at(f, ".hfnew")), os.RemoveAll(at(f, ".hfold")), os.MkdirAll(filepath.Dir(at(f, "")), 0o755)); err != nil {
			return err
		}
		i, err := os.Stat(from)
		if err != nil {
			return err
		}
		if i.IsDir() {
			err = copyDir(ctx, from, at(f, ".hfnew"), func(int64) {})
		} else {
			err = copyFile(ctx, from, at(f, ".hfnew"), func(int64) {})
		}
		if err != nil {
			return err
		}
	}
	var done []string
	defer func() {
		if err == nil {
			for _, f := range files {
				os.RemoveAll(at(f, ".hfold"))
			}
			return
		}
		for _, f := range slices.Backward(done) {
			os.RemoveAll(at(f, ""))
			if exists(at(f, ".hfold")) {
				os.Rename(at(f, ".hfold"), at(f, ""))
			}
		}
		err = fmt.Errorf("ROLLED BACK: %w", err)
	}()
	for _, f := range files {
		done = append(done, f)
		if exists(at(f, "")) {
			if err := os.Rename(at(f, ""), at(f, ".hfold")); err != nil {
				done = done[:len(done)-1]
				return err
			}
		}
		if err := os.Rename(at(f, ".hfnew"), at(f, "")); err != nil {
			return err
		}
	}
	return nil
}
