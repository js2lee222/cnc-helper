package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
)

const (
	dc1 = 0x11 // 보내도 됨
	dc2 = 0x12
	dc3 = 0x13 // 멈춰
	dc4 = 0x14
)

type Job struct {
	mu      sync.Mutex
	Machine int    `json:"machine"`
	Kind    string `json:"kind"`  // send / recv
	State   string `json:"state"` // wait run done error
	Msg     string `json:"msg"`
	Pct     int    `json:"pct"`
	Title   string `json:"title"`
	Seq     int64  `json:"seq"`
	cancel  context.CancelFunc
	force   atomic.Bool
}

func (j *Job) set(state, msg string, pct int) {
	j.mu.Lock()
	j.State, j.Msg, j.Pct = state, msg, pct
	j.mu.Unlock()
}
func (j *Job) active() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.State == "wait" || j.State == "run"
}

type port interface {
	Read([]byte) (int, error) // 시간 초과면 0,nil
	Write([]byte) (int, error)
	Close() error
}

func openPort(m Machine) (port, error) {
	if m.Port == "" {
		return nil, errors.New("설정에서 이 기계의 연결 포트(COM 번호)를 골라 주세요")
	}
	if m.Port == "SIM" {
		return &simPort{start: time.Now()}, nil
	}
	mode := &serial.Mode{BaudRate: m.Baud, DataBits: 7, Parity: serial.EvenParity, StopBits: serial.TwoStopBits}
	if m.Bits == 8 {
		mode.DataBits, mode.Parity = 8, serial.NoParity
	}
	if m.Stop == 1 {
		mode.StopBits = serial.OneStopBit
	}
	p, err := serial.Open(m.Port, mode)
	if err != nil {
		return nil, fmt.Errorf("%s 포트를 열 수 없습니다. 케이블(USB)이 꽂혀 있는지, 다른 통신 프로그램이 켜져 있지 않은지 확인하세요 (%v)", m.Port, err)
	}
	p.SetReadTimeout(20 * time.Millisecond)
	p.ResetInputBuffer()
	return p, nil
}

// 연습용 가짜 기계: 3초 뒤 READ를 누른 것처럼 동작
type simPort struct {
	start time.Time
	sent  bool
}

func (s *simPort) Read(b []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	if !s.sent && time.Since(s.start) > 3*time.Second {
		s.sent = true
		b[0] = dc1
		return 1, nil
	}
	return 0, nil
}
func (s *simPort) Write(b []byte) (int, error) { return len(b), nil }
func (s *simPort) Close() error                { return nil }

var errCancel = errors.New("취소했습니다")

func charTime(m Machine) time.Duration {
	bits := 1 + 7 + 1 + 2
	if m.Bits == 8 {
		bits = 1 + 8 + 2
	}
	if m.Stop == 1 {
		bits--
	}
	return time.Duration(float64(time.Second) * float64(bits) / float64(m.Baud))
}

