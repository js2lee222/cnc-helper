package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 빌드할 때 -ldflags "-X main.version=1.2.3" 으로 넣는다.
var (
	version   = "0.0.0"
	updateAPI = "https://api.github.com/repos/js2lee222/cnc-helper/releases/latest"
	updateDL  = "https://github.com/js2lee222/cnc-helper/releases/download/"
)

const (
	assetName  = "cnc-helper.exe"
	argRestart = "--after-update" // 바뀐 뒤 다시 켜질 때: 포트가 빌 때까지 기다리고 창은 새로 열지 않음
	argCheck   = "--self-check"   // 실행되는 파일인지 확인만 하고 끝냄
	maxExe     = 100 << 20
)

type Release struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	url     string
	sha     string
}

// newer: a 가 b 보다 새 버전인가 (1.10.0 > 1.9.0)
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var m, k int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			k, _ = strconv.Atoi(y[i])
		}
		if m != k {
			return m > k
		}
	}
	return false
}

func fetch(ctx context.Context, url string) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	q.Header.Set("User-Agent", "cnc-helper")
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("서버 응답 %d", r.StatusCode)
	}
	return r, nil
}

func latestRelease(ctx context.Context) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := fetch(ctx, updateAPI)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var g struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err = json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&g); err != nil {
		return nil, err
	}
	for _, a := range g.Assets {
		sha, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name == assetName && ok && len(sha) == 64 && strings.HasPrefix(a.URL, updateDL) {
			return &Release{strings.TrimPrefix(g.Tag, "v"), g.Body, a.URL, sha}, nil
		}
	}
	return nil, errors.New("새 버전 파일을 찾지 못했습니다")
}

// download: 받은 파일의 지문(SHA-256)이 맞을 때만 남긴다
func download(ctx context.Context, rel *Release, path string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	r, err := fetch(ctx, rel.url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, maxExe))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != rel.sha {
		err = errors.New("받은 파일이 온전하지 않습니다")
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func runs(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, path, argCheck).Run(); err != nil {
		return fmt.Errorf("받은 파일이 실행되지 않습니다. 백신이 막았을 수 있습니다 (%v)", err)
	}
	return nil
}

// exePaths: 지금 파일, 이전 버전 보관 파일, 임시 파일
func exePaths() (cur, old, tmp string, err error) {
	cur, err = os.Executable()
	base := strings.TrimSuffix(cur, filepath.Ext(cur))
	return cur, base + ".old.exe", base + ".new.exe", err
}

// swap: next 를 cur 자리에 넣고 지금 것은 old 로 남긴다. 실패하면 원래대로 되돌린다.
// 윈도우에서도 실행 중인 EXE의 이름은 바꿀 수 있다.
func swap(cur, old, next string) error {
	side := cur + ".tmp"
	os.Remove(side)
	if err := os.Rename(cur, side); err != nil {
		return err
	}
	if err := os.Rename(next, cur); err != nil {
		return errors.Join(err, os.Rename(side, cur))
	}
	os.Remove(old)
	return os.Rename(side, old)
}

// lockForUpdate: 통신 중이면 거절하고, 바꾸는 동안 새 통신을 막는다
func (a *App) lockForUpdate() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updating {
		return errors.New("이미 업데이트 중입니다")
	}
	for _, j := range a.jobs {
		if j.active() {
			return errors.New("기계와 통신 중입니다. 끝난 뒤에 해 주세요")
		}
	}
	a.updating = true
	return nil
}
func (a *App) unlockUpdate() {
	a.mu.Lock()
	a.updating = false
	a.mu.Unlock()
}

func (a *App) restart(cur string) error {
	c := exec.Command(cur, argRestart)
	c.Dir = filepath.Dir(cur)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { time.Sleep(500 * time.Millisecond); close(a.quit) }()
	return nil
}

func (a *App) replaceWith(cur, old, next string) error {
	if err := runs(next); err != nil {
		return err
	}
	if err := swap(cur, old, next); err != nil {
		return fmt.Errorf("파일을 바꾸지 못했습니다. 프로그램 폴더에 쓸 수 있는지 확인하세요 (%v)", err)
	}
	if err := a.restart(cur); err != nil {
		return fmt.Errorf("바꾸었지만 다시 켜지 못했습니다. 프로그램을 껐다 켜 주세요 (%v)", err)
	}
	return nil
}

func (a *App) updateInfo(w http.ResponseWriter, r *http.Request) {
	_, old, _, _ := exePaths()
	_, e := os.Stat(old)
	out := map[string]any{"version": version, "canRollback": e == nil}
	a.mu.Lock()
	rel, at := a.latest, a.latestAt
	a.mu.Unlock()
	if r.URL.Query().Get("now") != "" || time.Since(at) > time.Hour {
		got, err := latestRelease(r.Context())
		if err != nil {
			out["error"] = "새 버전을 확인하지 못했습니다. 인터넷 연결을 확인하세요"
		} else {
			rel = got
			a.mu.Lock()
			a.latest, a.latestAt = got, time.Now()
			a.mu.Unlock()
		}
	}
	if rel != nil && newer(rel.Version, version) {
		out["new"] = rel
	}
	reply(w, out)
}

func (a *App) update(w http.ResponseWriter, r *http.Request) {
	if err := a.lockForUpdate(); err != nil {
		fail(w, 409, err.Error())
		return
	}
	err := func() error {
		rel, err := latestRelease(r.Context())
		if err != nil {
			return fmt.Errorf("새 버전을 확인하지 못했습니다 (%v)", err)
		}
		if !newer(rel.Version, version) {
			return errors.New("이미 최신 버전입니다")
		}
		cur, old, tmp, err := exePaths()
		if err != nil {
			return err
		}
		if err = download(r.Context(), rel, tmp); err != nil {
			return fmt.Errorf("새 버전을 받지 못했습니다. 쓰던 버전은 그대로입니다 (%v)", err)
		}
		return a.replaceWith(cur, old, tmp)
	}()
	if err != nil {
		a.unlockUpdate()
		fail(w, 500, err.Error())
		return
	}
	reply(w, "ok")
}

func (a *App) rollback(w http.ResponseWriter, r *http.Request) {
	if err := a.lockForUpdate(); err != nil {
		fail(w, 409, err.Error())
		return
	}
	cur, old, tmp, err := exePaths()
	if err == nil {
		if err = os.Rename(old, tmp); err != nil {
			err = errors.New("보관된 이전 버전이 없습니다")
		} else if err = a.replaceWith(cur, old, tmp); err != nil {
			os.Rename(tmp, old)
		}
	}
	if err != nil {
		a.unlockUpdate()
		fail(w, 500, err.Error())
		return
	}
	reply(w, "ok")
}
