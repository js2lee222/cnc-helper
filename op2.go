package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// 2차 가공: 1차 제품을 뒤집어 물린다. 2차 Z0 은 완성품의 반대쪽 면이고,
// 2차 깊이 z 는 1차 깊이 (완성 길이 - z) 와 같은 자리다.

func plain(v float64) string { return strings.TrimSuffix(n(v), ".") }

// outerAt / innerAt: 깊이 z 부근(0.5mm)의 바깥/안쪽 지름
func outerAt(f *Form, z float64) float64 {
	d := f.Stock
	if _, lo := odRange(f.OD, z, z+0.5); !math.IsInf(lo, 1) {
		d = lo
	}
	for _, g := range f.Grooves {
		if z+0.5 > g.Z && z < g.Z+g.W {
			d = math.Min(d, g.D)
		}
	}
	return d
}
func innerAt(f *Form, z float64) float64 {
	d := 0.0
	if !f.DrillOn {
		return 0
	}
	if z < f.DrillZ {
		d = f.DrillD
	}
	if z < total(f.ID) {
		h, _ := odRange(f.ID, z, z+0.5)
		d = math.Max(d, h)
	}
	if f.TapOn && z < f.TapZ {
		d = math.Max(d, f.TapM)
	}
	for _, t := range f.IDThreads {
		if t.Sec >= 1 && t.Sec <= len(f.ID) {
			if zs := total(f.ID[:t.Sec-1]); z+0.5 > zs && z < zs+t.Len {
				d = math.Max(d, t.M)
			}
		}
	}
	return d
}

// gripOf: 1차 앞면에서 g 까지 물렸을 때 조가 닿는 지름과 닿는 길이
func gripOf(a *Form, g float64) (d, length float64) {
	z := 0.0
	add := func(dia, from, to float64) {
		l := math.Min(to, g) - from
		if l <= 1e-6 {
			return
		}
		if dia > d+1e-6 {
			d, length = dia, l
		} else if math.Abs(dia-d) <= 1e-6 {
			length += l
		}
	}
	for _, s := range a.OD {
		add(math.Max(s.D, s.end()), z, z+s.Len)
		z += s.Len
	}
	add(a.Stock, z, math.Inf(1))
	return d, r3(length)
}

// throughHole: 1차 드릴이 완성 길이를 다 뚫었는가
func throughHole(a *Form, fin float64) bool {
	return a.DrillOn && a.DrillZ-0.3*a.DrillD >= fin-1e-6
}

// deriveOp2: 1차에서 정해지는 값들을 2차 양식에 채운다
func deriveOp2(f *Form) (errs []string) {
	a := f.op1
	bad := func(s string, v ...any) { errs = append(errs, fmt.Sprintf(s, v...)) }
	if f.FinLen <= 0 || f.Bar <= 0 || f.Grip <= 0 {
		bad("1차 끝난 뒤 길이, 완성 전체 길이, 물리는 깊이를 모두 넣어 주세요.")
		return
	}
	f.Stock = a.Stock
	f.Cutoff = false
	f.Face = r3(f.Bar - f.FinLen)
	f.Stick = r3(f.FinLen - f.Grip)
	if f.HoleReady {
		f.DrillOn, f.DrillD, f.DrillZ = true, a.DrillD, f.FinLen
		if !throughHole(a, f.FinLen) {
			bad("1차 드릴이 끝까지 뚫리지 않아서 '1차 구멍 그대로 쓰기'를 할 수 없습니다. 2차에서 드릴을 넣어 주세요.")
		}
	}
	if f.Num == a.Num {
		bad("2차 프로그램 번호는 1차(O%04d)와 다르게 넣어 주세요.", a.Num)
	}
	if f.Face < 0 {
		bad("1차 끝난 뒤 길이가 완성 전체 길이보다 짧습니다.")
	}
	if f.Stick <= 0 {
		bad("물리는 깊이가 완성 전체 길이보다 깁니다.")
	}
	return
}

