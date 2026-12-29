package main

import (
	"math"
	"math/rand"
	"regexp"
	"strings"
	"testing"
)

func TestRapidMovesClearStock(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	pick := func(a, b float64) float64 { return math.Round((a+r.Float64()*(b-a))*2) / 2 }
	kinds := map[string]int{}
	ok, seen := 0, map[string]int{}
	for n := 0; n < 4000; n++ {
		m := testMachine()
		if n%2 == 0 {
			m.ThreadMode = "g76"
		}
		f := sample()
		f.Stock, f.Face = 70, pick(0, 6)
		f.OD, f.ID, f.IDThreads, f.Threads, f.Grooves = nil, nil, nil, nil, nil
		d := pick(36, 44)
		for i := 0; i <= r.Intn(3); i++ {
			s := Section{D: d, Len: pick(12, 25)}
			if r.Intn(2) == 0 {
				s.CType, s.C = "C", 1
			}
			f.OD = append(f.OD, s)
			d += pick(3, 9)
		}
		L := total(f.OD)
		f.Cutoff = r.Intn(2) == 0
		f.Stick = L + 12
		f.DrillOn = r.Intn(3) > 0
		f.TapOn = false
		if f.DrillOn {
			f.DrillD, f.DrillZ = pick(8, 18), pick(L/2, L+15)
			if r.Intn(2) == 0 {
				f.ID = []Section{{D: 28.5, Len: pick(8, 12), CType: "C", C: 1}, {D: 22, Len: pick(5, 9)}}
				if r.Intn(2) == 0 {
					f.IDThreads = []IDThread{{Sec: 1, M: 30, Pitch: 1.5, Len: f.ID[0].Len - 2}}
				}
			}
		}
		if r.Intn(2) == 0 {
			k := r.Intn(len(f.OD))
			f.Grooves = []Groove{{Z: total(f.OD[:k+1]) - 4, W: 4, D: f.OD[k].D - 5}}
			f.Threads = []Thread{{Sec: k + 1, Pitch: 1.5, Len: f.OD[k].Len - 3}}
		}
		code, errs, _ := generate(f, m)
		if len(errs) > 0 {
			seen[errs[0]]++
			continue
		}
		ok++
		for _, b := range simulate(code, &f, m) {
			k := regexp.MustCompile(`[-\d.]+`).ReplaceAllString(b, "#")
			if kinds[k]++; kinds[k] == 1 {
				t.Errorf("앞면 %g 드릴 %g×%g 길이 %g: %s", f.Face, f.DrillD, f.DrillZ, L, b)
			}
		}
	}
	// 2차: 1차에서 끝까지 뚫은 구멍을 그대로 쓰고 뒤집어서 깎기
	for n := 0; n < 1000; n++ {
		m := testMachine()
		a := sample()
		a.Stock, a.OD, a.Grooves, a.Threads, a.Cutoff = 70, []Section{{D: 60, Len: 30}}, nil, nil, false
		a.DrillD, a.DrillZ, a.ID = 26, 60, []Section{{D: 28.5, Len: 48}}
		f := sample()
		f.op1, f.Num, f.FinLen, f.HoleReady, f.Cutoff = &a, 1235, 45, true, false
		f.Bar, f.Grip = 45+r3(r.Float64()*10), 20
		f.OD, f.Grooves, f.Threads = []Section{{D: 42, Len: pick(8, 18), CType: "C", C: 1}}, nil, nil
		f.ID = []Section{{D: 28.5, Len: 1.4, CType: "C", C: .9}}
		code, errs, _ := generate(f, m)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		if deriveOp2(&f); true {
			for _, b := range simulate(code, &f, m) {
				t.Fatalf("2차 앞면 %g: %s", f.Face, b)
			}
		}
	}
	if ok < 1000 {
		t.Fatal("시험한 코드가 너무 적음", ok, seen)
	}
	t.Log("시험한 코드", ok, kinds)
}

