//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

const onWindows = false

var macZip []byte // only the Windows edition carries the Mac one

func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func openURL(u string) error { return exec.Command("open", u).Run() }

func dataDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "HackFix"), err
}

func fatal(msg string) {
	os.Stderr.WriteString(msg + "\n")
	os.Exit(1)
}

var errNotHere = errors.New("this only works in the Windows edition")

func scanPC() (*PC, error)      { return nil, errNotHere }
func usbDrives() []Stick        { return nil }
func formatDialog(string) error { return errNotHere }
func windowsTask(string) error  { return errNotHere }
func elevate(string) error      { return errNotHere }

func hidden(name string, args ...string) *exec.Cmd { return exec.Command(name, args...) }
