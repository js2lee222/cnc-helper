package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// 만든 코드를 한 줄씩 따라가 보는 안전 확인.
// 치수 양식이 아니라 코드에 적힌 X·Z 를 읽어서 소재를 깎아 보고,
// 급이송이 소재를 지나거나 척에 다가가거나 완성 치수가 다르면 알려 준다.
// 급이송은 두 축이 따로 움직일 수 있으므로 시작점과 끝점이 만드는 네모 전체를 본다.

const (
	simStep  = 0.1
	chuckGap = 3.0 // 공구 끝이 조 끝에 이보다 가까워지면 안 된다
)

var (
	reAxis  = regexp.MustCompile(`([XZR])(-?\d*\.?\d+|-?\d+\.)`)
	reG     = regexp.MustCompile(`G0*(\d+)`)
	reBlock = regexp.MustCompile(`P(\d+) ?Q(\d+)`)
	reSeqN  = regexp.MustCompile(`^N(\d+) ?`)
)

type simPt struct{ x, z float64 }
type sim struct {
	f       *Form
	out, in []float64 // 깊이 순서로 simStep 칸마다 남은 바깥/안쪽 지름
	bad     []string
	seen    map[string]bool
}

func (s *sim) z(i int) float64   { return s.f.Face - (float64(i)+.5)*simStep }
func (s *sim) idx(z float64) int { return int(math.Round((s.f.Face - z) / simStep)) }
func (s *sim) say(line int, key, msg string) {
	if !s.seen[key] {
		s.seen[key] = true
		s.bad = append(s.bad, fmt.Sprintf("%d번째 줄: %s", line, msg))
	}
}

// hit: 두 점이 만드는 네모가 남은 소재와 겹치는가. w 는 바이트 폭(앞쪽으로)
func (s *sim) hit(a, b simPt, w float64) bool {
	const e = 0.02
	lo, hi := math.Min(a.x, b.x)+e, math.Max(a.x, b.x)-e
	if hi < lo {
		lo, hi = (lo+hi)/2, (lo+hi)/2
	}
	for i := max(0, s.idx(math.Max(a.z, b.z)+w)); i < min(len(s.out), s.idx(math.Min(a.z, b.z))); i++ {
		o, h := s.out[i]-e, s.in[i]+e
		if o <= h {
			continue
		}
		// 중심을 지나 반대쪽(X 음수)에 있어도 같은 소재다. 구멍이 없으면 중심도 소재
		if lo < o && hi > h || lo < -h && hi > -o || s.in[i] < 0.01 && lo <= 0 && hi >= 0 {
			return true
		}
	}
	return false
}

// path: G71/G70 의 모양 줄(N..~N..)을 점으로 바꾼다. 원호는 잘게 나눈다
func simPath(ls []string, from simPt) (o []simPt) {
	p, g := from, 0
	o = append(o, p)
	for _, l := range ls {
		if m := reG.FindStringSubmatch(l); m != nil {
			g, _ = strconv.Atoi(m[1])
		}
		q, r := p, 0.0
		for _, a := range reAxis.FindAllStringSubmatch(reSeqN.ReplaceAllString(l, ""), -1) {
			v, _ := strconv.ParseFloat(a[2], 64)
			switch a[1] {
			case "X":
				q.x = v
			case "Z":
				q.z = v
			case "R":
				r = v
			}
		}
		if (g == 2 || g == 3) && r > 0 {
			// 반지름 좌표에서 중심을 구한다. G03 은 +Z→-Z 로 갈 때 볼록(바깥쪽)
			x1, x2, z1, z2 := p.x/2, q.x/2, p.z, q.z
			dx, dz := x2-x1, z2-z1
			d := math.Hypot(dx, dz)
			h := math.Sqrt(math.Max(0, r*r-d*d/4))
			sg := -1.0
			if g == 2 {
				sg = 1
			}
			cx, cz := (x1+x2)/2-sg*h*dz/d, (z1+z2)/2+sg*h*dx/d
			a1, a2 := math.Atan2(x1-cx, z1-cz), math.Atan2(x2-cx, z2-cz)
			for a2-a1 > math.Pi {
				a2 -= 2 * math.Pi
			}
			for a2-a1 < -math.Pi {
				a2 += 2 * math.Pi
			}
			for k := 1; k < 16; k++ {
				t := a1 + (a2-a1)*float64(k)/16
				o = append(o, simPt{2 * (cx + r*math.Sin(t)), cz + r*math.Cos(t)})
			}
		}
		p = q
		o = append(o, p)
	}
	return
}

