package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// 화낙 선반(G코드 체계 A, mm, 직경 지령) 프로그램 생성기.

type Section struct {
	D     float64 `json:"d"`     // 지름
	Len   float64 `json:"len"`   // 이 구간 길이
	CType string  `json:"ctype"` // "", "C", "R" : 구간 시작 모서리
	C     float64 `json:"c"`
	Ri    float64 `json:"ri"` // 구간 끝 안쪽 구석 R
	D2    float64 `json:"d2"` // 테이퍼 끝 지름 (0 = 일자)
}
type Groove struct {
	Z float64 `json:"z"` // 앞면에서 홈 시작까지
	W float64 `json:"w"`
	D float64 `json:"d"` // 홈 바닥 지름
}
type Thread struct {
	Sec   int       `json:"sec"` // 1부터
	Pitch float64   `json:"pitch"`
	Len   float64   `json:"len"`
	Cuts  []float64 `json:"cuts,omitempty"` // G92 깎는 순서(X). 비우면 자동
}

// 안쪽 나사: 보링한 칸(하혈)에 낸다
type IDThread struct {
	Sec   int       `json:"sec"` // 안쪽 칸, 1부터
	M     float64   `json:"m"`   // 호칭 지름
	Pitch float64   `json:"pitch"`
	Len   float64   `json:"len"`
	Cuts  []float64 `json:"cuts,omitempty"` // G92 깎는 순서(X). 비우면 자동
}
type Form struct {
	FirstID   string  `json:"firstId,omitempty"`   // 2차일 때 1차 프로그램
	FinLen    float64 `json:"finLen,omitempty"`    // 완성 전체 길이
	Grip      float64 `json:"grip,omitempty"`      // 1차 앞면에서 조 끝까지
	HoleReady bool    `json:"holeReady,omitempty"` // 1차에서 뚫은 구멍 그대로
	op1       *Form
	MadeFor   string          `json:"madeFor,omitempty"` // 이 코드를 만들 때의 기계 설정(화면용)
	Easy      json.RawMessage `json:"easy,omitempty"`    // 쉬운 만들기 화면에서 넣은 값(화면용)
	CHoles    []CHole         `json:"choles,omitempty"`  // C축 홀·탭
	CSkip     bool            `json:"cSkip,omitempty"`   // 홀을 빼고 선반 코드만
	TapOn     bool            `json:"tapOn"`             // 드릴 구멍 가운데 탭
	TapM      float64         `json:"tapM"`
	TapP      float64         `json:"tapP"`
	TapZ      float64         `json:"tapZ"` // 탭 끝이 들어가는 깊이
	IDThreads []IDThread      `json:"idThreads"`
	Title     string          `json:"title"`
	Num       int             `json:"num"`
	Machine   int             `json:"machine"`
	Material  string          `json:"material"`
	Stock     float64         `json:"stock"`
	Stick     float64         `json:"stick"` // 척에서 나온 길이
	Bar       float64         `json:"bar"`   // 소재 전체 길이 (0 = 안 적음)
	Face      float64         `json:"face"`  // 앞면 깎을 양
	OD        []Section       `json:"od"`
	DrillOn   bool            `json:"drillOn"`
	DrillD    float64         `json:"drillD"`
	DrillZ    float64         `json:"drillZ"`
	ID        []Section       `json:"id"`
	Grooves   []Groove        `json:"grooves"`
	Threads   []Thread        `json:"threads"`
	Cutoff    bool            `json:"cutoff"`
	Max       float64         `json:"max"` // 최고 회전수
	Vr        float64         `json:"vr"`
	Fr        float64         `json:"fr"`
	Ap        float64         `json:"ap"`
	Vf        float64         `json:"vf"`
	Ff        float64         `json:"ff"`
}
type Tool struct {
	T   int    `json:"t"`
	Dir string `json:"dir"` // M03 / M04
}
type Material struct {
	Name   string  `json:"name"`
	Vr     float64 `json:"vr"`
	Fr     float64 `json:"fr"`
	Ap     float64 `json:"ap"`
	Vf     float64 `json:"vf"`
	Ff     float64 `json:"ff"`
	Vdrill float64 `json:"vdrill"`
	Vgr    float64 `json:"vgr"`
	Vth    float64 `json:"vth"`
	Vtap   float64 `json:"vtap"`
}

var materials = []Material{
	{"SM45C", 150, 0.2, 1.5, 180, 0.1, 20, 80, 80, 8},
	{"SCM440", 120, 0.2, 1.5, 150, 0.1, 15, 60, 60, 6},
	{"SUS304", 100, 0.18, 1, 120, 0.1, 12, 50, 50, 4},
	{"알루미늄", 300, 0.25, 2, 350, 0.1, 60, 150, 120, 15},
	{"황동", 200, 0.2, 1.5, 250, 0.1, 50, 120, 100, 12},
}

func r3(v float64) float64 { return math.Round(v*1000) / 1000 }

// n: 화낙용 숫자. 소수점을 반드시 붙인다(50 -> "50.").
func n(v float64) string {
	v = r3(v)
	if v == 0 {
		return "0."
	}
	s := strconv.FormatFloat(v, 'f', 3, 64)
	return strings.TrimRight(s, "0")
}
func zneg(depth float64) string { return n(-depth) }

func total(ss []Section) (t float64) {
	for _, s := range ss {
		t += s.Len
	}
	return r3(t)
}
func (s Section) end() float64 {
	if s.D2 > 0 {
		return s.D2
	}
	return s.D
}

