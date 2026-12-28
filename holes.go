package main

import (
	"fmt"
	"math"
)

// C축 홀·탭. 지금은 치수를 받아 위치를 계산하고 확인만 한다.
// 기계마다 다른 M코드를 모르므로 가공 코드는 만들지 않는다.

type CHole struct {
	Side  string  `json:"side"` // face = 앞면, od = 옆면
	PCD   float64 `json:"pcd"`  // 앞면: 홀 중심이 놓이는 원 지름
	Z     float64 `json:"z"`    // 옆면: 앞면에서 홀 중심까지
	N     float64 `json:"n"`
	Start float64 `json:"start"`
	Gap   float64 `json:"gap"` // 간격 각도. 0 = 똑같이 나눔
	D     float64 `json:"d"`
	Depth float64 `json:"depth"` // 드릴 끝까지
	Tap   bool    `json:"tap"`
	M     float64 `json:"m"`
	Pitch float64 `json:"pitch"`
	TapZ  float64 `json:"tapZ"`
}

// HolePos: 그림에 쓰는 위치. R 은 중심에서의 거리(반지름), Z 는 앞면에서의 깊이
type HolePos struct {
	Ok     bool      `json:"ok"`
	Angles []float64 `json:"angles"`
	R0     float64   `json:"r0"`
	R1     float64   `json:"r1"`
	Z0     float64   `json:"z0"`
	Z1     float64   `json:"z1"`
	Notes  []string  `json:"notes"`
	Errors []string  `json:"errors"`
}

type HoleView struct {
	Groups []HolePos `json:"groups"`
	Outer  float64   `json:"outer"` // 앞에서 봤을 때 가장 큰 지름
	Front  float64   `json:"front"` // 앞면 지름
	Bore   float64   `json:"bore"`  // 앞면 구멍 지름
	Errors []string  `json:"errors"`
}

type seg struct {
	g, i int
	a, b [3]float64
	r    float64 // 가장 굵은 반지름
	face bool
}

