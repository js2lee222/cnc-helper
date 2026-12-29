package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

// 설정을 확인하지 않은 기계로는 보내지 않는다
func TestSendNeedsCheckedMachine(t *testing.T) {
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	send := func() string {
		r := httptest.NewRequest("POST", "http://localhost/api/send", strings.NewReader(`{"machine":0,"code":"O7999\nM30"}`))
		r.RemoteAddr = "127.0.0.1:1"
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w.Body.String()
	}
	a.cfg.Machines[0].Port = "NO-SUCH-PORT"
	if s := send(); !strings.Contains(s, "확인하지 않아") {
		t.Fatal(s)
	}
	a.cfg.Machines[0].Checked = true
	if s := send(); strings.Contains(s, "error") {
		t.Fatal(s)
	}
	a.cfg.Machines[1].Port = "SIM"
}

func TestCompareSaved(t *testing.T) {
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := Program{Title: "부시", Num: 1234, Code: "O1234(A)\nG00 X50. Z2.\nM30\n", Source: "pc"}
	a.store(&p)
	if s := a.compareSaved(1234, "%\nO1234\nG00X50.Z2.\nM30\n%\n"); !strings.Contains(s, "똑같습니다") {
		t.Fatal(s)
	}
	if s := a.compareSaved(1234, "%\nO1234\nG00X5.Z2.\nM30\n%\n"); !strings.Contains(s, "G00X50.Z2.") || !strings.Contains(s, "다릅니다") {
		t.Fatal(s)
	}
	if s := a.compareSaved(1234, "%\nO1234\nG00X50.Z2.\n%\n"); !strings.Contains(s, "다릅니다") {
		t.Fatal(s)
	}
	if s := a.compareSaved(99, "O0099\nM30"); s != "" {
		t.Fatal(s)
	}
}

func TestKeepReceived(t *testing.T) {
	a, err := newApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.store(&Program{Title: "부시", Num: 1234, Code: "O1234(A)\nG00 X50. Z2.\nM30\n", Source: "pc"})
	count := func() int { fs, _ := filepath.Glob(filepath.Join(a.dir, "programs", "*.json")); return len(fs) }
	if s, _ := a.keepReceived("1호기", 0, []string{"%\nO1234\nG00X50.Z2.\nM30\n%\n"}); count() != 1 || !strings.Contains(s, "똑같습니다") {
		t.Fatal(count(), s)
	}
	if s, _ := a.keepReceived("1호기", 0, []string{"%\nO1234\nG00X5.Z2.\nM30\n%\n", "%\nO0099\nM30\n%\n"}); count() != 3 || !strings.Contains(s, "다릅니다") {
		t.Fatal(count(), s)
	}
}
