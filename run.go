package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// T is a message in Arabic and English.
type T struct {
	Ar string `json:"ar"`
	En string `json:"en"`
}

// Runner runs system commands. With a fixture directory it answers from
// saved files instead, so the logic can be tested away from a Mac.
type Runner struct{ Fixture string }

// fake is the stand-in for a tool in a fixture that has one in its bin
// folder. It lets tests change disks that only exist on paper.
func (r Runner) fake(name string) string {
	if r.Fixture == "" {
		return ""
	}
	p, _ := filepath.Abs(filepath.Join(r.Fixture, "bin", filepath.Base(name)))
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func (r Runner) Out(key string, name string, args ...string) string {
	if p := r.fake(name); p != "" {
		b, _ := exec.Command(p, args...).Output()
		return string(b)
	}
	if r.Fixture != "" {
		b, _ := os.ReadFile(filepath.Join(r.Fixture, key))
		return string(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, name, args...).Output()
	return string(b)
}

// root is where the files of the system are.
func (r Runner) root() string {
	if r.Fixture != "" {
		return filepath.Join(r.Fixture, "root")
	}
	return "/"
}

func (r Runner) Exists(path string) bool {
	if r.Fixture != "" {
		b, _ := os.ReadFile(filepath.Join(r.Fixture, "paths"))
		if strings.Contains(string(b), path+"\n") {
			return true
		}
		path = filepath.Join(r.Fixture, "root", path)
	}
	_, err := os.Stat(path)
	return err == nil
}

// Do runs a command that may take long and changes something. It hands over
// the output piece by piece and returns the last of it with the error.
func (r Runner) Do(ctx context.Context, said func(string), name string, args ...string) error {
	if p := r.fake(name); p != "" {
		name = p
	} else if r.Fixture != "" {
		return errors.New(name + " is not part of this test")
	}
	c := exec.CommandContext(ctx, name, args...)
	t := &teller{said: said}
	c.Stdout, c.Stderr = t, t
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New(strings.TrimSpace(filepath.Base(name) + ": " + err.Error() + "\n" + t.last))
	}
	return nil
}

// teller passes output on and remembers the end of it.
type teller struct {
	said func(string)
	last string
}

func (t *teller) Write(b []byte) (int, error) {
	if t.said != nil {
		t.said(string(b))
	}
	t.last += string(b)
	if n := len(t.last); n > 600 {
		t.last = t.last[n-600:]
	}
	return len(b), nil
}

func (r Runner) User(name string, args ...string) error {
	if r.Fixture != "" {
		return nil
	}
	var eb bytes.Buffer
	c := exec.Command(name, args...)
	c.Stderr = &eb
	if err := c.Run(); err != nil {
		return errors.New(strings.TrimSpace(name + ": " + err.Error() + " " + eb.String()))
	}
	return nil
}

var errCancelled = errors.New("cancelled")

const adminScript = `on run argv
set c to ""
repeat with a in argv
set c to c & quoted form of (a as text) & " "
end repeat
do shell script c with prompt "HackFix" with administrator privileges
end run`

// Admin runs argv as root through the standard macOS password dialog.
func (r Runner) Admin(argv ...string) (string, error) {
	if r.Fixture != "" {
		b, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		return string(b), err
	}
	b, err := exec.Command("/usr/bin/osascript", append([]string{"-e", adminScript}, argv...)...).CombinedOutput()
	if err != nil && strings.Contains(string(b), "-128") {
		return "", errCancelled
	}
	return string(b), err
}