func TestOldFacingBlocked(t *testing.T) {
	old := "O1002\nG00 X69. Z0.2\nG01 X-1.6 F0.15\nG00 Z2.2\nG00 X69. Z0.\nG01 X-1.6 F0.15\nG00 Z2.\nM30"
	if _, _, bad, _ := normalize(old); len(bad) != 1 || !strings.Contains(bad[0], "급이송") {
		t.Fatal("예전 코드를 막지 못함", bad)
	}
	for _, face := range []float64{0, 1, 1.2, 4} {
		f := sample()
		f.Face = face
		code, _, _ := generate(f, testMachine())
		if _, _, bad, _ := normalize(code); len(bad) > 0 {
			t.Fatal(face, bad)
		}
	}
	one := "O1002\nG00 X69. Z0.\nG01 X-1.6 F0.15\nG00 Z2.\nG00 X69. Z2.\nM30"
	if _, _, bad, _ := normalize(one); len(bad) > 0 {
		t.Fatal("앞면 한 번 깎는 코드까지 막음", bad)
	}
}

// 일부러 망가뜨린 코드를 안전 확인이 잡아내는가
func TestSimCatchesMistakes(t *testing.T) {
	m := testMachine()
	f := sample()
	f.Face = 2
	good, errs, _ := generate(f, m)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, c := range []struct{ name, old, new, want string }{
		{"앞면 급이송", "G00 X54.\nZ0.\n", "G00 X54. Z0.\n", "급이송이 소재"},
		{"X 빼지 않고 Z", "G00 X54.\nZ0.\n", "Z0.\n", "급이송이 소재"},
		{"치수 틀림", "G01 X45. Z-45.5", "G01 X44. Z-45.5", "치수와 다릅니다"},
		{"소수점 자리 틀림", "G01 Z-60.\n", "G01 Z-600.\n", "척에 너무"},
		{"모양이 되돌아감", "G01 X44.\n", "G01 X24.\n", "한쪽 방향"},
		{"보링이 바닥에 닿음", "G01 Z-10.\n", "G01 Z-64.\n", "구멍 바닥"},
		{"홈에서 덜 빠짐", "G04 U0.2\nG00 X32.\n", "G04 U0.2\nG00 X17.\n", "급이송이 소재"},
		{"절단 덜 됨", "G01 X9. F0.05", "G01 X20. F0.05", "끝까지 잘리지"},
		{"N 줄 없음", "N110 ", "N111 ", "N 줄이 없습니다"},
	} {
		if !strings.Contains(good, c.old) {
			t.Errorf("%s: 바꿀 줄이 없음 %q\n%s", c.name, c.old, good)
			continue
		}
		b := strings.Join(simulate(strings.Replace(good, c.old, c.new, 1), &f, m), " / ")
		if !strings.Contains(b, c.want) {
			t.Errorf("%s: 잡지 못함 %q", c.name, b)
		}
	}
}

// 테이퍼·R·구석 R 이 섞여도 멀쩡한 코드를 막지 않고, 이상한 숫자가 코드에 나오지 않는가
func TestSimAcceptsGoodShapes(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	ok := 0
	for n := 0; n < 3000; n++ {
		f := sample()
		f.Stock, f.Stick, f.Face, f.Grooves, f.Threads, f.Cutoff = 90, 100, r3(r.Float64()*4), nil, nil, false
		f.OD = nil
		d := 20 + r3(r.Float64()*10)
		for i := 0; i < 1+r.Intn(4); i++ {
			s := Section{D: d, Len: 6 + r3(r.Float64()*14)}
			switch r.Intn(5) {
			case 0:
				s.CType, s.C = "C", 1.5
			case 1:
				s.CType, s.C = "R", 2.5
			case 2:
				s.Ri = 2
			case 3:
				s.D2 = d + 6
			}
			d = math.Max(s.D, s.end()) + 2*s.Ri + 6 + r3(r.Float64()*4)
			f.OD = append(f.OD, s)
		}
		f.DrillD, f.DrillZ = 12, 60
		f.ID = []Section{{D: 16, Len: 8 + r3(r.Float64()*10), D2: 14}, {D: 13, Len: 8, CType: "R", C: .5}}
		code, errs, _ := generate(f, testMachine())
		if strings.Contains(code, "NaN") || strings.Contains(code, "Inf") {
			t.Fatal(code)
		}
		if len(errs) > 0 {
			if strings.Contains(strings.Join(errs, ""), "안전 확인") {
				t.Fatalf("%+v\n%v", f.OD, errs)
			}
			continue
		}
		ok++
	}
	if ok < 2000 {
		t.Fatal(ok)
	}
}
