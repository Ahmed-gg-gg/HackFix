package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestRealTables dumps what readACPI sees in real firmware tables, so that a
// script can compare it with iasl's own disassembly.
func TestRealTables(t *testing.T) {
	dir := os.Getenv("ACPIDIR")
	if dir == "" {
		t.Skip("set ACPIDIR")
	}
	ds, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, d := range ds {
		b, err := os.ReadFile(filepath.Join(d, "dsdt.dat"))
		if err != nil {
			continue
		}
		j, _ := json.Marshal(readACPI(b).Objs)
		os.WriteFile(filepath.Join(d, "objs.json"), j, 0o644)
	}
}

// TestTablesOnRealFirmware writes the tables HackFix would make for each real
// machine, with the patched DSDT, for iasl and acpiexec to check.
func TestTablesOnRealFirmware(t *testing.T) {
	dir := os.Getenv("ACPIDIR")
	if dir == "" {
		t.Skip("set ACPIDIR")
	}
	// ACPICA's interpreter always answers yes to this name and no to Darwin.
	real := isDarwin
	isDarwin = append([]byte("_OSI"), amlStr("Windows 2009")...)
	defer func() { isDarwin = real }()
	ds, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, d := range ds {
		b, err := os.ReadFile(filepath.Join(d, "dsdt.dat"))
		if err != nil {
			continue
		}
		tabs := [][]byte{b}
		ss, _ := filepath.Glob(filepath.Join(d, "ssdt*.dat"))
		for _, s := range ss {
			x, _ := os.ReadFile(s)
			tabs = append(tabs, x)
		}
		m := readACPI(tabs...)
		out := filepath.Join(d, "out")
		os.RemoveAll(out)
		os.MkdirAll(out, 0o755)
		n, _ := os.ReadFile(filepath.Join(d, "name"))
		laptop := len(n) > 0 && n[0] == 'N'
		ec, patches := m.ssdtEC(laptop)
		for name, x := range map[string][]byte{"ec": ec, "rtc": m.ssdtRTC(), "imei": m.ssdtIMEI(), "pmc": m.ssdtPMC(), "plug": m.ssdtPlug(16), "pnlf": ssdtPNLF(m.child(0x20000))} {
			if x != nil {
				os.WriteFile(filepath.Join(out, name+".aml"), x, 0o644)
			}
		}
		for i := range tabs {
			tab := append([]byte{}, m.Tables[i]...)
			for _, p := range patches {
				// what OpenCore does: go to Base, skip, replace once
				at := m.get(p["Base"].(string))
				if at.Table != i {
					continue
				}
				pos := at.Start
				for k := uint64(0); ; k++ {
					j := bytes.Index(tab[pos:], p["Find"].([]byte))
					if k == p["Skip"].(uint64) {
						copy(tab[pos+j:], p["Replace"].([]byte))
						break
					}
					pos += j + 1
				}
			}
			os.WriteFile(filepath.Join(out, fmt.Sprintf("fw%d.aml", i)), amlSum(tab), 0o644)
		}
		var ecs []string
		for _, o := range m.hid("PNP0C09") {
			ecs = append(ecs, o.Path)
		}
		s := fmt.Sprintf("root=%s lpc=%s gfx=%s ec=%v awac=%d rtc=%d stas=%v patches=%d", m.pciRoot(), m.lpc(), m.child(0x20000), ecs, len(m.hid("ACPI000E")), len(m.hid("PNP0B00")), m.get(`\STAS`) != nil, len(patches))
		os.WriteFile(filepath.Join(out, "info"), []byte(s), 0o644)
	}
}