func sendProgram(ctx context.Context, j *Job, m Machine, text string, startWait, stallWait time.Duration) error {
	p, err := openPort(m)
	if err != nil {
		return err
	}
	defer p.Close()

	var goSig, hold atomic.Bool
	readErr := make(chan error, 1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		b := make([]byte, 64)
		for {
			select {
			case <-stop:
				return
			default:
			}
			c, err := p.Read(b)
			if err != nil {
				readErr <- err
				return
			}
			for _, x := range b[:c] {
				switch x & 0x7f {
				case dc1:
					hold.Store(false)
					goSig.Store(true)
				case dc3:
					hold.Store(true)
				}
			}
		}
	}()
	defer wg.Wait()
	defer close(stop)

	check := func() error {
		select {
		case <-ctx.Done():
			return errCancel
		case e := <-readErr:
			return fmt.Errorf("케이블 연결이 끊어졌습니다 (%v)", e)
		default:
			return nil
		}
	}
	if m.WaitReady {
		j.set("wait", "기계에서 READ → EXEC 를 눌러 주세요", 0)
		t := time.Now()
		for !goSig.Load() && !j.force.Load() {
			if err := check(); err != nil {
				return err
			}
			if time.Since(t) > startWait {
				return errors.New("기계가 준비되지 않아 멈췄습니다. 아무것도 보내지 않았습니다")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	j.set("run", "보내는 중입니다. 기계를 만지지 마세요", 0)

	// 기계가 '멈춰'(DC3)를 보내면 10글자 안에 멈춰야 한다. 윈도우/USB 버퍼에
	// 글자가 쌓이지 않도록 실제 통신 속도에 맞춰 조금씩만 넘긴다.
	const chunk = 2
	ct := charTime(m)
	data := []byte(text)
	next := time.Now()
	for i := 0; i < len(data); {
		if err := check(); err != nil {
			return err
		}
		if hold.Load() {
			if i >= len(strings.TrimRight(text, "\n")) {
				break // 마지막 % 뒤의 줄바꿈만 남음
			}
			t := time.Now()
			for hold.Load() {
				if err := check(); err != nil {
					return err
				}
				if time.Since(t) > stallWait {
					return errors.New("기계가 중간에 받기를 멈췄습니다. 기계 화면의 알람을 확인하세요. 기계에 들어간 프로그램은 완전하지 않으니 지우고 다시 보내세요")
				}
				time.Sleep(2 * time.Millisecond)
			}
			next = time.Now()
		}
		e := min(i+chunk, len(data))
		for i < e {
			c, err := p.Write(data[i:e])
			if err != nil {
				return fmt.Errorf("보내다가 끊어졌습니다. 기계에 들어간 프로그램은 지우고 다시 보내세요 (%v)", err)
			}
			i += c
		}
		j.set("run", "보내는 중입니다. 기계를 만지지 마세요", i*100/len(data))
		next = next.Add(ct * chunk)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else {
			next = time.Now()
		}
	}
	time.Sleep(300 * time.Millisecond)
	return nil
}

func recvProgram(ctx context.Context, j *Job, m Machine, startWait, idle time.Duration) (string, error) {
	if m.Port == "SIM" {
		time.Sleep(2 * time.Second)
		return "%\nO0777(SAMPLE)\nG28 U0.\nT0101\nM30\n%\n", nil
	}
	p, err := openPort(m)
	if err != nil {
		return "", err
	}
	defer p.Close()
	j.set("wait", "기계에서 PUNCH → EXEC 를 눌러 주세요", 0)
	var buf strings.Builder
	b := make([]byte, 256)
	t := time.Now()
	pct := 0
	for {
		select {
		case <-ctx.Done():
			return "", errCancel
		default:
		}
		c, err := p.Read(b)
		if err != nil {
			return "", fmt.Errorf("케이블 연결이 끊어졌습니다 (%v)", err)
		}
		end := false
		for _, x := range b[:c] {
			x &= 0x7f
			switch {
			case x == '%':
				pct++
				buf.WriteByte(x)
			case x == '\n' || x >= 32 && x < 127:
				buf.WriteByte(x)
			case x == dc4 && buf.Len() > 0:
				end = true
			}
		}
		if c > 0 {
			t = time.Now()
			j.set("run", fmt.Sprintf("받는 중입니다 (%d글자)", buf.Len()), 50)
		}
		if pct >= 2 && (end || time.Since(t) > time.Second) {
			return buf.String(), nil
		}
		limit := startWait
		if buf.Len() > 0 {
			limit = idle
		}
		if time.Since(t) > limit {
			if buf.Len() > 0 {
				return "", errors.New("프로그램이 끝까지 오지 않았습니다. 저장하지 않았으니 다시 해 주세요")
			}
			return "", errors.New("기계에서 아무것도 오지 않아 멈췄습니다")
		}
	}
}
