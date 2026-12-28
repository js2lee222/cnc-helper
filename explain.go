package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// 코드를 읽어 "어떤 공구로 무엇을 하는지" 순서대로 풀어 쓴다. 화면에만 보여 준다.
// 손으로 고친 코드도 맞게 보이도록 값은 치수 양식이 아니라 코드에서 읽는다.

type CodeStep struct {
	From   int    `json:"from"` // 첫 줄 (0부터)
	To     int    `json:"to"`   // 마지막 줄 다음
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Tool   int    `json:"tool"`
}

var (
	reNote   = regexp.MustCompile(`\([^)]*\)`)
	reWord   = regexp.MustCompile(`([A-Z])(-?\d*\.?\d+|-?\d+\.)`)
	reThread = regexp.MustCompile(`^(ID THREAD|THREAD|TAP) M([\d.]+) P([\d.]+)$`)
	reHead   = regexp.MustCompile(`^(STOCK D|OP2 AFTER|C-AXIS HOLES)`)
	reSized  = regexp.MustCompile(`^(DRILL D|GROOVE W|CUT OFF W)([\d.]+)$`)
)

// labelKo: 이 프로그램이 붙이는 괄호 이름. 모르는 이름이면 ""
func labelKo(c string) (title, kind string) {
	switch c {
	case "FACE / OD ROUGH":
		return "앞면 · 바깥 황삭", "rough"
	case "CENTER DRILL":
		return "센터드릴", "drill"
	case "ID BORING":
		return "안쪽 보링", "bore"
	case "OD FINISH":
		return "바깥 정삭", "finish"
	}
	t := func(s string) string { return strings.TrimSuffix(s, ".") }
	if m := reThread.FindStringSubmatch(c); m != nil {
		name := map[string]string{"ID THREAD": "안쪽 나사", "THREAD": "바깥 나사", "TAP": "탭"}[m[1]]
		return fmt.Sprintf("%s M%s×%s", name, t(m[2]), t(m[3])), "thread"
	}
	if m := reSized.FindStringSubmatch(c); m != nil {
		switch m[1] {
		case "DRILL D":
			return "드릴 " + t(m[2]) + "파이", "drill"
		case "GROOVE W":
			return "홈 (바이트 폭 " + t(m[2]) + "mm)", "groove"
		}
		return "절단 (바이트 폭 " + t(m[2]) + "mm)", "cut"
	}
	return "", ""
}

