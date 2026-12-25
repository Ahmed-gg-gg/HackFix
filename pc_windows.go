package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/cpu"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
)

func regString(path, name string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue(name)
	return strings.TrimSpace(s)
}

func regInt(path, name string) int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return -1
	}
	defer k.Close()
	n, _, err := k.GetIntegerValue(name)
	if err != nil {
		return -1
	}
	return int(n)
}

// scanPC reads the hardware without administrator rights and without
// changing anything.
func scanPC() (*PC, error) {
	p := &PC{SecureBoot: -1, FastStart: -1, BitLocker: -1}
	const cpuKey, biosKey = `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, `HARDWARE\DESCRIPTION\System\BIOS`
	p.CPU = strings.Join(strings.Fields(regString(cpuKey, "ProcessorNameString")), " ")
	p.AMD = strings.Contains(regString(cpuKey, "VendorIdentifier"), "AMD")
	p.Family, p.Model, p.Stepping = parseIdent(regString(cpuKey, "Identifier"))
	p.AVX2 = cpu.X86.HasAVX2
	p.Cores, p.Threads = cores()
	p.Maker, p.Product = regString(biosKey, "SystemManufacturer"), regString(biosKey, "SystemProductName")
	if v := regString(biosKey, "SystemVersion"); strings.EqualFold(p.Maker, "LENOVO") && v != "" { // the product is only a code there
		p.Product = v + " " + p.Product
	}
	p.Board, p.BIOS = regString(biosKey, "BaseBoardProduct"), strings.TrimSpace(regString(biosKey, "BIOSVersion")+" "+regString(biosKey, "BIOSReleaseDate"))
	const nt = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	p.Windows = regString(nt, "ProductName")
	build := regString(nt, "CurrentBuildNumber")
	if len(build) >= 5 && build >= "22000" { // the name was never updated
		p.Windows = strings.Replace(p.Windows, "Windows 10", "Windows 11", 1)
	}
	p.Windows = strings.TrimSpace(p.Windows + " " + build)
	if l, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil && len(l) > 0 {
		p.Lang = l[0]
	}
	p.SecureBoot = regInt(`SYSTEM\CurrentControlSet\Control\SecureBoot\State`, "UEFISecureBootEnabled")
	p.FastStart = regInt(`SYSTEM\CurrentControlSet\Control\Session Manager\Power`, "HiberbootEnabled")
	if regInt(`SYSTEM\CurrentControlSet\Control\Power`, "HibernateEnabled") == 0 {
		p.FastStart = 0 // it needs hibernation, which "powercfg /h off" turns off
	}
	var fw uint32
	if f := kernel32.NewProc("GetFirmwareType"); f.Find() == nil {
		f.Call(uintptr(unsafe.Pointer(&fw)))
	}
	p.UEFI = fw == 2
	mem := struct {
		Len, Load uint32
		Total     uint64
		Rest      [6]uint64
	}{Len: 64}
	kernel32.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&mem)))
	p.RAM = int((mem.Total + 1<<30 - 1) >> 30)
	mode := make([]byte, 220) // DEVMODEW
	binary.LittleEndian.PutUint16(mode[68:], 220)
	if r, _, _ := user32.NewProc("EnumDisplaySettingsW").Call(0, 0xffffffff, uintptr(unsafe.Pointer(&mode[0]))); r != 0 {
		p.ScreenW = int(binary.LittleEndian.Uint32(mode[172:]))
	}
	if err := p.devices(); err != nil {
		return nil, fmt.Errorf("device list: %w", err)
	}
	p.Laptop = portable(chassis(firmware("RSMB", 0))) || slices.Contains(p.HIDs, "PNP0C0A") && slices.Contains(p.HIDs, "PNP0C0D")
	p.Tables = acpiTables()
	if len(p.Tables) == 0 {
		p.Notes = append(p.Notes, "ACPI tables could not be read")
	}
	p.disks()
	if len(p.Disks) == 0 {
		p.Notes = append(p.Notes, "disks could not be read")
	}
	p.BitLocker = bitLocker()
	if p.CPU == "" || len(p.PCI) == 0 {
		return p, errors.New("Windows returned no processor or device information")
	}
	return p, nil
}

func cores() (n, threads int) {
	f := kernel32.NewProc("GetLogicalProcessorInformation")
	var size uint32
	f.Call(0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return
	}
	b := make([]byte, size)
	if r, _, _ := f.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
		return
	}
	for i := 0; i+32 <= int(size); i += 32 {
		if binary.LittleEndian.Uint32(b[i+8:]) == 0 { // one core
			n++
			for m := binary.LittleEndian.Uint64(b[i:]); m != 0; m &= m - 1 {
				threads++
			}
		}
	}
	return
}

func (p *PC) devices() error {
	for _, bus := range []string{"PCI", "USB", "HDAUDIO", "INTELAUDIO", "SOUNDWIRE", "ACPI"} {
		set, err := windows.SetupDiGetClassDevsEx(nil, bus, 0, windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT, 0, "")
		if err != nil {
			if bus == "PCI" {
				return err
			}
			continue
		}
		for i := 0; ; i++ {
			info, err := set.EnumDeviceInfo(i)
			if err != nil {
				if err == windows.ERROR_NO_MORE_ITEMS {
					break
				}
				if i > 4096 {
					break
				}
				continue
			}
			list := func(prop windows.SPDRP) []string {
				v, err := set.DeviceRegistryProperty(info, prop)
				if err != nil {
					return nil
				}
				switch v := v.(type) {
				case []string:
					return v
				case string:
					return []string{v}
				}
				return nil
			}
			one := func(prop windows.SPDRP) string { return strings.Join(list(prop), " ") }
			d := winDev{Bus: bus, Class: one(windows.SPDRP_CLASS), Name: one(windows.SPDRP_FRIENDLYNAME), HW: list(windows.SPDRP_HARDWAREID),
				Com: list(windows.SPDRP_COMPATIBLEIDS), Paths: list(windows.SPDRP_LOCATION_PATHS)}
			if d.Name == "" || bus == "PCI" {
				if n := one(windows.SPDRP_DEVICEDESC); n != "" {
					d.Name = n
				}
			}
			p.add(d)
		}
		set.Close()
	}
	return nil
}

// firmware reads a firmware table by provider and signature.
func firmware(provider string, id uint32) []byte {
	f := kernel32.NewProc("GetSystemFirmwareTable")
	prov := uintptr(binary.BigEndian.Uint32([]byte(provider)))
	n, _, _ := f.Call(prov, uintptr(id), 0, 0)
	if n == 0 || n > 1<<24 {
		return nil
	}
	b := make([]byte, n)
	got, _, _ := f.Call(prov, uintptr(id), uintptr(unsafe.Pointer(&b[0])), n)
	if got == 0 || got > n {
		return nil
	}
	return b[:got]
}

// acpiTables returns the DSDT and then every SSDT. Windows keeps copies in
// the registry; the firmware call only reaches the first SSDT.
func acpiTables() [][]byte {
	var dsdt []byte
	var ssdt [][]byte
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\ACPI`, registry.ENUMERATE_SUB_KEYS)
	if err == nil {
		names, _ := root.ReadSubKeyNames(-1)
		root.Close()
		slices.Sort(names)
		for _, n := range names {
			if n != "DSDT" && !strings.HasPrefix(n, "SSD") {
				continue
			}
			for _, b := range regTables(`HARDWARE\ACPI\`+n, 0) {
				if string(b[:4]) == "DSDT" {
					dsdt = b
				} else if string(b[:4]) == "SSDT" {
					ssdt = append(ssdt, b)
				}
			}
		}
	}
	if dsdt == nil {
		dsdt = firmware("ACPI", binary.LittleEndian.Uint32([]byte("DSDT")))
	}
	if len(dsdt) < 36 {
		return nil
	}
	if len(ssdt) == 0 {
		if b := firmware("ACPI", binary.LittleEndian.Uint32([]byte("SSDT"))); len(b) > 36 {
			ssdt = append(ssdt, b)
		}
	}
	return append([][]byte{dsdt}, ssdt...)
}

func regTables(path string, depth int) (out [][]byte) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil || depth > 4 {
		return nil
	}
	defer k.Close()
	vals, _ := k.ReadValueNames(-1)
	for _, v := range vals {
		n, _, err := k.GetValue(v, nil)
		if n < 36 || n > 1<<24 || err != nil && err != registry.ErrShortBuffer {
			continue
		}
		b := make([]byte, n)
		if n, _, err = k.GetValue(v, b); err == nil && int(binary.LittleEndian.Uint32(b[4:])) == n {
			out = append(out, b)
		}
	}
	subs, _ := k.ReadSubKeyNames(-1)
	for _, s := range subs {
		out = append(out, regTables(path+`\`+s, depth+1)...)
	}
	return out
}

const (
	ioctlQuery    = 0x2d1400
	ioctlLayout   = 0x70050
	ioctlGeometry = 0x700a0
	ioctlExtents  = 0x560000
)

// device asks a disk or volume a question that needs no access rights.
func device(path string, code uint32, in []byte, size int) ([]byte, error) {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	out := make([]byte, size)
	var ip *byte
	if len(in) > 0 {
		ip = &in[0]
	}
	var n uint32
	err = windows.DeviceIoControl(h, code, ip, uint32(len(in)), &out[0], uint32(size), &n, nil)
	return out[:n], err
}

func systemDrive() string {
	d, err := windows.GetSystemWindowsDirectory()
	if err != nil || len(d) < 2 {
		return "C:"
	}
	return strings.ToUpper(d[:2])
}

func (p *PC) disks() {
	win := -1
	if b, err := device(`\\.\`+systemDrive(), ioctlExtents, nil, 1024); err == nil && len(b) >= 12 {
		win = int(binary.LittleEndian.Uint32(b[8:]))
	}
	for i := range 32 {
		path := fmt.Sprintf(`\\.\PhysicalDrive%d`, i)
		g, err := device(path, ioctlGeometry, nil, 256)
		if err != nil || len(g) < 32 {
			continue
		}
		d := Disk{Number: i, Windows: i == win}
		if b, err := device(path, ioctlQuery, make([]byte, 12), 1024); err == nil {
			d.Name, d.Bus = diskName(b)
		}
		if b, err := device(path, ioctlLayout, nil, 48+144*128); err == nil {
			gpt, parts := diskLayout(b)
			d.fill(binary.LittleEndian.Uint64(g[24:]), gpt, parts)
		} else {
			d.GB = int(binary.LittleEndian.Uint64(g[24:]) / 1e9)
		}
		if d.Windows {
			var free uint64
			if windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(systemDrive()+`\`), &free, nil, nil) == nil {
				d.WinFree = int(free >> 30)
			}
		}
		p.Disks = append(p.Disks, d)
	}
}

// powershell runs one read-only query without showing a window.
func powershell(script string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dir, _ := windows.GetSystemDirectory()
	c := exec.CommandContext(ctx, filepath.Join(dir, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	b, _ := c.Output()
	return strings.TrimSpace(string(b))
}

// bitLocker asks the shell, which answers without administrator rights.
func bitLocker() int {
	switch powershell(`(New-Object -ComObject Shell.Application).NameSpace('` + systemDrive() + `').Self.ExtendedProperty('System.Volume.BitLockerProtection')`) {
	case "0", "2":
		return 0
	case "1", "3", "4", "5", "6", "8":
		return 1
	}
	return -1
}

var letterRe = regexp.MustCompile(`^[A-Z]:$`)

// usbDrives lists drives that may be written to: removable ones, and fixed
// ones that hang off USB. The Windows drive is never listed.
func usbDrives() []Stick {
	out := []Stick{}
	mask, _ := windows.GetLogicalDrives()
	for i := range 26 {
		l := string(rune('A'+i)) + ":"
		if mask>>i&1 == 0 || l == systemDrive() || i < 2 {
			continue
		}
		kind := windows.GetDriveType(windows.StringToUTF16Ptr(l + `\`))
		if kind != windows.DRIVE_REMOVABLE && kind != windows.DRIVE_FIXED {
			continue
		}
		s := Stick{ID: l, Root: l + `\`}
		bus := ""
		if b, err := device(`\\.\`+l, ioctlQuery, make([]byte, 12), 1024); err == nil {
			s.Name, bus = diskName(b)
		}
		if kind == windows.DRIVE_FIXED && bus != "USB" {
			continue
		}
		var serial uint32
		label, fs := make([]uint16, 261), make([]uint16, 261)
		if windows.GetVolumeInformation(windows.StringToUTF16Ptr(s.Root), &label[0], 261, &serial, nil, nil, &fs[0], 261) == nil {
			s.Serial = fmt.Sprintf("%08X", serial)
			s.Label, s.FS = windows.UTF16ToString(label), windows.UTF16ToString(fs)
		}
		var free, total uint64
		if windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(s.Root), &free, &total, nil) == nil {
			s.Free, s.Size = int64(free), int64(total)
		}
		if s.Size == 0 && s.FS == "" && kind == windows.DRIVE_REMOVABLE && s.Name == "" {
			continue // an empty card reader
		}
		s.OC = exists(filepath.Join(s.Root, "EFI", "OC", "config.plist"))
		out = append(out, s)
	}
	return out
}

// formatDialog opens Windows' own format window; the user decides there.
func formatDialog(letter string) error {
	if !letterRe.MatchString(letter) || !slices.ContainsFunc(usbDrives(), func(s Stick) bool { return s.ID == letter }) {
		return errors.New("not a USB drive")
	}
	// The dialog runs until it is closed, on a thread of its own.
	go func() {
		runtime.LockOSThread()
		windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
		shell32.NewProc("SHFormatDrive").Call(uintptr(windows.GetDesktopWindow()), uintptr(letter[0]-'A'), 0xffff, 1)
		windows.CoUninitialize()
		runtime.UnlockOSThread()
	}()
	return nil
}

// windowsTask does the Windows side of the preparation the user asked for.
// Only what is named here can run.
func windowsTask(name string) error {
	verb, file, args := "open", "", ""
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	switch name {
	case "faststart": // Windows asks for permission first
		verb, file, args = "runas", filepath.Join(dir, "powercfg.exe"), "/h off"
	case "clock": // keep the hardware clock in UTC, as macOS does
		verb, file, args = "runas", filepath.Join(dir, "reg.exe"), `add HKLM\SYSTEM\CurrentControlSet\Control\TimeZoneInformation /v RealTimeIsUniversal /t REG_DWORD /d 1 /f`
	case "bitlocker":
		file, args = filepath.Join(dir, "control.exe"), "/name Microsoft.BitLockerDriveEncryption"
	case "disks":
		file, args = filepath.Join(dir, "mmc.exe"), filepath.Join(dir, "diskmgmt.msc")
	default:
		return errors.New("unknown task")
	}
	str := windows.StringToUTF16Ptr
	err = windows.ShellExecute(0, str(verb), str(file), str(args), nil, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errCancelled
	}
	return err
}

// hidden runs one of Windows's own tools without a console window.
func hidden(name string, args ...string) *exec.Cmd {
	dir, err := windows.GetSystemDirectory()
	c := exec.Command(filepath.Join(dir, name), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	c.Err = errors.Join(c.Err, err)
	return c
}

// elevate starts this program once more, after Windows has asked the user.
func elevate(args string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	str := windows.StringToUTF16Ptr
	err = windows.ShellExecute(0, str("runas"), str(self), str(args), nil, windows.SW_HIDE)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return errCancelled
	}
	return err
}
