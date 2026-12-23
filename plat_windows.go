package main

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const onWindows = true

//go:embed dist/HackFix-Mac.zip
var macZip []byte

func detach(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

func openURL(u string) error {
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr(u), nil, nil, windows.SW_SHOWNORMAL)
}

func dataDir() (string, error) {
	d, err := os.UserCacheDir() // %LocalAppData%
	return filepath.Join(d, "HackFix"), err
}

// fatal shows the error in a window: the app has no console.
func fatal(msg string) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(msg), windows.StringToUTF16Ptr("HackFix"), windows.MB_ICONERROR|windows.MB_OK)
	os.Exit(1)
}
