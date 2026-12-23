package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestRegistryTables puts real firmware tables where Windows keeps them and
// reads them back. Only for a throwaway Wine prefix.
func TestRegistryTables(t *testing.T) {
	dir := os.Getenv("WINE_ACPI")
	if dir == "" {
		t.Skip("set WINE_ACPI, under Wine only")
	}
	adv := windows.NewLazySystemDLL("advapi32.dll")
	want := [][]byte{}
	write := func(key, file string) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var k syscall.Handle
		p, _ := syscall.UTF16PtrFromString(key)
		if r, _, _ := adv.NewProc("RegCreateKeyExW").Call(uintptr(windows.HKEY_LOCAL_MACHINE), uintptr(unsafe.Pointer(p)), 0, 0, 1 /* volatile */, 0xf003f, 0, uintptr(unsafe.Pointer(&k)), 0); r != 0 {
			t.Fatal(key, r)
		}
		n, _ := syscall.UTF16PtrFromString("00000000")
		if r, _, _ := adv.NewProc("RegSetValueExW").Call(uintptr(k), uintptr(unsafe.Pointer(n)), 0, 3, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b))); r != 0 {
			t.Fatal(r)
		}
		want = append(want, b)
	}
	write(`HARDWARE\ACPI\DSDT\HPQOEM\842A____\00000000`, filepath.Join(dir, "dsdt.dat"))
	names := []string{"SSDT", "SSD1", "SSD2"}
	l, _ := filepath.Glob(filepath.Join(dir, "ssdt*.dat"))
	for i, n := range names {
		write(`HARDWARE\ACPI\`+n+`\HPQOEM\T\00001000`, l[i])
	}
	got := acpiTables()
	if len(got) != len(want) || !bytes.Equal(got[0], want[0]) {
		t.Fatalf("%d tables", len(got))
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			found = found || bytes.Equal(g, w)
		}
		if !found {
			t.Error("a table is missing")
		}
	}
	if m := readACPI(got...); m.lpc() == "" {
		t.Error("the tables cannot be used")
	}
}

func TestDrivesNeverIncludeWindows(t *testing.T) {
	for _, s := range usbDrives() {
		if s.ID == systemDrive() {
			t.Error("the Windows drive is offered")
		}
	}
	if formatDialog(systemDrive()) == nil || formatDialog("..") == nil {
		t.Error("the Windows drive could be formatted")
	}
}
