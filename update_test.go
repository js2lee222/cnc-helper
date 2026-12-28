package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.10.0", "1.9.9", true}, {"1.0.0", "1.0.0", false}, {"1.0.0", "1.0.1", false}, {"2.0", "1.9.9", true}, {"", "1.0.0", false}} {
		if newer(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
}

func TestDownload(t *testing.T) {
	body := []byte("new exe")
	h := sha256.Sum256(body)
	digest, link := hex.EncodeToString(h[:]), "/dl/v2.0.0/cnc-helper.exe"
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			fmt.Fprintf(w, `{"tag_name":"v2.0.0","body":"n","assets":[{"name":"cnc-helper.exe","browser_download_url":"%s","digest":"sha256:%s"}]}`, s.URL+link, digest)
			return
		}
		w.Write(body)
	}))
	defer s.Close()
	a0, d0 := updateAPI, updateDL
	defer func() { updateAPI, updateDL = a0, d0 }()
	updateAPI, updateDL = s.URL+"/latest", s.URL+"/dl/"
	ctx, p := context.Background(), filepath.Join(t.TempDir(), "x.exe")
	rel, err := latestRelease(ctx)
	if err != nil || rel.Version != "2.0.0" {
		t.Fatal(rel, err)
	}
	if err = download(ctx, rel, p); err != nil {
		t.Fatal(err)
	}
	rel.sha = digest[1:] + "0"
	if download(ctx, rel, p) == nil {
		t.Error("깨진 파일 통과")
	}
	if _, err = os.Stat(p); err == nil {
		t.Error("깨진 파일이 남음")
	}
	link = "/other/x"
	if _, err = latestRelease(ctx); err == nil {
		t.Error("다른 곳의 파일 주소 통과")
	}
}

func TestSwap(t *testing.T) {
	d := t.TempDir()
	cur, old, next := filepath.Join(d, "a.exe"), filepath.Join(d, "a.old.exe"), filepath.Join(d, "a.new.exe")
	os.WriteFile(cur, []byte("1"), 0o755)
	if swap(cur, old, next) == nil {
		t.Fatal("없는 파일로 바꿈")
	}
	if b, _ := os.ReadFile(cur); string(b) != "1" {
		t.Fatal("실패했는데 원래 파일이 사라짐")
	}
	os.WriteFile(next, []byte("2"), 0o755)
	if err := swap(cur, old, next); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(cur)
	o, _ := os.ReadFile(old)
	if string(b)+string(o) != "21" {
		t.Fatal(string(b), string(o))
	}
}