// carve: 지나간 길을 따라 소재를 깎는다. sign +1 바깥, -1 안쪽. left 는 남기는 양(지름)
func (s *sim) carve(ps []simPt, sign, left float64) {
	for k := 1; k < len(ps); k++ {
		a, b := ps[k-1], ps[k]
		if a.z-b.z < 1e-9 {
			continue
		}
		for i := max(0, s.idx(a.z)); i < min(len(s.out), s.idx(b.z)); i++ {
			d := a.x + (b.x-a.x)*(a.z-s.z(i))/(a.z-b.z)
			if sign > 0 {
				s.out[i] = math.Min(s.out[i], d+left)
			} else {
				s.in[i] = math.Max(s.in[i], d-left)
			}
		}
	}
}

func simulate(code string, f *Form, m Machine) []string {
	if f.Stock <= 0 || f.Stick <= 0 || !strings.Contains(code, "(FACE / OD ROUGH)") {
		return nil
	}
	s := &sim{f: f, seen: map[string]bool{}}
	depth := math.Min(2000, math.Max(f.Stick, math.Max(f.DrillZ, total(f.ID)))+f.Face+30)
	for i := 0; i < int(depth/simStep); i++ {
		h := 0.0
		if a := f.op1; a != nil { // 1차에서 뚫린 구멍. 나사산은 치지 않는다
			b := *a
			b.IDThreads, b.TapOn = nil, false
			d := math.Max(0, f.FinLen+s.z(i))
			if h = innerAt(&b, d); d > total(b.ID) {
				h = coneAt(&b, d)
			}
		}
		s.out, s.in = append(s.out, f.Stock), append(s.in, h)
	}
	const far = 1e4
	p, g, sect, width := simPt{far, far}, 0, "", 0.0
	startX := 0.0 // 안쪽 공구가 구멍에 들어갈 때의 X: 몸통이 지나갈 자리
	ls := strings.Split(code, "\n")
	inside := func() bool { return strings.HasPrefix(sect, "ID ") }
	onAxis := func() bool {
		return strings.HasPrefix(sect, "DRILL") || strings.HasPrefix(sect, "CENTER") || strings.HasPrefix(sect, "TAP")
	}
	reach := func(ln int, x, z float64) {
		if !inside() && !onAxis() && z < -f.Stick+chuckGap-1e-6 {
			s.say(ln, "chuck", fmt.Sprintf("공구가 척에 너무 가까이 갑니다(Z%s, 조 끝은 Z-%s).", plain(z), plain(f.Stick)))
		}
		if inside() {
			for i := 0; i < min(len(s.in), s.idx(z)); i++ {
				if s.in[i] < startX-0.05 && s.out[i] > s.in[i] {
					s.say(ln, "bar", fmt.Sprintf("안쪽 공구가 구멍 바닥이나 좁은 곳에 닿습니다(Z%s).", plain(r3(s.z(i)))))
					break
				}
			}
		}
	}
	skip := 0
	for i, raw := range ls {
		if skip > 0 {
			skip--
			continue
		}
		ln, l := i+1, strings.TrimSpace(raw)
		if strings.HasPrefix(l, "(") {
			if c := strings.Trim(l, "()"); !reHead.MatchString(c) {
				sect, width = c, 0
				if strings.HasPrefix(c, "GROOVE") {
					width = m.GrooveW
				} else if strings.HasPrefix(c, "CUT OFF") {
					width = m.CutW
				}
			}
			continue
		}
		l = strings.TrimSpace(reNote.ReplaceAllString(l, ""))
		if strings.HasPrefix(l, "O") || strings.HasPrefix(l, "%") || l == "" {
			continue
		}
		rapid := func(q simPt) {
			if s.hit(p, q, width) {
				s.say(ln, "rapid"+sect, fmt.Sprintf("「%s」 급이송이 소재를 지나갑니다.", l))
			}
			reach(ln, q.x, q.z)
			p = q
		}
		if strings.HasPrefix(l, "G28") {
			q := p
			if strings.Contains(l, "U") {
				q.x = far
			}
			if strings.Contains(l, "W") {
				q.z = far
			}
			rapid(q)
			continue
		}
		if b := reBlock.FindStringSubmatch(l); b != nil && (strings.HasPrefix(l, "G71") || strings.HasPrefix(l, "G70")) {
			from, to := -1, -1
			for k, x := range ls {
				if n := reSeqN.FindStringSubmatch(strings.TrimSpace(x)); n != nil {
					if n[1] == b[1] {
						from = k
					}
					if n[1] == b[2] {
						to = k
					}
				}
			}
			if from < 0 || to < from {
				s.say(ln, "pq"+l, "「"+l+"」 가 가리키는 N 줄이 없습니다.")
				continue
			}
			ps := simPath(ls[from:to+1], p)
			sign, left := 1.0, 0.0
			if inside() {
				sign = -1
				startX = p.x
			}
			if strings.HasPrefix(l, "G71") {
				left = 0.4
				skip = to - i
			}
			if s.hit(p, ps[1], 0) {
				s.say(ln, "cycle"+sect, "「"+l+"」 시작할 때 급이송이 소재를 지나갑니다.")
			}
			for k := 2; k < len(ps); k++ {
				if sign*(ps[k].x-ps[k-1].x) < -1e-3 || ps[k].z > ps[k-1].z+1e-3 {
					s.say(ln, "mono"+sect, "모양이 한쪽 방향으로만 커지지 않아 G71 로 깎을 수 없습니다.")
				}
			}
			low := 0.0
			for _, x := range ps {
				low = math.Min(low, x.z)
			}
			reach(ln, p.x, low) // 깎기 전에 본다: 몸통이 지나갈 자리가 비어 있는가
			s.carve(ps, sign, left)
			if s.hit(ps[len(ps)-1], p, 0) {
				s.say(ln, "back"+sect, "「"+l+"」 끝나고 되돌아올 때 소재를 지나갑니다.")
			}
			continue
		}
		if gm := reG.FindStringSubmatch(l); gm != nil {
			switch v, _ := strconv.Atoi(gm[1]); v {
			case 0, 1, 74, 76, 84, 92:
				g = v
			case 4, 50, 71, 70, 21, 80:
				continue
			}
		}
		q, moved := p, false
		for _, a := range reAxis.FindAllStringSubmatch(l, -1) {
			v, _ := strconv.ParseFloat(a[2], 64)
			if a[1] == "X" {
				q.x, moved = v, true
			} else if a[1] == "Z" {
				q.z, moved = v, true
			}
		}
		if !moved {
			continue
		}
		switch g {
		case 0:
			rapid(q)
			if inside() {
				startX = p.x
			}
		case 1:
			if strings.HasPrefix(sect, "FACE") {
				for k := 0; k < min(len(s.out), s.idx(q.z)); k++ {
					s.out[k] = 0
				}
			}
			if strings.HasPrefix(sect, "CENTER") {
				for k := max(0, s.idx(p.z)); k < min(len(s.in), s.idx(q.z)); k++ {
					s.in[k] = math.Max(s.in[k], 1)
				}
			}
			if width > 0 {
				for k := max(0, s.idx(q.z+width)); k < min(len(s.out), s.idx(q.z)); k++ {
					s.out[k] = math.Min(s.out[k], math.Max(0, q.x))
				}
				if strings.HasPrefix(sect, "CUT OFF") {
					cut := false
					for k := max(0, s.idx(q.z+width)); k < min(len(s.out), s.idx(q.z)); k++ {
						cut = cut || s.out[k] <= s.in[k]+0.1
					}
					if !cut {
						s.say(ln, "cut", "제품이 끝까지 잘리지 않습니다.")
					}
				}
			}
			reach(ln, q.x, q.z)
			p = q
		case 74:
			for k := range s.in {
				s.in[k] = math.Max(s.in[k], math.Max(0, math.Min(f.DrillD, (s.z(k)-q.z)/0.3)))
			}
		case 92, 76: // 시작점 X 로 되돌아온다
			if s.hit(p, simPt{p.x, q.z}, 0) {
				s.say(ln, "thread"+sect, "나사를 깎고 되돌아오는 길이 소재를 지나갑니다.")
			}
			reach(ln, p.x, q.z)
		}
	}
	s.shape()
	return s.bad
}

