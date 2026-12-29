package main

import (
	"os"
	"strings"
	"testing"
)

func testMachine() Machine {
	d, _ := os.MkdirTemp("", "cnc")
	defer os.RemoveAll(d)
	a, err := newApp(d)
	if err != nil {
		panic(err)
	}
	a.cfg.Machines[0].ThreadMode = "g76"
	return a.cfg.Machines[0]
}
func sample() Form {
	return Form{Title: "부시 A-1", Num: 1234, Material: "SM45C", Stock: 50, Stick: 80, Face: 1, Max: 2000, Vr: 150, Fr: .2, Ap: 1.5, Vf: 180, Ff: .1,
		OD:      []Section{{D: 20, Len: 25, CType: "C", C: 1}, {D: 30, Len: 20, CType: "R", C: 2, Ri: 1}, {D: 45, Len: 15, CType: "C", C: 0.5}},
		DrillOn: true, DrillD: 10, DrillZ: 65, ID: []Section{{D: 14, Len: 10, CType: "C", C: 0.5}},
		Grooves: []Groove{{Z: 21, W: 4, D: 16.5}}, Threads: []Thread{{Sec: 1, Pitch: 1.5, Len: 22}}, Cutoff: true}
}

func TestGenerate(t *testing.T) {
	code, errs, _ := generate(sample(), testMachine())
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	t.Log("\n" + code)
	_, num, bad, warn := normalize(code)
	if num != 1234 || len(bad) > 0 || len(warn) > 0 {
		t.Fatal(num, bad, warn)
	}
	want := `N100 G00 X18.
G01 Z0. F0.1
G01 X20. Z-1.
G01 Z-25.
G01 X26.
G03 X30. Z-27. R2.
G01 Z-44.
G02 X32. Z-45. R1.
G01 X44.
G01 X45. Z-45.5
G01 Z-60.
N110 G01 X51.`
	if !strings.Contains(code, want) {
		t.Fatal("외경 윤곽이 다름")
	}
	for _, s := range []string{"N200 G00 X15.\nG01 Z0. F0.1\nG01 X14. Z-0.5\nG01 Z-10.\nN210 G01 X9.5", "G76 P010060 Q50 R0.03", "G76 X18.16 Z-22. P920 Q250 F1.5", "Z-63.\nG01 X9. F0.05", "G00 Z-24.\nX32.\nG01 X16.5"} {
		if !strings.Contains(code, s) {
			t.Fatal("없음: " + s)
		}
	}
}

func TestReject(t *testing.T) {
	for name, f := range map[string]func(*Form){
		"척 충돌":   func(f *Form) { f.Stick = 65 },
		"소재보다 큼": func(f *Form) { f.Stock = 40 },
		"역단":     func(f *Form) { f.OD[1].D = 15 },
		"나사 여유":  func(f *Form) { f.Threads[0].Len = 25 },
		"관통":     func(f *Form) { f.Grooves[0].D = 9 },
		"보링 깊이":  func(f *Form) { f.ID[0].Len = 70 },
		"좁은 홈":   func(f *Form) { f.Grooves[0].W = 2 },
		"회전수":    func(f *Form) { f.Max = 5000 },
		"물림 없음":  func(f *Form) { f.Bar = 81 },
		"빈 칸":    func(f *Form) { f.OD[2].Len = 0 },
	} {
		s := sample()
		f(&s)
		if _, errs, _ := generate(s, testMachine()); len(errs) == 0 {
			t.Error("막지 못함: " + name)
		}
	}
}

func TestNormalize(t *testing.T) {
	_, _, bad, warn := normalize("o1; g0 x50 z2.;g71 p100 q110 u0.4 w0.1;m30")
	if len(bad) != 0 || len(warn) != 1 {
		t.Fatal(bad, warn)
	}
	if _, _, bad, _ = normalize("O1(부시)\nM30"); len(bad) == 0 {
		t.Fatal("한글 통과")
	}
	if p := splitPrograms("%\nO0001\nM30\n:0002\nM99\n%"); len(p) != 2 || !strings.HasPrefix(p[1], "%\nO0002") {
		t.Fatal(p)
	}
}