// checkProfile: sign=+1 외경(점점 굵어짐), -1 내경(점점 좁아짐)
func checkProfile(ss []Section, sign float64, what string) (e []string) {
	prevEnd := 0.0
	for i, s := range ss {
		nm := fmt.Sprintf("%s %d번째 칸", what, i+1)
		if s.D <= 0 || s.Len <= 0 {
			e = append(e, nm+": 지름과 길이를 넣어 주세요.")
			return
		}
		if s.C < 0 || s.Ri < 0 || s.D2 < 0 {
			e = append(e, nm+": 음수는 넣을 수 없습니다.")
			return
		}
		c := 0.0
		if s.CType != "" {
			c = s.C
			if c <= 0 {
				e = append(e, nm+": 모서리 크기를 넣어 주세요.")
			}
		}
		if s.D2 > 0 && (c > 0 || s.Ri > 0) {
			e = append(e, nm+": 테이퍼 칸에는 모서리(C/R)와 구석 R을 같이 쓸 수 없습니다.")
		}
		if s.D2 > 0 && sign*(s.D2-s.D) < 0 {
			e = append(e, nm+": 테이퍼는 안쪽으로 갈수록 "+map[bool]string{true: "굵어져야", false: "좁아져야"}[sign > 0]+" 합니다.")
		}
		if c+s.Ri > s.Len {
			e = append(e, nm+": 모서리와 구석 R이 구간 길이보다 큽니다.")
		}
		start := s.D - sign*2*c
		if start < 0 {
			e = append(e, nm+": 모서리가 지름보다 큽니다.")
		}
		if i > 0 && sign*(start-prevEnd) < -1e-6 {
			if sign > 0 {
				e = append(e, nm+": 지름은 앞 칸보다 굵어야 합니다(모서리·구석 R 포함). 가운데가 가는 모양은 '홈'으로 넣어 주세요.")
			} else {
				e = append(e, nm+": 안지름은 앞 칸보다 좁아야 합니다(모서리·구석 R 포함).")
			}
		}
		prevEnd = s.end() + sign*2*s.Ri
	}
	return
}

func profile(ss []Section, sign float64, p, q int, endX, f float64) (o []string) {
	convex, concave := "G03", "G02"
	if sign < 0 {
		convex, concave = "G02", "G03"
	}
	z := 0.0
	cur := math.NaN()
	for i, s := range ss {
		c := 0.0
		if s.CType != "" {
			c = s.C
		}
		start := s.D - sign*2*c
		if i == 0 {
			o = append(o, fmt.Sprintf("N%d G00 X%s", p, n(start)), "G01 Z0. F"+n(f))
		} else if r3(start) != r3(cur) {
			o = append(o, "G01 X"+n(start))
		}
		if c > 0 {
			if s.CType == "R" {
				o = append(o, fmt.Sprintf("%s X%s Z%s R%s", convex, n(s.D), zneg(z+c), n(c)))
			} else {
				o = append(o, fmt.Sprintf("G01 X%s Z%s", n(s.D), zneg(z+c)))
			}
		}
		ze := r3(z + s.Len)
		switch {
		case s.D2 > 0:
			o = append(o, fmt.Sprintf("G01 X%s Z%s", n(s.D2), zneg(ze)))
			cur = s.D2
		case s.Ri > 0:
			if r3(ze-s.Ri) > r3(z+c) {
				o = append(o, "G01 Z"+zneg(ze-s.Ri))
			}
			cur = s.D + sign*2*s.Ri
			o = append(o, fmt.Sprintf("%s X%s Z%s R%s", concave, n(cur), zneg(ze), n(s.Ri)))
		default:
			if ze > r3(z+c) {
				o = append(o, "G01 Z"+zneg(ze))
			}
			cur = s.D
		}
		z = ze
	}
	return append(o, fmt.Sprintf("N%d G01 X%s", q, n(endX)))
}

// 홈 구간 [z1,z2]에서 가장 굵은/가는 바깥지름
func odRange(ss []Section, z1, z2 float64) (hi, lo float64) {
	lo = math.Inf(1)
	z := 0.0
	for _, s := range ss {
		a, b := math.Max(z, z1), math.Min(z+s.Len, z2)
		if b-a > 1e-6 {
			hi = math.Max(hi, math.Max(s.D, s.end()))
			lo = math.Min(lo, math.Min(s.D, s.end()))
		}
		z += s.Len
	}
	return
}

var tNames = map[string]string{"rough": "외경 황삭", "finish": "외경 정삭", "groove": "홈", "thread": "나사", "center": "센터드릴", "drill": "드릴", "bore": "내경 보링", "idthread": "내경 나사", "tap": "탭", "cut": "절단"}

// 탭이 바닥에 닿지 않을 드릴 깊이: 탭 깊이 + 드릴 끝 원뿔 + 여유(텐션 홀더는 더 밀려 들어감)
func tapDrillDepth(f Form, m Machine) float64 {
	k := 4.0
	if m.TapMode == "rigid" {
		k = 2
	}
	return f.TapZ + 0.3*f.DrillD + k*f.TapP
}