// coneAt: 드릴 끝 원뿔까지 친 구멍 지름
func coneAt(f *Form, z float64) float64 {
	if !f.DrillOn {
		return 0
	}
	return math.Max(0, math.Min(f.DrillD, (f.DrillZ-z)/0.3))
}

// shape: 다 깎은 모양이 넣은 치수와 같은가. 칸마다 모서리를 뺀 가운데를 본다
func (s *sim) shape() {
	look := func(ss []Section, got []float64, what string) {
		z := 0.0
		for i, c := range ss {
			a, b := z, z+c.Len-c.Ri
			if c.CType != "" {
				a += c.C
			}
			z += c.Len
			mid := (a + b) / 2
			k := s.idx(-mid)
			skip := b-a < 1 || k >= len(got)
			for _, g := range s.f.Grooves {
				skip = skip || what == "바깥" && mid > g.Z-0.5 && mid < g.Z+g.W+0.5
			}
			if skip {
				continue
			}
			want := c.D
			if c.D2 > 0 {
				want += (c.D2 - c.D) * (mid - (z - c.Len)) / c.Len
			}
			if math.Abs(got[k]-want) > 0.05+math.Abs(want-c.D)*0.1 {
				s.bad = append(s.bad, fmt.Sprintf("다 깎은 모양이 넣은 치수와 다릅니다. %s %d번째 칸이 %s파이여야 하는데 코드로는 %s파이가 됩니다.", what, i+1, plain(want), plain(r3(got[k]))))
			}
		}
	}
	look(s.f.OD, s.out, "바깥")
	look(s.f.ID, s.in, "안쪽")
}