func TestIDThread(t *testing.T) {
	mk := func() Form {
		f := sample()
		f.Threads, f.Grooves = nil, nil
		f.OD = []Section{{D: 45, Len: 60}}
		f.DrillD = 16
		f.ID = []Section{{D: 24, Len: 5}, {D: 18.5, Len: 25, CType: "C", C: 1}}
		f.IDThreads = []IDThread{{Sec: 2, M: 20, Pitch: 1.5, Len: 20}}
		return f
	}
	m := testMachine()
	code, errs, _ := generate(mk(), m)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	i := strings.Index(code, "(ID THREAD")
	want := "T0909\nG97 S1010 M03\nG00 Z5.\nX17.5 M08\nZ0.\nG76 P011060 Q50 R0.03\nG76 X20. Z-25. P812 Q250 F1.5\nG00 Z5."
	if i < 0 || !strings.Contains(code[i:], want) {
		t.Fatal(code)
	}
	if _, _, bad, warn := normalize(code); len(bad)+len(warn) > 0 {
		t.Fatal(bad, warn)
	}
	for name, f := range map[string]func(*Form){
		"하혈 작음": func(f *Form) { f.ID[1].D = 18 },
		"하혈 큼":  func(f *Form) { f.ID[1].D = 19 },
		"끝 여유":  func(f *Form) { f.IDThreads[0].Len = 24 },
		"앞 칸":   func(f *Form) { f.ID[0].D = 19.5; f.ID[1].CType = "" },
		"살 없음":  func(f *Form) { f.OD[0].D = 24.5 },
		"없는 칸":  func(f *Form) { f.IDThreads[0].Sec = 3 },
		"바깥 앞칸": func(f *Form) {
			f.OD = []Section{{D: 29, Len: 10}, {D: 30, Len: 50}}
			f.Threads = []Thread{{Sec: 2, Pitch: 1.5, Len: 20}}
		},
	} {
		x := mk()
		f(&x)
		if _, errs, _ := generate(x, m); len(errs) == 0 {
			t.Error("막지 못함: " + name)
		} else {
			t.Log(name, errs)
		}
	}
	m.Tools["idthread"] = Tool{0, "M03"}
	if _, errs, _ := generate(mk(), m); len(errs) == 0 {
		t.Error("공구 번호 없이 통과")
	}
}

func TestTap(t *testing.T) {
	mk := func() Form {
		f := sample()
		f.Threads, f.Grooves, f.ID = nil, nil, nil
		f.DrillD, f.DrillZ = 6.8, 30
		f.TapOn, f.TapM, f.TapP, f.TapZ = true, 8, 1.25, 20
		return f
	}
	m := testMachine()
	if _, errs, _ := generate(mk(), m); len(errs) == 0 {
		t.Fatal("탭 방식 없이 통과")
	}
	for mode, want := range map[string]string{
		"rigid": "T1010\nM05\nG00 X0. Z5. M08\nM29 S310\nG84 Z-20. F1.25\nG80\nG00 Z5.\nM09",
		"float": "T1010\nG97 S310 M03\nG00 X0. Z5. M08\nG84 Z-20. F1.25\nG80\nG00 Z5.\nM09",
	} {
		m.TapMode = mode
		code, errs, _ := generate(mk(), m)
		if len(errs) > 0 || !strings.Contains(code, want) {
			t.Fatal(mode, errs, code)
		}
		if _, _, bad, warn := normalize(code); len(bad)+len(warn) > 0 {
			t.Fatal(bad, warn)
		}
	}
	for name, f := range map[string]func(*Form){
		"드릴 작음":   func(f *Form) { f.DrillD = 6 },
		"드릴 큼":    func(f *Form) { f.DrillD = 7.5 },
		"바닥 닿음":   func(f *Form) { f.DrillZ = 24 },
		"드릴 없음":   func(f *Form) { f.DrillOn = false },
		"빈 칸":     func(f *Form) { f.TapP = 0 },
		"보링 좁음":   func(f *Form) { f.ID = []Section{{D: 7.5, Len: 5}} },
		"보링 더 깊음": func(f *Form) { f.ID = []Section{{D: 12, Len: 22}} },
		"살 없음":    func(f *Form) { f.OD[0] = Section{D: 8.5, Len: 25} },
	} {
		x := mk()
		f(&x)
		if _, errs, _ := generate(x, m); len(errs) == 0 {
			t.Error("막지 못함: " + name)
		}
	}
}

func TestOp2(t *testing.T) {
	a := sample() // 60 길이, 관통 10파이, 절단
	a.OD[2].Len = 16
	mk := func() Form {
		f := Form{Title: "B", Num: 1235, Material: "SM45C", Max: 2000, Vr: 150, Fr: .2, Ap: 1.5, Vf: 180, Ff: .1,
			Bar: 61, FinLen: 60, Grip: 40, HoleReady: true, OD: []Section{{D: 45, Len: 10, CType: "C", C: 1}}, ID: []Section{{D: 16, Len: 8}}}
		x := a
		x.OD = append([]Section{}, a.OD...)
		x.ID = append([]Section{}, a.ID...)
		f.op1 = &x
		return f
	}
	m := testMachine()
	code, errs, notes := generate(mk(), m)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	t.Log(strings.Join(notes, "\n"))
	for _, s := range []string{"(STOCK D50. L61. OUT 20.)", "(OP2 AFTER O1234. LENGTH 60. GRIP 40.)", "(ID BORING)"} {
		if !strings.Contains(code, s) {
			t.Fatal("없음 "+s, code)
		}
	}
	if strings.Contains(code, "DRILL") || strings.Contains(code, "CUT OFF") {
		t.Fatal("2차에 드릴/절단이 있음")
	}
	if _, _, bad, warn := normalize(code); len(bad)+len(warn) > 0 {
		t.Fatal(bad, warn)
	}
	if d, l := gripOf(&a, 40); d != 30 || l != 15 {
		t.Fatal(d, l)
	}
	for name, f := range map[string]func(*Form){
		"번호 같음":    func(f *Form) { f.Num = 1234 },
		"길이 짧음":    func(f *Form) { f.Bar = 59 },
		"척 충돌":     func(f *Form) { f.Grip = 46 },
		"다 물림":     func(f *Form) { f.Grip = 60 },
		"관통 아님":    func(f *Form) { f.op1.DrillZ = 50 },
		"1차 외경 뚫음": func(f *Form) { f.Grip = 5; f.OD[0].Len = 45; f.ID[0] = Section{D: 29.5, Len: 30} },
		"빈 칸":      func(f *Form) { f.FinLen = 0 },
	} {
		x := mk()
		f(&x)
		if _, errs, _ := generate(x, m); len(errs) == 0 {
			t.Error("막지 못함: " + name)
		} else {
			t.Log(name, errs)
		}
	}
	b := a
	b.Num, b.Vr = 9, 99
	if formSig(&a) != formSig(&b) {
		t.Error("번호·속도만 바뀌었는데 경고")
	}
	b.Stock = 55
	if formSig(&a) == formSig(&b) {
		t.Error("모양이 바뀌었는데 못 알아챔")
	}
}

