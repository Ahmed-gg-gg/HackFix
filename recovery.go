package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Downloads macOS Recovery from Apple the way a Mac's own Internet Recovery
// does. A port of OpenCore's macrecovery.py by vit9696.

var recoveryServer = "http://osrecovery.apple.com" // tests replace it

// The key Apple signs recovery chunk lists with, as macrecovery.py has it.
const appleKey = "C3E748CAD9CD384329E10E25A91E43E1A762FF529ADE578C935BDDF9B13F2179D4855E6FC89E9E29CA12517D17DFA1EDCE0BEBF0EA7B461FFE61D94E2BDF72C1" +
	"96F89ACD3536B644064014DAE25A15DB6BB0852ECBD120916318D1CCDEA3C84C92ED743FC176D0BACA920D3FCF3158AFF731F88CE0623182A8ED67E650515F75" +
	"745909F07D415F55FC15A35654D118C55A462D37A3ACDA08612F3F3F6571761EFCCBCC299AEE99B3A4FD6212CCFFF5EF37A2C334E871191F7E1C31960E010A54" +
	"E86FA3F62E6D6905E1CD57732410A3EB0C6B4DEFDABE9F59BF1618758C751CD56CEF851D1C0EAA1C558E37AC108DA9089863D20E2E7E4BF475EC66FE6B3EFDCF"

var recoveryKey, _ = new(big.Int).SetString(appleKey, 16)

const recoveryDir = "com.apple.recovery.boot"

var slow = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: time.Minute, TLSHandshakeTimeout: 30 * time.Second}}

func hexID(n int) string {
	b := make([]byte, n/2)
	rand.Read(b)
	return strings.ToUpper(hex.EncodeToString(b))
}

func recoveryReq(ctx context.Context, method, url, cookie, body string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Close = true
	r.Header.Set("User-Agent", "InternetRecovery/1.0")
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	if body != "" {
		r.Header.Set("Content-Type", "text/plain")
	}
	resp, err := slow.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, tErr{fmt.Sprintf("سيرفر Apple رد بكود %d. جرّب تاني بعد شوية.", resp.StatusCode), fmt.Sprintf("Apple's server answered with code %d. Try again in a while.", resp.StatusCode)}
	}
	return resp, nil
}

// recoveryInfo asks Apple where the image for this macOS is.
func recoveryInfo(ctx context.Context, v macVer) (map[string]string, error) {
	resp, err := recoveryReq(ctx, "GET", recoveryServer+"/", "", "")
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	session := ""
	for _, c := range resp.Header.Values("Set-Cookie") {
		if s, _, _ := strings.Cut(c, ";"); strings.HasPrefix(s, "session=") {
			session = s
		}
	}
	if session == "" {
		return nil, errors.New("Apple's server gave no session")
	}
	kind := "default"
	if v.Latest {
		kind = "latest"
	}
	body := strings.Join([]string{"cid=" + hexID(16), "sn=" + v.MLB, "bid=" + v.Board, "k=" + hexID(64), "fg=" + hexID(64), "os=" + kind}, "\n")
	resp, err = recoveryReq(ctx, "POST", recoveryServer+"/InstallationPayload/RecoveryImage", session, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return nil, err
	}
	info := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ": "); ok {
			info[k] = v
		}
	}
	for _, k := range []string{"AU", "AT", "CU", "CT"} {
		if info[k] == "" {
			return nil, fmt.Errorf("Apple's answer lacks %s", k)
		}
	}
	return info, nil
}

// chunk is one checked piece of the image.
type chunk struct {
	Size uint32
	Sum  [32]byte
}

// readChunklist checks Apple's signature and returns the pieces.
func readChunklist(b []byte) ([]chunk, error) {
	bad := errors.New("the chunk list is damaged")
	if len(b) < 0x24 || string(b[:4]) != "CNKL" || binary.LittleEndian.Uint32(b[4:]) != 0x24 || b[8] != 1 || b[9] != 1 {
		return nil, bad
	}
	n, at, sig := binary.LittleEndian.Uint64(b[12:]), binary.LittleEndian.Uint64(b[20:]), binary.LittleEndian.Uint64(b[28:])
	if n == 0 || n > 1<<20 || at != 0x24 || sig != at+n*0x24 || uint64(len(b)) != sig+256 {
		return nil, bad
	}
	if b[10] != 1 {
		return nil, errors.New("the chunk list is not signed by Apple")
	}
	le := slices.Clone(b[sig:])
	slices.Reverse(le)
	sum := sha256.Sum256(b[:sig])
	want, _ := new(big.Int).SetString("1"+strings.Repeat("f", 404)+"003031300d060960864801650304020105000420"+hex.EncodeToString(sum[:]), 16)
	if new(big.Int).Exp(new(big.Int).SetBytes(le), big.NewInt(0x10001), recoveryKey).Cmp(want) != 0 {
		return nil, errors.New("the chunk list is not signed by Apple")
	}
	out := make([]chunk, n)
	for i := range out {
		e := b[at+uint64(i)*0x24:]
		out[i].Size = binary.LittleEndian.Uint32(e)
		copy(out[i].Sum[:], e[4:36])
	}
	return out, nil
}

