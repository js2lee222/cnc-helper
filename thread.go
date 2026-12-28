package main

import (
	"fmt"
	"math"
)

const (
	hOut = 0.6134 // 바깥 나사산 높이 = hOut × 피치
	hIn  = 0.5413 // 안쪽 나사산 높이
)

// autoCuts: G92 로 한 번씩 깎는 X 치수. from(깎기 전 지름) 에서 to(최종) 까지
// 갈수록 얕게 들어가고, 마지막은 같은 치수로 한 번 더 지나간다.
func autoCuts(from, to, pitch float64) (xs []float64) {
	sum, dir := math.Abs(from-to), 1.0
	if to < from {
		dir = -1
	}
	if sum <= 0 || pitch <= 0 {
		return nil
	}
	at := func(v float64) { xs = append(xs, r3(from+dir*v)) }
	if pitch <= 1.75 {
		c := 0.5
		if pitch < 1 {
			c = 0.3
		} else if pitch < 1.5 {
			c = 0.4
		}
		done, twos := 0.0, 0
		for sum-done > c+1e-6 {
			done += c
			at(done)
			if c > 0.2+1e-6 {
				c = r3(c - 0.1)
			} else if twos++; twos >= 2 {
				c = 0.15
			}
		}
	} else {
		k := math.Ceil(4 * pitch)
		if pitch > 3 {
			k = math.Ceil(6 + 2*pitch)
		}
		for i := 1.0; i < k; i++ {
			at(math.Round(sum*math.Pow(i/k, 0.65)*20) / 20)
		}
	}
	at(sum)
	at(sum)
	return
}

// checkCuts: 손으로 고친 절입표 확인
func checkCuts(xs []float64, from, to, pitch float64, name string) string {
	dir := 1.0
	if to < from {
		dir = -1
	}
	prev := from
	for i, x := range xs {
		c := dir * (x - prev)
		switch {
		case x <= 0 || i == 0 && c <= 0:
			return fmt.Sprintf("%s: 깎는 순서 1번 치수가 맞지 않습니다. 나사 치수를 바꾸셨다면 [자동으로]를 누르세요.", name)
		case c < -1e-6:
			return fmt.Sprintf("%s: 깎는 순서 %d번이 앞 치수보다 되돌아갑니다.", name, i+1)
		case c > 1.2+1e-6:
			return fmt.Sprintf("%s: 깎는 순서 %d번에서 한 번에 너무 많이(지름 %smm) 깎습니다.", name, i+1, plain(c))
		}
		prev = x
	}
	if math.Abs(prev-to) > 0.25*pitch {
		return fmt.Sprintf("%s: 마지막 치수(%s)가 계산값(%s)과 많이 다릅니다. 나사 치수를 바꾸셨다면 [자동으로]를 누르세요.", name, plain(prev), plain(to))
	}
	return ""
}

func outerRoot(d, pitch float64) float64 { return r3(d - 2*hOut*pitch) }

// g92: 첫 줄에만 G92 Z F 를 쓰고 다음부터는 X 만 쓴다
func g92(xs []float64, z, pitch float64) (o []string) {
	for i, x := range xs {
		if i == 0 {
			o = append(o, fmt.Sprintf("G92 X%s Z%s F%s", n(x), zneg(z), n(pitch)))
		} else {
			o = append(o, "X"+n(x))
		}
	}
	return
}
