package main

import (
	"strings"
	"testing"
)

func show(s []CodeStep) (o string) {
	for _, x := range s {
		o += x.Title + " | " + x.Detail + "\n"
	}
	return
}

func TestExplain(t *testing.T) {
	m := testMachine()
	m.ThreadMode, m.TapMode = "", "rigid"
	f := sample()
	code, errs, _ := generate(f, m)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	st := explain(code)
	want := `앞면 · 바깥 황삭 | 1번 공구 · 절삭 속도 150m/분 · 앞면에서 60mm까지
센터드릴 | 5번 공구 · 1000회전 · 앞면에서 3mm까지
드릴 10파이 | 6번 공구 · 630회전 · 앞면에서 65mm까지
안쪽 보링 | 7번 공구 · 절삭 속도 120m/분 · 거칠게 깎고 다듬기, 깊이 10mm
바깥 정삭 | 2번 공구 · 절삭 속도 180m/분 · 황삭한 모양을 따라 다듬기
홈 (바이트 폭 3mm) | 3번 공구 · 절삭 속도 80m/분 · 바닥 지름 16.5 · 가장 깊은 위치 Z-25
바깥 나사 M20×1.5 | 4번 공구 · 1270회전 · G92로 8번에 나눠 X18.16까지 · Z-22까지, 피치 1.5
절단 (바이트 폭 3mm) | 8번 공구 · 절삭 속도 80m/분 · Z-63 자리에서 자르기
`
	if g := show(st); g != want {
		t.Fatalf("%s", g)
	}
	ls := strings.Split(code, "\n")
	for i, s := range st {
		if !strings.HasPrefix(ls[s.From], "(") || i > 0 && st[i-1].To != s.From {
			t.Error("줄 범위", s)
		}
	}
	// 손으로 고치면 설명도 따라간다
	if g := show(explain(strings.Replace(code, "X18.16\nX18.16\n", "X18.1\n", 1))); !strings.Contains(g, "7번에 나눠 X18.1까지") {
		t.Error(g)
	}
	m.ThreadMode = "g76"
	f.ID, f.DrillD, f.DrillZ, f.TapOn, f.TapM, f.TapP, f.TapZ = nil, 6.8, 30, true, 8, 1.25, 20
	code, _, _ = generate(f, m)
	if g := show(explain(code)); !strings.Contains(g, "탭 M8×1.25 | 10번 공구 · 310회전 · G84로 깊이 20mm, 피치 1.25") || !strings.Contains(g, "G76으로 X18.16까지 · Z-22까지, 피치 1.5") {
		t.Error(g)
	}
	// 기계에서 가져온 남의 코드
	g := show(explain("%\nO0001(OLD)\nG28U0W0\nT0101(OD)\nG96S120M3\nG0X50.Z2.\nG1Z-30.F0.2\nG28U0W0T0100\nN2\nT0303\nG97S500M3\nG0X22.Z5.\nG92X19.5Z-20.F1.5\nX19.\nX18.5\nG0X100.\nM30\n%"))
	if g != "OD | 1번 공구 · 절삭 속도 120m/분 · 앞면에서 30mm까지\n공구 작업 | 3번 공구 · 500회전 · G92로 3번에 나눠 X18.5까지 · Z-20까지, 피치 1.5\n" {
		t.Error(g)
	}
	if explain("O0001\n\nM30\n") == nil || len(explain("")) != 0 {
		t.Error("빈 코드")
	}
}