func generate(f Form, m Machine) (code string, errs, notes []string) {
	bad := func(s string, a ...any) { errs = append(errs, fmt.Sprintf(s, a...)) }
	if f.op1 != nil {
		if errs = deriveOp2(&f); len(errs) > 0 {
			return
		}
	}
	if len(f.CHoles) > 0 {
		if !f.CSkip {
			bad("C축 홀·탭은 아직 코드로 만들 수 없습니다. [C축] 단계에서 '홀을 빼고 선반 코드만 만들기'에 체크하면 나머지 코드가 나옵니다.")
		}
		notes = append(notes, "C축 홀·탭은 이 코드에 들어 있지 않습니다. 따로 가공하세요.")
	}
	if f.Num < 1 || f.Num > 7999 {
		bad("프로그램 번호는 1 ~ 7999 사이로 넣어 주세요.")
	}
	if f.Stock <= 0 {
		bad("소재 지름을 넣어 주세요.")
	}
	if f.Stick <= 0 {
		bad("소재 길이(척 밖으로 나온 부분)를 넣어 주세요.")
	}
	if f.Bar < 0 {
		bad("소재 전체 길이는 음수로 넣을 수 없습니다.")
	} else if f.Bar > 0 && f.Stick+f.Face >= f.Bar {
		bad("척 밖으로 나온 부분이 소재 전체 길이보다 깁니다. 척에 물릴 길이가 없습니다.")
	}
	if f.Max <= 0 || f.Vr <= 0 || f.Fr <= 0 || f.Ap <= 0 || f.Vf <= 0 || f.Ff <= 0 {
		bad("가공 조건(속도·이송·절입)은 0보다 커야 합니다.")
	}
	if f.Fr > 0.6 || f.Ff > 0.6 || f.Ap > 5 {
		bad("이송은 0.6 이하, 절입은 5 이하로 넣어 주세요.")
	}
	if m.MaxRPM > 0 && f.Max > m.MaxRPM {
		bad("최고 회전수가 이 기계의 한도(%.0f)보다 큽니다.", m.MaxRPM)
	}
	if f.Face < 0 || f.Face > 10 {
		bad("앞면 깎을 양은 0 ~ 10 사이로 넣어 주세요.")
	}
	if len(f.OD) == 0 {
		bad("바깥 모양을 한 칸 이상 넣어 주세요.")
	}
	errs = append(errs, checkProfile(f.OD, 1, "바깥 모양")...)
	if len(errs) > 0 {
		return
	}
	mat := materials[0]
	for _, x := range materials {
		if x.Name == f.Material {
			mat = x
		}
	}
	L := total(f.OD)
	last := f.OD[len(f.OD)-1]
	if last.end()+2*last.Ri > f.Stock {
		bad("바깥 지름이 소재 지름보다 큽니다.")
	}
	reach := L
	if f.Cutoff {
		reach += m.CutW
	}
	if reach+5 > f.Stick && f.op1 != nil {
		bad("척과 부딪힐 수 있습니다. 물리는 깊이를 %smm 이하로 줄이거나 2차 바깥 길이를 줄여 주세요.", plain(math.Max(0, f.FinLen-reach-5)))
	} else if reach+5 > f.Stick {
		bad("척과 부딪힐 수 있습니다. 척 밖으로 나온 부분이 최소 %smm 필요합니다.", strings.TrimSuffix(n(reach+5), "."))
	}
	// 심압대 없이 척으로만 무는 것으로 본다
	if k := f.Stick / f.Stock; k > 5 {
		bad("소재가 가늘고 길게 나와 있습니다(지름의 %.1f배). 휘거나 튀어나올 수 있어 코드를 만들지 않습니다. 척 밖으로 나온 부분을 %smm 이하로 줄여 주세요.", k, plain(math.Floor(f.Stock*5)))
	} else if k > 3 {
		notes = append(notes, fmt.Sprintf("소재가 지름의 %.1f배만큼 길게 나와 있습니다. 떨리거나 휠 수 있으니 짧게 물리거나 절입을 줄이세요.", k))
	}
	if grip := r3(f.Bar - f.Stick - f.Face); f.op1 == nil && f.Bar > 0 && grip > 0 {
		if grip < 5 {
			bad("척에 물리는 길이가 %smm뿐이라 빠질 수 있습니다. 5mm 이상 물리게 해 주세요.", plain(grip))
		} else if grip < 15 {
			notes = append(notes, fmt.Sprintf("척에 물리는 길이가 %smm로 짧습니다. 가공 중에 빠지지 않는지 꼭 확인하세요.", plain(grip)))
		}
	}
	for z, i := 0.0, 0; i < len(f.OD); i++ {
		z += f.OD[i].Len
		if d := f.OD[i].D; z > 5*d {
			notes = append(notes, fmt.Sprintf("바깥 %d번째 칸(%s파이)이 가늘고 길어서 휘거나 떨릴 수 있습니다.", i+1, plain(d)))
			break
		}
	}
	hole := 0.0
	if f.DrillOn {
		if !f.HoleReady && f.DrillD > 0 && f.DrillZ > 5*f.DrillD {
			notes = append(notes, fmt.Sprintf("드릴이 지름의 %.0f배로 깊습니다. 드릴 날 길이가 %smm보다 긴지, 칩이 잘 빠지는지 확인하세요.", f.DrillZ/f.DrillD, plain(f.DrillZ)))
		}
		if f.DrillD > 0 && total(f.ID) > 4*f.DrillD {
			notes = append(notes, "안쪽이 깊어서 보링바가 떨릴 수 있습니다. 보링바가 바닥까지 닿는 길이인지 확인하세요.")
		}
		hole = f.DrillD
		if f.DrillD <= 0 || f.DrillZ <= 0 {
			bad("드릴 지름과 깊이를 넣어 주세요.")
		}
		if f.DrillZ > f.Stick && !f.HoleReady {
			notes = append(notes, "드릴이 척 안쪽까지 들어갑니다. 척 관통 구멍과 여유를 확인하세요.")
		}
	}
	if len(f.ID) > 0 {
		if !f.DrillOn {
			bad("안쪽(보링) 가공을 하려면 드릴 구멍이 먼저 있어야 합니다.")
		} else {
			errs = append(errs, checkProfile(f.ID, -1, "안쪽 모양")...)
			le := f.ID[len(f.ID)-1]
			if le.end()-2*le.Ri <= f.DrillD {
				bad("안지름은 드릴 지름보다 커야 합니다.")
			}
			if need := total(f.ID) + 0.3*f.DrillD; !f.HoleReady && f.DrillZ < need-1e-6 {
				bad("안쪽(보링) 바이트가 드릴 끝의 뾰족한 바닥에 닿습니다. 드릴 깊이를 %s 이상으로 하거나 안쪽 깊이를 줄여 주세요.", plain(math.Ceil(need*10-1e-6)/10))
			} else if total(f.ID) > f.DrillZ {
				bad("안쪽 깊이가 드릴 깊이보다 깊습니다.")
			}
			notes = append(notes, fmt.Sprintf("보링바가 드릴 구멍(%s파이)에 들어가는 굵기인지 확인하세요.", strings.TrimSuffix(n(f.DrillD), ".")))
		}
		for _, s := range f.ID {
			hole = math.Max(hole, s.D)
			if s.CType != "" {
				hole = math.Max(hole, s.D+2*s.C)
			}
		}
	}
	first := f.OD[0].D
	if f.OD[0].CType != "" {
		first -= 2 * f.OD[0].C
	}
	// 안쪽/바깥 살두께: 깊이별로 비교
	if f.DrillOn && len(errs) == 0 {
		if hole >= first {
			bad("구멍이 앞면 바깥 지름보다 큽니다.")
		}
		thin := false
		for z := 0.0; z < L; z += 0.5 {
			if outerAt(&f, z)-innerAt(&f, z) < 1 {
				thin = true
			}
		}
		if thin {
			bad("구멍과 바깥 지름 사이 살이 너무 얇거나 뚫립니다. 치수를 확인하세요.")
		}
	}
	for i, g := range f.Grooves {
		if g.Z < 0 || g.W <= 0 || g.D <= 0 {
			bad("홈 %d번째: 위치, 폭, 바닥 지름을 넣어 주세요.", i+1)
			continue
		}
		if g.W < m.GrooveW-1e-6 {
			bad("홈 %d번째: 홈 폭이 홈 바이트 폭(%smm)보다 좁습니다.", i+1, n(m.GrooveW))
		}
		if g.Z+g.W > L+1e-6 {
			bad("홈 %d번째: 제품 길이를 벗어났습니다.", i+1)
			continue
		}
		if _, lo := odRange(f.OD, g.Z, g.Z+g.W); g.D >= lo {
			bad("홈 %d번째: 바닥 지름이 그 자리 바깥 지름보다 작아야 합니다.", i+1)
		}
	}
	for i, t := range f.Threads {
		if t.Sec < 1 || t.Sec > len(f.OD) || t.Pitch <= 0 || t.Len <= 0 {
			bad("나사 %d번째: 칸 번호, 피치, 길이를 넣어 주세요.", i+1)
			continue
		}
		s := f.OD[t.Sec-1]
		if s.D2 > 0 {
			bad("나사 %d번째: 테이퍼 나사는 아직 지원하지 않습니다.", i+1)
		}
		if t.Pitch > 6 || t.Pitch*2 > s.D/2 {
			bad("나사 %d번째: 피치가 지름에 비해 너무 큽니다.", i+1)
		}
		if t.Sec > 1 {
			if p := f.OD[t.Sec-2]; p.end()+2*p.Ri > outerRoot(s.D, t.Pitch) {
				bad("나사 %d번째: 앞 칸이 나사 골지름보다 굵어서 앞 칸이 깎입니다.", i+1)
			}
		}
		if e := checkCuts(t.Cuts, s.D, outerRoot(s.D, t.Pitch), t.Pitch, fmt.Sprintf("나사 %d번째", i+1)); m.ThreadMode != "g76" && len(t.Cuts) > 0 && e != "" {
			bad("%s", e)
		}
		if t.Len+t.Pitch+s.Ri > s.Len+1e-6 {
			bad("나사 %d번째: 나사 끝에 피치만큼(%smm) 여유가 필요합니다. 나사 길이를 줄이거나 구간을 늘려 주세요.", i+1, n(t.Pitch))
		}
	}
	if f.TapOn {
		sp := func(v float64) string { return strings.TrimSuffix(n(v), ".") }
		switch {
		case !f.DrillOn:
			bad("탭을 내려면 드릴 구멍이 먼저 있어야 합니다.")
		case f.TapM <= 0 || f.TapP <= 0 || f.TapZ <= 0:
			bad("탭: 나사 지름, 피치, 깊이를 넣어 주세요.")
		case f.TapP > 6 || f.TapP*3 > f.TapM:
			bad("탭: 피치가 지름에 비해 너무 큽니다.")
		default:
			if f.DrillD < f.TapM-1.0825*f.TapP-0.05 || f.DrillD > f.TapM-0.8*f.TapP {
				bad("탭: 드릴 지름이 맞지 않습니다. M%s 피치 %s 는 %s파이 드릴 정도가 맞습니다.", sp(f.TapM), sp(f.TapP), sp(f.TapM-f.TapP))
			}
			if need := tapDrillDepth(f, m); f.DrillZ < need-1e-6 {
				bad("탭: 구멍이 얕아서 탭이 바닥에 닿을 수 있습니다. 드릴 깊이를 %s 이상으로 하거나 탭 깊이를 줄여 주세요.", sp(math.Ceil(need*10)/10))
			}
			if len(f.ID) > 0 {
				le := f.ID[len(f.ID)-1]
				if le.end()-2*le.Ri < f.TapM {
					bad("탭: 보링한 안지름이 탭 지름보다 작습니다.")
				}
				if total(f.ID) >= f.TapZ {
					bad("탭: 탭 깊이가 보링 깊이보다 깊어야 나사가 생깁니다.")
				}
			}
		}
		if m.TapMode != "rigid" && m.TapMode != "float" {
			bad("설정에서 이 기계의 '탭 방식'을 골라 주세요.")
		}
		notes = append(notes, "탭 주의: 탭 홀더가 설정한 탭 방식과 맞는지 확인하세요. 탭 도중에는 멈추거나 속도를 바꾸지 마세요.",
			"탭 첫 시험은 구멍 앞 공중에서(Z 옵셋을 띄워서) 정회전으로 들어가고 역회전으로 나오는지 보세요.")
	}
	for i, t := range f.IDThreads {
		if t.Sec < 1 || t.Sec > len(f.ID) || t.M <= 0 || t.Pitch <= 0 || t.Len <= 0 {
			bad("안쪽 나사 %d번째: 칸, 호칭 지름, 피치, 길이를 넣어 주세요.", i+1)
			continue
		}
		s := f.ID[t.Sec-1]
		want := strings.TrimSuffix(n(t.M-t.Pitch), ".")
		if s.D2 > 0 {
			bad("안쪽 나사 %d번째: 테이퍼 나사는 아직 지원하지 않습니다.", i+1)
			continue
		}
		if t.Pitch > 6 || t.Pitch*4 > t.M {
			bad("안쪽 나사 %d번째: 피치가 지름에 비해 너무 큽니다.", i+1)
		}
		if s.D < t.M-1.0825*t.Pitch-0.05 {
			bad("안쪽 나사 %d번째: 안쪽 %d번째 칸 지름이 너무 작습니다. %s 정도로 넣어 주세요.", i+1, t.Sec, want)
		}
		if s.D > t.M-0.8*t.Pitch {
			bad("안쪽 나사 %d번째: 안쪽 %d번째 칸 지름이 커서 나사산이 얕아집니다. %s 정도로 넣어 주세요.", i+1, t.Sec, want)
		}
		if e := checkCuts(t.Cuts, s.D, t.M, t.Pitch, fmt.Sprintf("안쪽 나사 %d번째", i+1)); m.ThreadMode != "g76" && len(t.Cuts) > 0 && e != "" {
			bad("%s", e)
		}
		if t.Len+t.Pitch+s.Ri > s.Len+1e-6 {
			bad("안쪽 나사 %d번째: 나사 끝에 피치만큼(%smm) 여유가 필요합니다. 나사 길이를 줄이거나 보링 칸을 늘려 주세요.", i+1, n(t.Pitch))
		}
		if t.Sec > 1 {
			if p := f.ID[t.Sec-2]; p.end()-2*p.Ri < t.M {
				bad("안쪽 나사 %d번째: 앞 칸의 안지름이 나사 호칭 지름보다 작아서 앞 칸이 깎입니다.", i+1)
			}
		}
	}
	for i, t := range f.Threads {
		if t.Sec < 1 || t.Sec >= len(f.OD) {
			continue
		}
		if gap := r3(f.OD[t.Sec-1].Len - t.Len); f.OD[t.Sec].D > f.OD[t.Sec-1].D && gap < 2.5 {
			notes = append(notes, fmt.Sprintf("나사 %d번째: 나사 끝에서 턱까지 %smm입니다. 나사 바이트 옆면이 턱에 닿지 않는지 확인하세요.", i+1, plain(gap)))
		}
	}
	for i, g := range f.Grooves {
		if hi, _ := odRange(f.OD, g.Z-1, g.Z+g.W+1); (hi-g.D)/2 > 3*m.GrooveW {
			notes = append(notes, fmt.Sprintf("홈 %d번째: 홈이 바이트 폭에 비해 깊습니다. 바이트 날 길이가 닿는지 확인하세요.", i+1))
		}
	}
	if len(f.IDThreads) > 0 {
		notes = append(notes, "내경 나사 바이트가 구멍 바닥이나 벽에 닿지 않는지 확인하세요.")
	}
	if f.op1 != nil && len(errs) == 0 {
		e, nt := checkOp2(&f)
		errs, notes = append(errs, e...), append(notes, nt...)
	}
	if len(errs) > 0 {
		return
	}

	var o []string
	noRelief := false // G92 나사 끝에 홈이 없음
	add := func(s ...string) { o = append(o, s...) }
	out := f.Stock + 4 // 소재 바깥 안전 X
	home := cleanLines(m.Home)
	tool := func(key string) Tool {
		t := m.Tools[key]
		if t.T == 0 {
			bad("설정에서 이 기계의 '%s' 공구 번호를 넣어 주세요.", tNames[key])
		}
		if t.Dir != "M04" {
			t.Dir = "M03"
		}
		return t
	}
	begin := func(key, label string, css bool, v float64) {
		t := tool(key)
		add("(" + label + ")")
		add(home...)
		add("G00 G40 G97 G99", fmt.Sprintf("T%02d%02d", t.T, t.T))
		if css {
			add(fmt.Sprintf("G50 S%.0f", f.Max), fmt.Sprintf("G96 S%.0f %s", v, t.Dir))
		} else {
			add(fmt.Sprintf("G97 S%.0f %s", math.Min(v, f.Max), t.Dir))
		}
	}
	finish := func() { add("M09", "M01") }
	rpm := func(v, d float64) float64 { return math.Max(50, math.Floor(1000*v/(math.Pi*d)/10)*10) }

	add("%", fmt.Sprintf("O%04d(%s)", f.Num, asciiTitle(f.Title)))
	bar := ""
	if f.Bar > 0 {
		bar = " L" + n(f.Bar)
	}
	add(fmt.Sprintf("(STOCK D%s%s OUT %s)", n(f.Stock), bar, n(f.Stick)))
	if f.op1 != nil {
		add(fmt.Sprintf("(OP2 AFTER O%04d. LENGTH %s GRIP %s)", f.op1.Num, n(f.FinLen), n(f.Grip)))
	}
	if len(f.CHoles) > 0 {
		add("(C-AXIS HOLES NOT INCLUDED)")
	}
	add("G21")
	// 1. 앞면 + 외경 황삭
	begin("rough", "FACE / OD ROUGH", true, f.Vr)
	add(fmt.Sprintf("G00 X%s Z%s M08", n(out), n(f.Face+2)))
	for z := f.Face; ; {
		z = math.Max(0, z-1)
		// X 로 완전히 빠진 다음 Z 로 들어간다. 한 줄에 같이 쓰면 남은 앞면을 급이송으로 지나간다
		add("G00 X"+n(out), "Z"+n(z), "G01 X-1.6 F"+n(math.Min(f.Fr, 0.15)), "G00 Z"+n(z+2))
		if z == 0 {
			break
		}
	}
	add(fmt.Sprintf("G00 X%s", n(out)), "Z2.",
		fmt.Sprintf("G71 U%s R0.5", n(f.Ap)),
		fmt.Sprintf("G71 P100 Q110 U0.4 W0.1 F%s", n(f.Fr)))
	add(profile(f.OD, 1, 100, 110, f.Stock+1, f.Ff)...)
	finish()
	// 2. 센터 + 드릴 + 보링
	if f.DrillOn && !f.HoleReady {
		begin("center", "CENTER DRILL", false, 1000)
		add("G00 X0. Z5. M08", "G01 Z-3. F0.05", "G00 Z5.")
		finish()
		begin("drill", "DRILL D"+n(f.DrillD), false, rpm(mat.Vdrill, f.DrillD))
		fd := math.Min(0.2, math.Max(0.04, f.DrillD*0.01))
		peck := math.Min(5, math.Max(1, f.DrillD*0.5))
		add("G00 X0. Z5. M08", "G74 R1.", fmt.Sprintf("G74 Z%s Q%.0f F%s", zneg(f.DrillZ), peck*1000, n(fd)), "G00 Z5.")
		finish()
	}
	if len(f.ID) > 0 {
		begin("bore", "ID BORING", true, f.Vr*0.8)
		in := f.DrillD - 1
		add("G00 Z5.", fmt.Sprintf("X%s M08", n(in)), "Z2.",
			fmt.Sprintf("G71 U%s R0.5", n(math.Min(f.Ap, 1))),
			fmt.Sprintf("G71 P200 Q210 U-0.4 W0.1 F%s", n(math.Min(f.Fr, 0.15))))
		add(profile(f.ID, -1, 200, 210, f.DrillD-0.5, f.Ff)...)
		add(fmt.Sprintf("G96 S%.0f", f.Vf*0.8))
		if m.NoseComp {
			add("G41 G00 X" + n(in) + " Z2.")
		}
		add("G70 P200 Q210", "G40 G00 Z5.")
		finish()
	}
	for _, t := range f.IDThreads {
		s := f.ID[t.Sec-1]
		zs := total(f.ID[:t.Sec-1])
		h := math.Max(hIn*t.Pitch, (t.M-s.D)/2)
		begin("idthread", "ID THREAD M"+n(t.M)+" P"+n(t.Pitch), false, math.Min(rpm(mat.Vth*0.8, t.M), 2500/t.Pitch))
		add("G00 Z5.", "X"+n(s.D-1)+" M08", "Z"+n(math.Max(5, 3*t.Pitch)-zs))
		if m.ThreadMode == "g76" {
			add("G76 P011060 Q50 R0.03",
				fmt.Sprintf("G76 X%s Z%s P%.0f Q%.0f F%s", n(t.M), zneg(zs+t.Len), h*1000, math.Min(250, h*400), n(t.Pitch)))
		} else {
			xs := t.Cuts
			if len(xs) == 0 {
				xs = autoCuts(s.D, t.M, t.Pitch)
			}
			add(g92(xs, zs+t.Len, t.Pitch)...)
			noRelief = true
		}
		add("G00 Z5.")
		finish()
	}
	if f.TapOn {
		s := math.Min(rpm(mat.Vtap, f.TapM), 500)
		label := "TAP M" + n(f.TapM) + " P" + n(f.TapP)
		cycle := fmt.Sprintf("G84 Z%s F%s", zneg(f.TapZ), n(f.TapP))
		begin("tap", label, false, s)
		if m.TapMode == "rigid" {
			o[len(o)-1] = "M05" // 리지드 탭은 주축을 세운 상태에서 시작
			rm := m.RigidM
			if rm == 0 {
				rm = 29
			}
			add("G00 X0. Z5. M08", fmt.Sprintf("M%02d S%.0f", rm, math.Min(s, f.Max)), cycle)
		} else {
			add("G00 X0. Z5. M08", cycle)
		}
		add("G80", "G00 Z5.")
		finish()
	}
	// 3. 외경 정삭
	begin("finish", "OD FINISH", true, f.Vf)
	g42 := ""
	if m.NoseComp {
		g42 = "G42 "
	}
	add(fmt.Sprintf("G00 X%s Z5. M08", n(out)), fmt.Sprintf("%sG00 X%s Z2.", g42, n(out-0.5)), "G70 P100 Q110", fmt.Sprintf("G40 G00 X%s Z5.", n(out)))
	finish()
	// 4. 홈 (기준점: 바이트의 척쪽 모서리)
	if len(f.Grooves) > 0 {
		begin("groove", "GROOVE W"+n(m.GrooveW), true, mat.Vgr)
		add(fmt.Sprintf("G00 X%s Z5. M08", n(out)))
		for _, g := range f.Grooves {
			hi, _ := odRange(f.OD, g.Z-1, g.Z+g.W+1)
			if g.Z+g.W+1 > L { // 바로 옆이 깎지 않은 소재
				hi = f.Stock
			}
			for z := g.Z + m.GrooveW; ; z += m.GrooveW * 0.8 {
				z = math.Min(z, g.Z+g.W)
				add("G00 Z"+zneg(z), "X"+n(hi+2), "G01 X"+n(g.D)+" F0.05", "G04 U0.2", "G00 X"+n(hi+2))
				if z >= g.Z+g.W-1e-6 {
					break
				}
			}
			add("G00 X" + n(out))
		}
		finish()
	}
	// 5. 나사
	for _, t := range f.Threads {
		s := f.OD[t.Sec-1]
		zs := total(f.OD[:t.Sec-1])
		ze := zs + t.Len
		run := "10" // 끝에서 1피치 빼기
		for _, g := range f.Grooves {
			if g.Z <= ze && ze <= g.Z+g.W {
				run = "00"
			}
		}
		h := hOut * t.Pitch
		begin("thread", "THREAD M"+n(s.D)+" P"+n(t.Pitch), false, math.Min(rpm(mat.Vth, s.D), 2500/t.Pitch))
		add(fmt.Sprintf("G00 X%s Z%s M08", n(out), n(math.Max(5, 3*t.Pitch)-zs)),
			"X"+n(s.D+4))
		if m.ThreadMode == "g76" {
			add(fmt.Sprintf("G76 P01%s60 Q50 R0.03", run),
				fmt.Sprintf("G76 X%s Z%s P%.0f Q%.0f F%s", n(s.D-2*h), zneg(ze), h*1000, math.Min(250, h*400), n(t.Pitch)))
		} else {
			xs := t.Cuts
			if len(xs) == 0 {
				xs = autoCuts(s.D, outerRoot(s.D, t.Pitch), t.Pitch)
			}
			add(g92(xs, ze, t.Pitch)...)
			noRelief = noRelief || run == "10"
		}
		add("G00 X" + n(out))
		finish()
	}
	// 6. 절단
	if f.Cutoff {
		begin("cut", "CUT OFF W"+n(m.CutW), true, mat.Vgr)
		o[len(o)-2] = fmt.Sprintf("G50 S%.0f", math.Min(f.Max, 1500))
		x := -0.4
		if f.DrillOn && f.DrillZ >= L+m.CutW && f.DrillZ-0.3*f.DrillD >= L+1 { // 드릴 끝 원뿔만 닿은 자리는 가운데까지 잘라야 떨어진다
			x = f.DrillD - 1
		}
		add(fmt.Sprintf("G00 X%s Z5. M08", n(out)), "Z"+zneg(L+m.CutW), "G01 X"+n(x)+" F0.05", "G00 X"+n(out))
		add("M09")
		notes = append(notes, "절단할 때 제품이 떨어집니다. 받을 준비를 하세요.")
	}
	add("M05")
	add(home...)
	add("M30", "%")
	if noRelief {
		notes = append(notes, "나사 끝에 홈이 없습니다. G92는 끝을 빼는 양이 기계 파라미터로 정해지니, 첫 가공 때 나사 끝을 확인하세요.")
	}
	if len(f.Grooves) > 0 || f.Cutoff {
		notes = append(notes, "홈·절단 바이트는 '척쪽 모서리'로 Z 세팅을 했다는 기준입니다.")
	}
	notes = append(notes, "첫 가공은 반드시 싱글블록 + 급이송 25% 이하로 확인하세요.")
	code = strings.Join(o, "\n") + "\n"
	if len(errs) == 0 { // 마지막으로 만든 코드를 따라가 본다. 하나라도 걸리면 내주지 않는다
		for _, b := range simulate(code, &f, m) {
			bad("안전 확인에서 멈췄습니다. 코드를 내주지 않습니다. %s", b)
		}
	}
	return code, errs, notes
}

