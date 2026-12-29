package main

import (
	"fmt"
	"math"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// 만든 코드를 한 줄씩 따라가며 급이송이 남은 소재를 지나가는지 본다.
// 급이송은 두 축이 따로 움직일 수 있으므로 시작점과 끝점이 만드는 네모 전체를 본다.
var (
	reAxis = regexp.MustCompile(`([XZ])(-?[\d.]+)`)
	reG    = regexp.MustCompile(`G0?([0-9]+)`)
)

const simStep = 0.1

type sim struct {
	out, in []float64 // 깊이 i*simStep 칸의 남은 바깥/안쪽 지름
	top     float64   // 칸 0 의 Z
}

func (s *sim) idx(z float64) int { return int(math.Round((s.top - z) / simStep)) }
func (s *sim) hit(x1, z1, x2, z2, w float64) bool {
	const e = 0.02
	lo, hi := math.Min(x1, x2)+e, math.Max(x1, x2)-e
	if hi < lo {
		lo, hi = (lo+hi)/2, (lo+hi)/2
	}
	for i := max(0, s.idx(math.Max(z1, z2)+w)); i < len(s.out) && i < s.idx(math.Min(z1, z2)); i++ {
		if s.out[i] > s.in[i]+e && lo < s.out[i]-e && hi > s.in[i]+e {
			return true
		}
	}
	return false
}

func simulate(code string, f Form, m Machine) (bad []string) {
	s := &sim{top: f.Face}
	depth := math.Max(f.Stick, math.Max(f.DrillZ, total(f.ID))) + f.Face + 30
	for i := 0; i < int(depth/simStep); i++ {
		s.out, s.in = append(s.out, f.Stock), append(s.in, 0)
		if f.op1 != nil {
			d := f.FinLen - (s.top-(float64(i)+.5)*simStep)*-1
			if d < 0 {
				d = 0
			}
			s.in[i] = innerAt(f.op1, d)
		}
	}
	x, z, g, sect := 400.0, 400.0, 0, ""
	width := 0.0
	skip := false
	for ln, l := range strings.Split(code, "\n") {
		if strings.HasPrefix(l, "(") {
			sect, width = l, 0
			if strings.HasPrefix(l, "(GROOVE") {
				width = m.GrooveW
			}
			if strings.HasPrefix(l, "(CUT OFF") {
				width = m.CutW
			}
			continue
		}
		if strings.HasPrefix(l, "N100") || strings.HasPrefix(l, "N200") {
			skip = true
		}
		if skip {
			if strings.HasPrefix(l, "N110") || strings.HasPrefix(l, "N210") {
				skip = false
			}
			continue
		}
		if strings.HasPrefix(l, "G28") {
			if strings.Contains(l, "U") {
				if s.hit(x, z, 400, z, width) {
					bad = append(bad, fmt.Sprintf("%d %s %s: 원점 복귀가 소재를 지남", ln+1, sect, l))
				}
				x = 400
			} else {
				z = 400
			}
			continue
		}
		switch {
		case strings.HasPrefix(l, "G71 P"), strings.HasPrefix(l, "G70 P"):
			for i := range s.out {
				d := -(s.top - (float64(i)+.5)*simStep)
				if strings.Contains(l, "P100") {
					if d < 0 {
						s.out[i] = 0
					} else if _, lo := odRange(f.OD, d, d+simStep); !math.IsInf(lo, 1) {
						s.out[i] = math.Min(s.out[i], lo)
					}
				} else if h, _ := odRange(f.ID, d, d+simStep); d >= 0 && h > 0 {
					s.in[i] = math.Max(s.in[i], h)
				}
			}
			continue
		case strings.HasPrefix(l, "G74 Z"):
			for i := range s.in {
				if d := -(s.top - (float64(i)+.5)*simStep); d < f.DrillZ {
					s.in[i] = math.Max(s.in[i], math.Min(f.DrillD, (f.DrillZ-d)/0.3))
				}
			}
			continue
		}
		if gm := reG.FindStringSubmatch(l); gm != nil {
			if v, _ := strconv.Atoi(gm[1]); v <= 3 || v == 92 || v == 76 || v == 84 {
				g = v
			}
		}
		ax := reAxis.FindAllStringSubmatch(l, -1)
		if len(ax) == 0 || strings.HasPrefix(l, "G04") || strings.HasPrefix(l, "G50") {
			continue
		}
		nx, nz := x, z
		for _, a := range ax {
			v, _ := strconv.ParseFloat(a[2], 64)
			if a[1] == "X" {
				nx = v
			} else {
				nz = v
			}
		}
		switch g {
		case 0:
			if s.hit(x, z, nx, nz, width) {
				bad = append(bad, fmt.Sprintf("%d줄 %s [%s]: X%g Z%g → X%g Z%g 급이송이 소재를 지남", ln+1, sect, l, x, z, nx, nz))
			}
			x, z = nx, nz
		case 1:
			for i := range s.out {
				zi := s.top - (float64(i)+.5)*simStep
				if strings.HasPrefix(sect, "(FACE") && zi > nz {
					s.out[i] = 0
				}
				if width > 0 && zi > nz && zi < nz+width {
					s.out[i] = math.Min(s.out[i], math.Max(0, nx))
				}
			}
			if strings.HasPrefix(sect, "(CUT OFF") {
				i := s.idx(-total(f.OD) - 0.5)
				if s.out[i] > s.in[i]+.1 {
					bad = append(bad, fmt.Sprintf("%d줄 절단이 끝까지 안 됨: X%g 까지, 구멍 %g", ln+1, nx, s.in[i]))
				}
				for ; i >= 0; i-- {
					s.out[i] = 0
				}
			}
			x, z = nx, nz
		case 92, 76: // 시작점 X 로 되돌아온다
			if s.hit(x, z, x, nz, 0) {
				bad = append(bad, fmt.Sprintf("%d줄 %s: 나사 되돌아오는 길이 소재를 지남", ln+1, sect))
			}
		}
	}
	return
}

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
		for _, b := range simulate(code, f, m) {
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
			for _, b := range simulate(code, f, m) {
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
