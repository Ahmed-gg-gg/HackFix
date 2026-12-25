package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Where each kext lives: product name in dortania's build repo, path in the zip.
type kextSrc struct{ Product, Path string }

var catalog = map[string]kextSrc{
	"Lilu.kext":                   {"Lilu", "Lilu.kext"},
	"VirtualSMC.kext":             {"VirtualSMC", "Kexts/VirtualSMC.kext"},
	"SMCBatteryManager.kext":      {"VirtualSMC", "Kexts/SMCBatteryManager.kext"},
	"SMCProcessor.kext":           {"VirtualSMC", "Kexts/SMCProcessor.kext"},
	"SMCSuperIO.kext":             {"VirtualSMC", "Kexts/SMCSuperIO.kext"},
	"SMCLightSensor.kext":         {"VirtualSMC", "Kexts/SMCLightSensor.kext"},
	"WhateverGreen.kext":          {"WhateverGreen", "WhateverGreen.kext"},
	"AppleALC.kext":               {"AppleALC", "AppleALC.kext"},
	"ECEnabler.kext":              {"ECEnabler", "ECEnabler.kext"},
	"BrightnessKeys.kext":         {"BrightnessKeys", "BrightnessKeys.kext"},
	"IntelMausi.kext":             {"IntelMausi", "IntelMausi.kext"},
	"RealtekRTL8111.kext":         {"RealtekRTL8111", "RealtekRTL8111.kext"},
	"NVMeFix.kext":                {"NVMeFix", "NVMeFix.kext"},
	"RestrictEvents.kext":         {"RestrictEvents", "RestrictEvents.kext"},
	"IntelBluetoothFirmware.kext": {"IntelBluetoothFirmware", "IntelBluetoothFirmware.kext"},
	"IntelBTPatcher.kext":         {"IntelBluetoothFirmware", "IntelBTPatcher.kext"},
	"BlueToolFixup.kext":          {"BrcmPatchRAM", "BlueToolFixup.kext"},
	"VoodooPS2Controller.kext":    {"VoodooPS2", "VoodooPS2Controller.kext"},
	"VoodooI2C.kext":              {"VoodooI2C", "VoodooI2C.kext"},
	"VoodooI2CHID.kext":           {"VoodooI2C", "VoodooI2CHID.kext"},
	"SMCDellSensors.kext":         {"VirtualSMC", "Kexts/SMCDellSensors.kext"},
	"IntelBluetoothInjector.kext": {"IntelBluetoothFirmware", "IntelBluetoothInjector.kext"},
	"BrcmFirmwareData.kext":       {"BrcmPatchRAM", "BrcmFirmwareData.kext"},
	"BrcmPatchRAM2.kext":          {"BrcmPatchRAM", "BrcmPatchRAM2.kext"},
	"BrcmPatchRAM3.kext":          {"BrcmPatchRAM", "BrcmPatchRAM3.kext"},
	"BrcmBluetoothInjector.kext":  {"BrcmPatchRAM", "BrcmBluetoothInjector.kext"},
	"AirportBrcmFixup.kext":       {"AirportBrcmFixup", "AirportBrcmFixup.kext"},
	"VoodooI2CELAN.kext":          {"VoodooI2C", "VoodooI2CELAN.kext"},
	"VoodooRMI.kext":              {"VoodooRMI", "VoodooRMI.kext"},
	"VoodooSMBus.kext":            {"VoodooSMBus", "VoodooSMBus.kext"},
	"CpuTscSync.kext":             {"CpuTscSync", "CpuTscSync.kext"},
	"FeatureUnlock.kext":          {"FeatureUnlock", "FeatureUnlock.kext"},
	"HibernationFixup.kext":       {"HibernationFixup", "HibernationFixup.kext"},
	"RTCMemoryFixup.kext":         {"RTCMemoryFixup", "RTCMemoryFixup.kext"},
	"CryptexFixup.kext":           {"CryptexFixup", "CryptexFixup.kext"},
	"EmeraldSDHC.kext":            {"EmeraldSDHC", "EmeraldSDHC.kext"},
}

// pinned holds kexts that dortania's build repo does not carry: one release
// each, checked against the hash of the copy it was tested with. Both this and
// the matching catalog entries come from data/know.json.
var pinned = map[string]release{}