// checkOp2: 1차와 2차 모양을 겹쳐서 확인
func checkOp2(f *Form) (errs, notes []string) {
	a, T := f.op1, f.FinLen
	l1, l2 := math.Min(total(a.OD), T), total(f.OD)
	for z := 0.0; z < T-0.25; z += 0.5 {
		y := math.Max(0, T-z-0.5)
		if math.Min(outerAt(f, z), outerAt(a, y))-math.Max(innerAt(f, z), innerAt(a, y)) < 1 {
			errs = append(errs, fmt.Sprintf("1차 모양과 겹쳐 보면 2차 앞면에서 %smm 자리의 살이 너무 얇거나 뚫립니다. 치수를 확인하세요.", plain(z)))
			break
		}
	}
	if gap := r3(T - l1 - l2); gap > 0 {
		notes = append(notes, fmt.Sprintf("1차와 2차 사이 %smm는 어느 쪽에서도 깎지 않아 소재 지름(%s파이) 그대로 남습니다.", plain(gap), plain(f.Stock)))
	}
	for z := math.Max(0, T-l1); z < l2-0.25; z += 0.5 {
		if o2, o1 := outerAt(f, z), outerAt(a, math.Max(0, T-z-0.5)); math.Abs(o2-o1) > 0.01 {
			notes = append(notes, fmt.Sprintf("1차에서 깎은 자리와 2차에서 깎는 자리가 %smm 겹치고, 지름이 서로 다릅니다. 더 가는 쪽으로 남습니다. 맞는지 확인하세요.", plain(l1+l2-T)))
			break
		}
	}
	if !f.HoleReady && f.DrillOn && a.DrillOn && f.DrillZ+a.DrillZ >= T {
		notes = append(notes, "2차 드릴이 1차 구멍과 만나 뚫립니다. 뚫리는 순간 드릴이 물리지 않게 조심하세요.")
	}
	d, l := gripOf(a, f.Grip)
	notes = append(notes, fmt.Sprintf("뒤집어서 1차 쪽 %s파이를 %smm 물립니다. 조가 제품에 맞는지, 흠집이 나지 않는지 확인하세요.", plain(d), plain(l)))
	if l < 5 {
		errs = append(errs, fmt.Sprintf("물리는 길이가 %smm뿐이라 빠질 수 있습니다. 5mm 이상 물리게 해 주세요.", plain(l)))
	} else if l < 10 {
		notes = append(notes, "물리는 길이가 짧습니다. 가공 중에 빠지지 않는지 꼭 확인하세요.")
	}
	bite := false
	for _, t := range a.Threads {
		if t.Sec >= 1 && t.Sec <= len(a.OD) && total(a.OD[:t.Sec-1]) < f.Grip && math.Abs(a.OD[t.Sec-1].D-d) < 0.01 {
			bite = true
		}
	}
	if bite {
		notes = append(notes, "1차에서 낸 나사를 조가 물게 됩니다. 나사가 상하지 않게 보호하거나 다른 곳을 물리세요.")
	}
	for i, s := range a.OD {
		if s.D2 > 0 && total(a.OD[:i]) < f.Grip && math.Abs(s.D2-d) < 0.01 {
			notes = append(notes, "테이퍼 자리를 물게 됩니다. 미끄러져 빠질 수 있습니다.")
		}
	}
	notes = append(notes, "2차는 뒤집은 뒤 Z 세팅을 다시 해야 합니다. Z0은 깎고 난 새 앞면입니다.")
	return
}

// formSig: 1차 모양이 바뀌었는지 알아보는 지문. 이름·번호·속도는 넣지 않는다.
func formSig(f *Form) string {
	if f == nil {
		return ""
	}
	c := *f
	c.CHoles, c.CSkip, c.Easy, c.MadeFor = nil, false, nil, ""
	c.Title, c.Num, c.Machine, c.Material = "", 0, 0, ""
	c.Max, c.Vr, c.Fr, c.Ap, c.Vf, c.Ff = 0, 0, 0, 0, 0, 0
	c.Threads, c.IDThreads = append([]Thread(nil), c.Threads...), append([]IDThread(nil), c.IDThreads...)
	if f.Threads != nil && c.Threads == nil {
		c.Threads = []Thread{}
	}
	if f.IDThreads != nil && c.IDThreads == nil {
		c.IDThreads = []IDThread{}
	}
	for i := range c.Threads {
		c.Threads[i].Cuts = nil
	}
	for i := range c.IDThreads {
		c.IDThreads[i].Cuts = nil
	}
	b, _ := json.Marshal(c)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6])
}