// checkImage compares the image with Apple's signed list.
func checkImage(ctx context.Context, dmg, list string, progress func(done, total int64)) error {
	b, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	chunks, err := readChunklist(b)
	if err != nil {
		return err
	}
	f, err := os.Open(dmg)
	if err != nil {
		return err
	}
	defer f.Close()
	for i, c := range chunks {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h := sha256.New()
		if n, err := io.CopyN(h, f, int64(c.Size)); err != nil || n != int64(c.Size) || [32]byte(h.Sum(nil)) != c.Sum {
			return tErr{"ملف ماك اللي نزل فيه جزء تالف. نزّله تاني.", "Part of the macOS download is damaged. Download it again."}
		}
		progress(int64(i+1), int64(len(chunks)))
	}
	if n, _ := f.Read(make([]byte, 1)); n != 0 {
		return tErr{"ملف ماك اللي نزل أكبر من المفروض. نزّله تاني.", "The macOS download is larger than it should be. Download it again."}
	}
	return nil
}

// fetchBig downloads to path, picking up where a broken connection stopped.
func fetchBig(ctx context.Context, url, token, path string, progress func(done, total int64)) error {
	return fetchOn(ctx, url, token, path, false, progress)
}

// remoteSize asks how big a file is.
func remoteSize(ctx context.Context, url string) (int64, error) {
	r, err := http.NewRequestWithContext(ctx, "HEAD", url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(r)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength <= 0 {
		return 0, fmt.Errorf("the server answered with code %d", resp.StatusCode)
	}
	return resp.ContentLength, nil
}

// hashAll is the SHA-256 of several files, as if they were one.
func hashAll(files []string) string {
	h := sha256.New()
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			return ""
		}
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fetchOn is fetchBig, and with resume it goes on where an earlier run ended.
func fetchOn(ctx context.Context, url, token, path string, resume bool, progress func(done, total int64)) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	var at, total int64
	if resume {
		if at, err = f.Seek(0, io.SeekEnd); err != nil {
			return err
		}
	}
	var last error
	for try := 0; try < 8; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryWait * time.Duration(try)):
			}
		}
		was := at
		last = func() error {
			r, err := http.NewRequestWithContext(ctx, "GET", url, nil)
			if err != nil {
				return err
			}
			if token != "" { // Apple's own server
				r.Header.Set("User-Agent", "InternetRecovery/1.0")
				r.Header.Set("Cookie", "AssetToken="+token)
			}
			if at > 0 {
				r.Header.Set("Range", fmt.Sprintf("bytes=%d-", at))
			}
			resp, err := slow.Do(r)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			switch resp.StatusCode {
			case 200:
				at = 0
				total = resp.ContentLength
			case 206:
				if total == 0 {
					total = at + resp.ContentLength
				}
			case http.StatusRequestedRangeNotSatisfiable: // all of it is here
				if resume && at > 0 {
					progress(at, at)
					return nil
				}
				return errors.New("the server refused to go on with the download")
			default:
				return fmt.Errorf("the server answered with code %d", resp.StatusCode)
			}
			if _, err := f.Seek(at, io.SeekStart); err != nil {
				return err
			}
			if err := f.Truncate(at); err != nil {
				return err
			}
			buf := make([]byte, 1<<20)
			for {
				n, err := io.ReadFull(resp.Body, buf)
				if n > 0 {
					if _, err := f.Write(buf[:n]); err != nil {
						return err
					}
					at += int64(n)
					progress(at, total)
				}
				if err == io.EOF || err == io.ErrUnexpectedEOF && (total <= 0 || at == total) {
					break
				}
				if err != nil {
					return err
				}
			}
			if total > 0 && at < total {
				return io.ErrUnexpectedEOF
			}
			return nil
		}()
		if last == nil {
			return f.Sync()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if at > was { // it moved forward, so keep trying
			try = 0
		}
	}
	return last
}

var retryWait = 3 * time.Second

// getRecovery leaves BaseSystem.dmg and its chunk list, both verified, in dir.
func getRecovery(ctx context.Context, v macVer, dir string, j *Job) error {
	dmg, list := filepath.Join(dir, "BaseSystem.dmg"), filepath.Join(dir, "BaseSystem.chunklist")
	name := "macOS " + v.ID + " (" + v.Name + ")"
	checking := T{"التأكد من سلامة " + name, "Checking " + name}
	check := func() error {
		j.step(checking, 0, 0)
		return checkImage(ctx, dmg, list, func(d, t int64) { j.step(checking, d, t) })
	}
	if _, err := os.Stat(dmg); err == nil {
		if err := check(); err == nil {
			return nil
		} else if ctx.Err() != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	j.step(T{"سؤال سيرفر Apple عن " + name, "Asking Apple's server for " + name}, 0, 0)
	info, err := recoveryInfo(ctx, v)
	if err != nil {
		return err
	}
	if err := fetchBig(ctx, info["CU"], info["CT"], list, func(int64, int64) {}); err != nil {
		return err
	}
	b, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	if _, err := readChunklist(b); err != nil {
		return err
	}
	loading := T{"تنزيل " + name + " من Apple", "Downloading " + name + " from Apple"}
	if err := fetchBig(ctx, info["AU"], info["AT"], dmg, func(d, t int64) { j.step(loading, d, t) }); err != nil {
		return err
	}
	return check()
}