// segDist: 두 선분 사이의 가장 가까운 거리
func segDist(p, q seg) float64 {
	sub := func(a, b [3]float64) (o [3]float64) {
		for i := range o {
			o[i] = a[i] - b[i]
		}
		return
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	clamp := func(v float64) float64 { return math.Max(0, math.Min(1, v)) }
	u, v, w := sub(p.b, p.a), sub(q.b, q.a), sub(p.a, q.a)
	a, b, c, d, e := dot(u, u), dot(u, v), dot(v, v), dot(u, w), dot(v, w)
	s, den := 0.0, a*c-b*b
	if den > 1e-9 {
		s = clamp((b*e - c*d) / den)
	}
	t := (b*s + e) / c
	if t < 0 {
		t, s = 0, clamp(-d/a)
	} else if t > 1 {
		t, s = 1, clamp((b-d)/a)
	}
	var x [3]float64
	for i := range x {
		x[i] = w[i] + s*u[i] - t*v[i]
	}
	return math.Sqrt(dot(x, x))
}

// layoutHoles: f 는 2차라면 deriveOp2 를 마친 상태여야 한다
func layoutHoles(f *Form) (v HoleView) {
	v.Groups, v.Errors = []HolePos{}, []string{}
	out := func(z float64) float64 {
		d := outerAt(f, z)
		if f.op1 != nil && f.FinLen-z-0.5 >= 0 {
			d = math.Min(d, outerAt(f.op1, f.FinLen-z-0.5))
		}
		return d
	}
	in := func(z float64) float64 {
		d := innerAt(f, z)
		if f.op1 != nil && f.FinLen-z-0.5 >= 0 {
			d = math.Max(d, innerAt(f.op1, f.FinLen-z-0.5))
		}
		return d
	}
	length := total(f.OD)
	if f.op1 != nil {
		length = f.FinLen
	}
	v.Front, v.Bore = out(0), in(0)
	for z := 0.0; z < math.Min(length, 5000); z += 0.5 {
		v.Outer = math.Max(v.Outer, out(z))
	}
	if len(f.CHoles) > 12 {
		v.Errors = append(v.Errors, "홀 묶음은 12개까지 넣을 수 있습니다.")
		return
	}
	var all []seg
	for gi, h := range f.CHoles {
		p := HolePos{Angles: []float64{}, Notes: []string{}, Errors: []string{}}
		bad := func(s string, a ...any) { p.Errors = append(p.Errors, fmt.Sprintf(s, a...)) }
		note := func(s string, a ...any) { p.Notes = append(p.Notes, fmt.Sprintf(s, a...)) }
		face := h.Side != "od"
		// 위치
		if h.N != math.Trunc(h.N) || h.N < 1 || h.N > 36 {
			bad("개수는 1 ~ 36 사이 정수로 넣어 주세요.")
		}
		if math.Abs(h.Start) > 360 || h.Gap < 0 || h.Gap > 360 || h.Gap*(h.N-1) >= 360 {
			bad("각도가 한 바퀴(360도)를 넘습니다.")
		}
		if h.D <= 0 || h.Depth <= 0 {
			bad("드릴 지름과 깊이를 넣어 주세요.")
		}
		if face && h.PCD <= 0 {
			bad("홀 중심 원 지름(PCD)을 넣어 주세요. 가운데 구멍은 [안쪽] 단계에서 넣습니다.")
		}
		if !face && h.Z <= 0 {
			bad("앞면에서 홀 중심까지 거리를 넣어 주세요.")
		}
		if len(p.Errors) > 0 || length <= 0 {
			v.Groups = append(v.Groups, p)
			continue
		}
		p.Ok = true
		gap := h.Gap
		if gap == 0 {
			gap = 360 / h.N
		}
		for i := 0.0; i < h.N; i++ {
			a := math.Mod(h.Start+i*gap, 360)
			if a < 0 {
				a += 360
			}
			p.Angles = append(p.Angles, r3(a))
		}
		big := h.D
		if h.Tap {
			big = math.Max(big, h.M)
		}
		r := big / 2
		if face {
			p.R0, p.R1, p.Z0, p.Z1 = h.PCD/2, h.PCD/2, 0, h.Depth
			lo, hi := math.Inf(1), 0.0
			for z := 0.0; z < math.Min(h.Depth, length); z += 0.5 {
				lo, hi = math.Min(lo, out(z)), math.Max(hi, in(z))
			}
			if w := r3(lo/2 - h.PCD/2 - r); w <= 0 {
				bad("홀이 바깥 지름 밖으로 나갑니다. 원 지름(PCD)이나 깊이를 확인하세요.")
			} else if w < 1 {
				note("홀과 바깥 사이 살이 %smm로 얇습니다.", plain(w))
			}
			if w := r3(h.PCD/2 - r - hi/2); hi > 0 && w <= 0 {
				bad("홀이 가운데 구멍과 겹칩니다. 원 지름(PCD)을 확인하세요.")
			} else if hi > 0 && w < 1 {
				note("홀과 가운데 구멍 사이 살이 %smm로 얇습니다.", plain(w))
			}
			if h.Depth >= f.Stick {
				bad("홀 깊이가 척 밖으로 나온 길이보다 깊어 척이나 조에 닿습니다.")
			} else if h.Depth >= length {
				note("홀이 제품 끝까지 뚫립니다.")
			}
		} else {
			s := out(math.Max(0, h.Z-0.25))
			p.R0, p.R1, p.Z0, p.Z1 = s/2, s/2-h.Depth, h.Z, h.Z
			if h.Z-r < 0 || h.Z+r > length {
				bad("홀이 제품 앞뒤 끝을 벗어납니다. 거리를 확인하세요.")
			} else {
				if h.Z-r < 1 || length-h.Z-r < 1 {
					note("홀이 제품 끝에서 1mm도 떨어져 있지 않습니다.")
				}
				for z := h.Z - r; z < h.Z+r; z += 0.25 {
					if math.Abs(out(math.Min(z, math.Max(0, h.Z+r-0.5)))-s) > 0.01 {
						note("홀이 턱이나 홈, 테이퍼에 걸쳐 있습니다. 드릴이 미끄러질 수 있습니다.")
						break
					}
				}
			}
			if left := r3(f.Stick - h.Z - r); left < 5 {
				note("홀 가장자리에서 척까지 %smm입니다. 회전 공구 홀더가 척에 닿지 않는지 확인하세요.", plain(left))
			}
			if big >= s {
				bad("홀이 그 자리의 바깥 지름보다 큽니다.")
			}
			if h.Depth > s {
				bad("깊이가 그 자리의 바깥 지름(%s파이)보다 깊습니다.", plain(s))
			} else if b := in(math.Max(0, h.Z-0.25)); b > 0 && h.Depth >= (s-b)/2 {
				note("가운데 구멍까지 뚫립니다.")
				if h.Depth > (s+b)/2 {
					note("가운데 구멍을 지나 반대쪽 벽까지 파고듭니다.")
				}
			}
		}
		if h.Tap {
			switch {
			case h.M <= 0 || h.Pitch <= 0 || h.TapZ <= 0:
				bad("탭 지름, 피치, 깊이를 넣어 주세요.")
			case h.Pitch*3 > h.M:
				bad("탭 피치가 지름에 비해 너무 큽니다.")
			default:
				if h.D < h.M-1.0825*h.Pitch-0.05 || h.D > h.M-0.8*h.Pitch {
					bad("드릴 지름을 %s파이 정도로 바꿔 주세요.", plain(h.M-h.Pitch))
				}
				if h.TapZ > h.Depth {
					bad("탭 깊이가 드릴 깊이보다 깊습니다.")
				} else if need := math.Ceil((h.TapZ+0.3*h.D+2*h.Pitch)*10-1e-6) / 10; h.Depth < need {
					note("막힌 구멍이면 드릴 깊이를 %s 이상으로 해야 탭이 바닥에 닿지 않습니다.", plain(need))
				}
			}
		}
		for i, a := range p.Angles {
			s, c := math.Sincos(a * math.Pi / 180)
			all = append(all, seg{gi, i, [3]float64{p.R0 * s, p.R0 * c, p.Z0}, [3]float64{p.R1 * s, p.R1 * c, p.Z1}, r, face})
		}
		v.Groups = append(v.Groups, p)
	}
	// 홀끼리
	seen := map[[2]int]bool{}
	for i, p := range all {
		for _, q := range all[i+1:] {
			k := [2]int{p.g, q.g}
			if seen[k] {
				continue
			}
			w := r3(segDist(p, q) - p.r - q.r)
			if w >= 1 {
				continue
			}
			seen[k] = true
			who := "홀끼리"
			if p.g != q.g {
				who = fmt.Sprintf("%d번 묶음과", p.g+1)
			}
			t := &v.Groups[q.g]
			surf := r3(math.Sqrt(math.Pow(p.a[0]-q.a[0], 2)+math.Pow(p.a[1]-q.a[1], 2)+math.Pow(p.a[2]-q.a[2], 2)) - p.r - q.r)
			switch {
			case w > 0:
				t.Notes = append(t.Notes, fmt.Sprintf("%s 사이 살이 %smm로 얇습니다.", who, plain(w)))
			case p.face == q.face && surf <= 0:
				t.Errors = append(t.Errors, fmt.Sprintf("%s 겹칩니다. 개수나 간격을 확인하세요.", who))
			default:
				t.Notes = append(t.Notes, fmt.Sprintf("%s 제품 안에서 서로 만납니다. 도면과 맞는지 확인하세요.", who))
			}
		}
	}
	return
}