func TestG92(t *testing.T) {
	m := testMachine()
	m.ThreadMode = ""
	f := sample()
	code, errs, _ := generate(f, m)
	if len(errs) > 0 || strings.Contains(code, "G76") {
		t.Fatal(errs, code)
	}
	want := "G00 X54. Z5. M08\nX24.\nG92 X19.5 Z-22. F1.5\nX19.1\nX18.8\nX18.6\nX18.4\nX18.25\nX18.16\nX18.16\nG00 X54."
	if !strings.Contains(code, want) {
		t.Fatal(code)
	}
	// 안쪽
	f.Threads, f.Grooves = nil, nil
	f.OD, f.DrillD = []Section{{D: 45, Len: 60}}, 16
	f.ID = []Section{{D: 24, Len: 5}, {D: 18.5, Len: 25}}
	f.IDThreads = []IDThread{{Sec: 2, M: 20, Pitch: 1.5, Len: 20}}
	code, errs, notes := generate(f, m)
	want = "X17.5 M08\nZ0.\nG92 X19. Z-25. F1.5\nX19.4\nX19.7\nX19.9\nX20.\nX20.\nG00 Z5."
	if len(errs) > 0 || !strings.Contains(code, want) || !strings.Contains(strings.Join(notes, ""), "홈이 없습니다") {
		t.Fatal(errs, notes, code)
	}
	if _, _, bad, warn := normalize(code); len(bad)+len(warn) > 0 {
		t.Fatal(bad, warn)
	}
	// 모든 피치: 방향이 일정하고, 최종 치수가 맞고, 스스로의 검사를 통과
	for _, p := range []float64{0.35, 0.5, 0.7, 0.75, 0.8, 1, 1.25, 1.5, 1.75, 2, 2.5, 3, 3.5, 4, 5, 6} {
		d := 12 * p
		for _, e := range [][2]float64{{d, outerRoot(d, p)}, {d - p, d}} {
			xs := autoCuts(e[0], e[1], p)
			if s := checkCuts(xs, e[0], e[1], p, "x"); s != "" || xs[len(xs)-1] != r3(e[1]) || len(xs) > 22 {
				t.Error(p, e, xs, s)
			}
			if e[0] > e[1] {
				t.Log(p, len(xs), xs)
			}
		}
	}
	// 고친 절입표
	f = sample()
	f.Threads[0].Cuts = []float64{19.2, 18.6, 18.2, 18.05}
	if code, errs, _ = generate(f, m); len(errs) > 0 || !strings.Contains(code, "G92 X19.2 Z-22. F1.5\nX18.6\nX18.2\nX18.05\nG00 X54.") {
		t.Fatal(errs, code)
	}
	for _, c := range [][]float64{{20.5, 18.16}, {19.5, 19.6, 18.16}, {18.16}, {19.2, 18.9}, {19, 18, 17}, {0}} {
		f.Threads[0].Cuts = c
		if _, errs, _ = generate(f, m); len(errs) == 0 {
			t.Error("막지 못함", c)
		}
	}
	g := sample()
	if s := formSig(&g); s != formSig(&f) {
		t.Error("절입만 바뀌었는데 2차 경고")
	}
}

func TestEasyIsUIOnly(t *testing.T) {
	m := testMachine()
	f := sample()
	a, _, _ := generate(f, m)
	sig := formSig(&f)
	f.Easy = []byte(`{"sh":"bar","v":{"d1":"20"}}`)
	b, errs, _ := generate(f, m)
	if a != b || len(errs) > 0 || formSig(&f) != sig {
		t.Fatal("쉬운 만들기 값이 코드나 지문에 영향을 줌")
	}
}
