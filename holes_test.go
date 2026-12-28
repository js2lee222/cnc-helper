package main

import (
	"math"
	"strings"
	"testing"
)

func holeForm(h ...CHole) *Form {
	return &Form{Num: 1, Stock: 80, Stick: 70, Face: 1, OD: []Section{{D: 40, Len: 20}, {D: 78, Len: 30}}, DrillOn: true, DrillD: 20, DrillZ: 60, CHoles: h}
}

func TestLayoutHoles(t *testing.T) {
	f := holeForm(CHole{Side: "face", PCD: 30, N: 6, D: 5, Depth: 15}, CHole{Side: "od", Z: 35, N: 4, Start: 45, D: 6.8, Depth: 25, Tap: true, M: 8, Pitch: 1.25, TapZ: 18})
	v := layoutHoles(f)
	for _, g := range v.Groups {
		if !g.Ok || len(g.Errors) > 0 {
			t.Fatal(g)
		}
	}
	a := v.Groups[0].Angles
	if len(a) != 6 || a[1] != 60 || a[5] != 300 || v.Groups[1].Angles[3] != 315 || v.Outer != 78 || v.Front != 40 || v.Bore != 20 || v.Groups[1].R0 != 39 || v.Groups[1].R1 != 14 {
		t.Fatalf("%+v", v)
	}
	face := CHole{Side: "face", PCD: 30, N: 6, D: 5, Depth: 15}
	od := CHole{Side: "od", Z: 35, N: 4, D: 6, Depth: 10}
	mod := func(h CHole, fn func(*CHole)) CHole { fn(&h); return h }
	for _, c := range []struct {
		h    CHole
		want string
	}{
		{mod(face, func(h *CHole) { h.N = 2.5 }), "정수"},
		{mod(face, func(h *CHole) { h.N = 0 }), "정수"},
		{mod(face, func(h *CHole) { h.PCD = 0 }), "PCD"},
		{mod(face, func(h *CHole) { h.PCD = 38 }), "바깥 지름 밖"},
		{mod(face, func(h *CHole) { h.PCD = 34 }), "얇습니다"},
		{mod(face, func(h *CHole) { h.PCD = 22 }), "가운데 구멍과 겹"},
		{mod(face, func(h *CHole) { h.N = 24 }), "홀끼리 겹"},
		{mod(face, func(h *CHole) { h.Gap = 90 }), "한 바퀴"},
		{mod(face, func(h *CHole) { h.Depth = 75 }), "척"},
		{mod(face, func(h *CHole) { h.Depth = 55 }), "끝까지 뚫"},
		{mod(od, func(h *CHole) { h.Z = 21 }), "턱"},
		{mod(od, func(h *CHole) { h.Z = 2 }), "벗어납니다"},
		{mod(od, func(h *CHole) { h.Z = 49 }), "벗어납니다"},
		{mod(od, func(h *CHole) { h.Depth = 30 }), "가운데 구멍까지"},
		{mod(od, func(h *CHole) { h.Depth = 90 }), "깊습니다"},
		{mod(od, func(h *CHole) { h.Tap, h.M, h.Pitch, h.TapZ = true, 8, 1.25, 5 }), "6.75파이"},
		{mod(od, func(h *CHole) { h.D, h.Tap, h.M, h.Pitch, h.TapZ = 6.8, true, 8, 1.25, 8 }), "12.6"},
	} {
		g := layoutHoles(holeForm(c.h)).Groups[0]
		if s := strings.Join(append(g.Errors, g.Notes...), "/"); !strings.Contains(s, c.want) {
			t.Errorf("%q 없음: %q", c.want, s)
		}
	}
	// 앞면 홀과 옆면 홀이 만남
	v = layoutHoles(holeForm(mod(face, func(h *CHole) { h.PCD, h.Depth = 32, 40 }), mod(od, func(h *CHole) { h.Depth = 25 })))
	if !strings.Contains(strings.Join(v.Groups[1].Notes, ""), "만납니다") {
		t.Error(v.Groups[1])
	}
	x := func(a, b [3]float64) seg { return seg{a: a, b: b} }
	if d := segDist(x([3]float64{0, 0, 0}, [3]float64{10, 0, 0}), x([3]float64{5, 3, -5}, [3]float64{5, 3, 5})); math.Abs(d-3) > 1e-9 {
		t.Error(d)
	}
	if d := segDist(x([3]float64{0, 0, 0}, [3]float64{0, 0, 10}), x([3]float64{4, 0, 2}, [3]float64{4, 0, 20})); math.Abs(d-4) > 1e-9 {
		t.Error(d)
	}
}

func TestCHolesBlockCode(t *testing.T) {
	m := testMachine()
	plainCode, _, _ := generate(sample(), m)
	f := sample()
	f.CHoles = []CHole{{Side: "od", Z: 50, N: 4, D: 5, Depth: 5}}
	if code, errs, _ := generate(f, m); len(errs) == 0 || code != "" {
		t.Fatal("홀이 있는데 코드가 나옴", errs)
	}
	f.CSkip = true
	code, errs, notes := generate(f, m)
	mark := "(C-AXIS HOLES NOT INCLUDED)\n"
	if len(errs) > 0 || !strings.Contains(code, mark) || strings.Replace(code, mark, "", 1) != plainCode || !strings.Contains(notes[0], "들어 있지 않습니다") {
		t.Fatal(errs, notes, code)
	}
	if _, _, bad, warn := normalize(code); len(bad)+len(warn) > 0 {
		t.Fatal(bad, warn)
	}
	g := sample()
	if formSig(&f) != formSig(&g) {
		t.Error("홀만 바뀌었는데 2차 경고")
	}
}