const gh = "https://github.com/"

// Updating replaces the whole kext, so kexts people commonly customise
// (key maps, touchpad settings) are never updated automatically.
var noUpdate = map[string]bool{"VoodooPS2Controller.kext": true, "VoodooI2C.kext": true, "VoodooI2CHID.kext": true, "VoodooI2CELAN.kext": true,
	"VoodooRMI.kext": true, "VoodooSMBus.kext": true, "itlwm.kext": true, "UTBDefault.kext": true}

type release struct{ Version, URL, SHA string }

const latestURL = "https://raw.githubusercontent.com/dortania/build-repo/builds/latest.json"

type Store struct {
	Dir      string
	mu       sync.Mutex // guards releases
	releases map[string]release
}

// forget drops the list of releases, so the next use reads it again.
func (s *Store) forget() {
	s.mu.Lock()
	s.releases = nil
	s.mu.Unlock()
}

var client = &http.Client{Timeout: 3 * time.Minute}

// get downloads a file, and asks again when the connection broke on the way.
func get(url string) (b []byte, err error) {
	for n := range 3 {
		if b, err = getWithin(url, client.Timeout); err == nil || !broke.MatchString(err.Error()) {
			return
		}
		time.Sleep(time.Duration(n+1) * pause)
	}
	return
}

var (
	broke = regexp.MustCompile(`EOF|connection reset|broken pipe|TLS handshake|HTTP 5\d\d`)
	pause = time.Second
)

func getWithin(url string, d time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 200<<20))
}

func (s *Store) index() (map[string]release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.releases != nil {
		return s.releases, nil
	}
	b, err := get(latestURL)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	out := maps.Clone(pinned)
	for k, v := range raw {
		var p struct {
			Versions []struct {
				Version string
				Links   struct{ Release string }
				Hashes  struct{ Release struct{ Sha256 string } }
			}
		}
		if json.Unmarshal(v, &p) == nil && len(p.Versions) > 0 {
			x := p.Versions[0]
			out[k] = release{x.Version, x.Links.Release, x.Hashes.Release.Sha256}
		}
	}
	s.releases = out
	return out, nil
}

// file downloads url once and only ever returns bytes with this SHA-256.
func (s *Store) file(url, sha string) ([]byte, error) {
	good := func(b []byte) bool {
		h := sha256.Sum256(b)
		return strings.EqualFold(hex.EncodeToString(h[:]), sha)
	}
	path := filepath.Join(s.Dir, sha)
	b, err := os.ReadFile(path)
	if err == nil && good(b) {
		return b, nil
	}
	if b, err = get(url); err != nil {
		return nil, err
	}
	if !good(b) {
		return nil, fmt.Errorf("checksum mismatch for %s, download rejected", filepath.Base(url))
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	return b, os.WriteFile(path, b, 0o600)
}

func (s *Store) release(product string) ([]byte, error) {
	idx, err := s.index()
	if err != nil {
		return nil, err
	}
	r, ok := idx[product]
	if !ok || r.URL == "" || len(r.SHA) != 64 {
		return nil, fmt.Errorf("no verified release for %s", product)
	}
	return s.file(r.URL, r.SHA)
}

// Fetch extracts one kext into kextsDir, replacing any copy there.
func (s *Store) Fetch(kext, kextsDir string) error {
	src, ok := catalog[kext]
	if !ok {
		return fmt.Errorf("unknown kext %s", kext)
	}
	b, err := s.release(src.Product)
	if err != nil {
		return err
	}
	dest := filepath.Join(kextsDir, kext)
	if src.Path == "" {
		if err := os.MkdirAll(filepath.Join(dest, "Contents"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dest, "Contents/Info.plist"), b, 0o644)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	n := 0
	for _, f := range z.File {
		rel, ok := strings.CutPrefix(f.Name, src.Path+"/")
		if !ok || rel == "" || !f.Mode().IsRegular() {
			continue
		}
		if !filepath.IsLocal(rel) || strings.Contains(rel, "\\") {
			return fmt.Errorf("unsafe path in archive for %s", kext)
		}
		p := filepath.Join(dest, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o755); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return fmt.Errorf("%s not found in its release archive", kext)
	}
	return nil
}