func cleanLines(s string) (o []string) {
	for _, l := range strings.Split(strings.ToUpper(s), "\n") {
		if l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), ";")); l != "" {
			o = append(o, l)
		}
	}
	return
}

func asciiTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == ' ' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
	}
	t := strings.TrimSpace(b.String())
	if len(t) > 20 {
		t = strings.TrimSpace(t[:20])
	}
	if t == "" {
		t = "PART"
	}
	return t
}

var (
	reComment = regexp.MustCompile(`\([^)]*\)`)
	reONum    = regexp.MustCompile(`^[O:](\d{1,4})(?:\D|$)`)
	reNoPoint = regexp.MustCompile(`([XZUWRCFIKYVH])([+-]?\d+)(?:[^\d.]|$)`)
	reMacro   = regexp.MustCompile(`[#=\[]`)
	reEnd     = regexp.MustCompile(`M(30|02|2|99)(\D|$)`)
)

var (
	reFaceIn  = regexp.MustCompile(`^G0?0X[\d.]+Z(-?[\d.]+)$`)
	reFaceCut = regexp.MustCompile(`^G0?1X-[\d.]+`)
	reFaceUp  = regexp.MustCompile(`^G0?0Z-?[\d.]+$`)
)

// badFacing: 앞면을 깎고 나서 더 깊은 Z 로 X·Z 를 한꺼번에 급이송하는 코드 (1.5.4 까지의 잘못)
func badFacing(ls []string) bool {
	var b []string
	for _, l := range ls {
		if l = strings.ReplaceAll(reComment.ReplaceAllString(l, ""), " ", ""); l != "" {
			b = append(b, l)
		}
	}
	for i := 0; i+3 < len(b); i++ {
		p, q := reFaceIn.FindStringSubmatch(b[i]), reFaceIn.FindStringSubmatch(b[i+3])
		if p != nil && q != nil && reFaceCut.MatchString(b[i+1]) && reFaceUp.MatchString(b[i+2]) {
			z1, _ := strconv.ParseFloat(p[1], 64)
			z2, _ := strconv.ParseFloat(q[1], 64)
			if z2 < z1 {
				return true
			}
		}
	}
	return false
}