func explain(code string) []CodeStep {
	type state struct {
		CodeStep
		kind, note      string
		passes          int
		speed, cycle    string
		minZ, endX      float64
		feed, thZ       float64
		thread, roughed bool
		bottoms         []float64
	}
	var all []*state
	var c *state
	start := func(line int, title, kind string) {
		c = &state{CodeStep: CodeStep{From: line, Title: title}, kind: kind}
		all = append(all, c)
	}
	lines := strings.Split(strings.ReplaceAll(code, "\r", ""), "\n")
	lastNote, noteLine := "", -1
	for i, raw := range lines {
		raw = strings.ToUpper(strings.TrimSpace(raw))
		for _, m := range reNote.FindAllString(raw, -1) {
			txt := strings.TrimSpace(strings.Trim(m, "()"))
			if t, k := labelKo(txt); t != "" {
				start(i, t, k)
				lastNote = ""
			} else if !strings.HasPrefix(raw, "O") && !reHead.MatchString(txt) {
				lastNote, noteLine = txt, i
			}
		}
		w := map[byte]float64{}
		gs, ms := map[int]bool{}, map[int]bool{}
		sText := ""
		for _, m := range reWord.FindAllStringSubmatch(strings.ReplaceAll(reNote.ReplaceAllString(raw, ""), " ", ""), -1) {
			v, err := strconv.ParseFloat(m[2], 64)
			if err != nil {
				continue
			}
			switch m[1] {
			case "G":
				gs[int(v)] = true
			case "M":
				ms[int(v)] = true
			case "T":
				tool := int(v) / 100
				if v < 100 {
					tool = int(v)
				} else if int(v)%100 == 0 { // 보정 취소
					continue
				}
				if c == nil || c.Tool != 0 && c.Tool != tool {
					from, title := i, "공구 작업"
					if lastNote != "" && i-noteLine <= 6 {
						from, title = noteLine, lastNote
					}
					start(from, title, "")
				}
				c.Tool = tool
				lastNote = ""
			case "S":
				sText = strconv.Itoa(int(v))
				w['S'] = v
			default:
				w[m[1][0]] = v
			}
		}
		if c == nil {
			continue
		}
		c.To = i + 1
		if sText != "" && c.speed == "" && !gs[50] {
			if gs[96] {
				c.speed = "절삭 속도 " + sText + "m/분"
			} else if gs[97] || gs[29] || ms[29] || ms[3] || ms[4] {
				c.speed = sText + "회전"
			}
		}
		x, hasX := w['X']
		z, hasZ := w['Z']
		if gs[28] || gs[53] || gs[50] || gs[30] {
			continue
		}
		if hasZ {
			c.minZ = math.Min(c.minZ, z)
		}
		switch {
		case gs[92] && hasX && hasZ && w['F'] > 0, gs[76] && hasX && hasZ:
			c.thread, c.endX, c.thZ, c.feed = true, x, z, w['F']
			c.cycle = "G92"
			c.passes = 1
			if gs[76] {
				c.cycle, c.passes = "G76", 0
			}
		case c.thread && c.cycle == "G92" && hasX && len(gs) == 0:
			c.passes++
			c.endX = x
		case gs[84] && hasZ:
			c.cycle, c.thZ, c.feed = "G84", z, w['F']
		case gs[71]:
			c.roughed = true
		case gs[70]:
			c.note = "다듬기"
		case gs[1] && hasX && (c.kind == "groove" || c.kind == "cut"):
			if len(c.bottoms) == 0 || c.bottoms[len(c.bottoms)-1] != x {
				c.bottoms = append(c.bottoms, x)
			}
		}
		if len(gs) > 0 && !gs[92] && c.cycle == "G92" {
			c.thread = false
		}
	}
	out := []CodeStep{}
	for _, c := range all {
		var d []string
		add := func(s string, a ...any) { d = append(d, fmt.Sprintf(s, a...)) }
		if c.Tool > 0 {
			add("%d번 공구", c.Tool)
		}
		if c.speed != "" {
			add("%s", c.speed)
		}
		depth := plain(-c.minZ)
		switch {
		case c.cycle == "G92":
			add("G92로 %d번에 나눠 X%s까지", c.passes, plain(c.endX))
			add("Z%s까지, 피치 %s", plain(c.thZ), plain(c.feed))
		case c.cycle == "G76":
			add("G76으로 X%s까지", plain(c.endX))
			add("Z%s까지, 피치 %s", plain(c.thZ), plain(c.feed))
		case c.cycle == "G84":
			add("G84로 깊이 %smm, 피치 %s", plain(-c.thZ), plain(c.feed))
		case c.kind == "groove" && len(c.bottoms) > 0:
			seen, l := map[float64]bool{}, []string{}
			for _, b := range c.bottoms {
				if !seen[b] {
					seen[b] = true
					l = append(l, plain(b))
				}
			}
			add("바닥 지름 %s", strings.Join(l, ", "))
			add("가장 깊은 위치 Z-%s", depth)
		case c.kind == "cut":
			add("Z-%s 자리에서 자르기", depth)
		case c.kind == "bore" && c.roughed && c.note != "":
			add("거칠게 깎고 다듬기, 깊이 %smm", depth)
		case c.kind == "finish":
			add("황삭한 모양을 따라 다듬기")
		case c.minZ < 0:
			add("앞면에서 %smm까지", depth)
		}
		c.Detail = strings.Join(d, " · ")
		out = append(out, c.CodeStep)
	}
	return out
}