// normalize: 기계로 보낼 수 있는 모양으로 정리. bad 는 전송 금지, warn 은 확인만.
func normalize(code string) (text string, num int, bad, warn []string) {
	code = strings.ToUpper(strings.ReplaceAll(code, "\r", ""))
	code = strings.ReplaceAll(code, ";", "\n")
	var o []string
	ended := false
	for _, l := range strings.Split(code, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "%") {
			continue
		}
		ln := len(o) + 2
		for _, r := range l {
			if r < 32 || r > 95 {
				bad = append(bad, fmt.Sprintf("%d번째 줄: 기계가 읽지 못하는 글자(%c)가 있습니다. 한글은 쓸 수 없습니다.", ln, r))
				break
			}
		}
		body := strings.ReplaceAll(reComment.ReplaceAllString(l, ""), " ", "")
		if strings.ContainsAny(body, "()") {
			bad = append(bad, fmt.Sprintf("%d번째 줄: 괄호 짝이 맞지 않습니다.", ln))
		}
		if m := reONum.FindStringSubmatch(body); m != nil {
			if num != 0 {
				bad = append(bad, fmt.Sprintf("%d번째 줄: O번호가 두 개입니다. 프로그램은 하나씩 보내 주세요.", ln))
			} else {
				num, _ = strconv.Atoi(m[1])
				if len(o) != 0 {
					bad = append(bad, "O번호는 맨 첫 줄에 있어야 합니다.")
				}
			}
		} else if !reMacro.MatchString(body) {
			for _, w := range reNoPoint.FindAllStringSubmatch(body, -1) {
				if v, _ := strconv.Atoi(w[2]); v != 0 {
					warn = append(warn, fmt.Sprintf("%d번째 줄 「%s」: %s%s 에 소수점이 없습니다. (X50 은 0.05mm 로 읽힐 수 있음)", ln, l, w[1], w[2]))
				}
			}
		}
		if reEnd.MatchString(body) {
			ended = true
		}
		o = append(o, l)
	}
	if badFacing(o) {
		bad = append(bad, "앞면을 여러 번 깎는 자리에서 공구가 급이송으로 소재에 부딪힐 수 있습니다(1.5.4까지의 버전에서 만든 코드). [치수 고치기]로 들어가 코드를 다시 만들어 주세요.")
	}
	if num == 0 {
		bad = append(bad, "맨 첫 줄에 O번호가 없습니다. (예: O1234)")
	}
	if !ended {
		warn = append(warn, "프로그램 끝(M30)이 없습니다.")
	}
	return "%\n" + strings.Join(o, "\n") + "\n%\n", num, bad, warn
}

var reSplit = regexp.MustCompile(`(?m)^\s*[O:]\d{1,4}`)

// splitPrograms: 기계에서 받은 내용(여러 개일 수 있음)을 프로그램별로 나눈다.
func splitPrograms(s string) (out []string) {
	s = strings.ReplaceAll(s, "%", "")
	ix := reSplit.FindAllStringIndex(s, -1)
	for i, a := range ix {
		e := len(s)
		if i+1 < len(ix) {
			e = ix[i+1][0]
		}
		p := strings.TrimSpace(s[a[0]:e])
		if p[0] == ':' {
			p = "O" + p[1:]
		}
		out = append(out, "%\n"+p+"\n%\n")
	}
	return
}
