package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
	"rsc.io/qr"
)

//go:embed web
var webFS embed.FS

const listenPort = "8787"

type Machine struct {
	Name       string          `json:"name"`
	Kind       string          `json:"kind"` // turn / turnmill
	Port       string          `json:"port"`
	Baud       int             `json:"baud"`
	Bits       int             `json:"bits"`
	Stop       int             `json:"stop"`
	WaitReady  bool            `json:"waitReady"`
	MaxRPM     float64         `json:"maxRpm"`
	Home       string          `json:"home"`
	ThreadMode string          `json:"threadMode"` // "" = G92, g76
	TapMode    string          `json:"tapMode"`    // "" 미정, rigid, float
	RigidM     int             `json:"rigidM"`     // 리지드 탭 M코드 (0 = 29)
	NoseComp   bool            `json:"noseComp"`
	Checked    bool            `json:"checked"` // 사람이 실제 기계와 맞는지 확인했다
	GrooveW    float64         `json:"grooveW"`
	CutW       float64         `json:"cutW"`
	Tools      map[string]Tool `json:"tools"`
}
type Config struct {
	Pin      string    `json:"pin"`
	Token    string    `json:"token"`
	Machines []Machine `json:"machines"`
}
type Program struct {
	ID       string    `json:"id"`
	Num      int       `json:"num"`
	Title    string    `json:"title"`
	Code     string    `json:"code"`
	Form     *Form     `json:"form,omitempty"`
	Machine  int       `json:"machine"`
	Source   string    `json:"source"`
	FirstID  string    `json:"firstId,omitempty"`  // 2차일 때 1차 프로그램 ID
	FirstSig string    `json:"firstSig,omitempty"` // 2차를 만들 때의 1차 모양
	Stale    bool      `json:"stale,omitempty"`    // 목록 응답에만 씀: 1차가 그 뒤 바뀜
	Updated  time.Time `json:"updated"`
}

type App struct {
	mu       sync.Mutex
	dir      string
	cfg      Config
	jobs     map[int]*Job
	seq      int64
	fails    int
	until    time.Time
	quit     chan struct{}
	updating bool
	latest   *Release
	latestAt time.Time
}

func randHex(k int) string {
	b := make([]byte, k)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func writeFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func newApp(dir string) (*App, error) {
	for _, d := range []string{"programs", "trash"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return nil, err
		}
	}
	a := &App{dir: dir, jobs: map[int]*Job{}, quit: make(chan struct{})}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err == nil {
		// 설정이 깨졌을 때 조용히 덮어쓰지 않는다
		if err = json.Unmarshal(b, &a.cfg); err != nil {
			return nil, fmt.Errorf("settings.json 파일이 손상되었습니다: %w", err)
		}
		// 예전 설정에는 내경 나사·탭 공구가 없다. 번호는 짐작하지 않고 0(미지정)으로 둔다
		for i := range a.cfg.Machines {
			m := &a.cfg.Machines[i]
			if m.Tools == nil {
				m.Tools = map[string]Tool{}
			}
			for _, k := range []string{"idthread", "tap"} {
				if _, ok := m.Tools[k]; !ok {
					m.Tools[k] = Tool{0, "M03"}
				}
			}
		}
		return a, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	x, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	a.cfg = Config{Pin: fmt.Sprintf("%06d", x), Token: randHex(24)}
	for i := 1; i <= 6; i++ {
		tools := map[string]Tool{}
		for k, key := range []string{"rough", "finish", "groove", "thread", "center", "drill", "bore", "cut", "idthread", "tap"} {
			tools[key] = Tool{k + 1, "M03"}
		}
		a.cfg.Machines = append(a.cfg.Machines, Machine{Name: fmt.Sprintf("%d호기", i), Kind: "turn", Baud: 4800, Bits: 7, Stop: 2,
			WaitReady: true, MaxRPM: 2000, Home: "G28 U0.\nG28 W0.", GrooveW: 3, CutW: 3, Tools: tools})
	}
	return a, a.saveCfg()
}
func (a *App) saveCfg() error { return writeFile(filepath.Join(a.dir, "settings.json"), a.cfg) }

var reID = regexp.MustCompile(`^[0-9a-f]{16}$`)

func (a *App) progPath(id string) string { return filepath.Join(a.dir, "programs", id+".json") }
func (a *App) load(id string) (p Program, err error) {
	if !reID.MatchString(id) {
		return p, fmt.Errorf("프로그램을 찾을 수 없습니다")
	}
	b, err := os.ReadFile(a.progPath(id))
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	return
}
func (a *App) store(p *Program) error {
	if p.ID == "" {
		p.ID = randHex(8)
	}
	if !reID.MatchString(p.ID) {
		return fmt.Errorf("잘못된 프로그램입니다")
	}
	p.Updated = time.Now()
	return writeFile(a.progPath(p.ID), p)
}

func isLocal(r *http.Request) bool {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	// 터널/프록시를 거친 접속은 PC 본인으로 보지 않는다
	return net.ParseIP(ip).IsLoopback() && (host == "localhost" || host == "127.0.0.1") && r.Header.Get("X-Forwarded-For") == ""
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (a *App) authed(r *http.Request) bool {
	if isLocal(r) {
		return true
	}
	c, err := r.Cookie("cnc")
	a.mu.Lock()
	defer a.mu.Unlock()
	return err == nil && c.Value == a.cfg.Token
}

func (a *App) handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServer(http.FS(sub)))
	mux.HandleFunc("POST /api/login", a.login)

	api := func(pat string, h http.HandlerFunc) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			if !a.authed(r) {
				fail(w, 401, "비밀번호가 필요합니다")
				return
			}
			h(w, r)
		})
	}
	local := func(pat string, h http.HandlerFunc) {
		api(pat, func(w http.ResponseWriter, r *http.Request) {
			if !isLocal(r) {
				fail(w, 403, "이 기능은 PC에서만 할 수 있습니다")
				return
			}
			h(w, r)
		})
	}
	api("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		out := map[string]any{"machines": a.cfg.Machines, "materials": materials, "local": isLocal(r), "version": version}
		if isLocal(r) {
			out["pin"], out["urls"] = a.cfg.Pin, lanURLs()
		}
		reply(w, out)
	})
	local("GET /api/ports", func(w http.ResponseWriter, r *http.Request) {
		l, _ := serial.GetPortsList()
		if l == nil {
			l = []string{}
		}
		reply(w, l)
	})
	local("GET /api/qr", func(w http.ResponseWriter, r *http.Request) {
		c, err := qr.Encode(r.URL.Query().Get("u"), qr.M)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(c.PNG())
	})
	local("GET /api/update", a.updateInfo)
	local("POST /api/update", a.update)
	local("POST /api/rollback", a.rollback)
	local("POST /api/machines", a.saveMachines)
	local("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		for _, j := range a.jobList() {
			if j.active() {
				fail(w, 409, "기계와 통신 중입니다. 끝난 뒤에 꺼 주세요")
				return
			}
		}
		reply(w, "ok")
		go func() { time.Sleep(300 * time.Millisecond); close(a.quit) }()
	})
	api("POST /api/generate", func(w http.ResponseWriter, r *http.Request) {
		var f Form
		if !read(w, r, &f) {
			return
		}
		m, ok := a.machine(f.Machine)
		if !ok {
			fail(w, 400, "기계를 골라 주세요")
			return
		}
		sig, err := a.attachFirst(&f)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		code, errs, notes := generate(f, m)
		if len(errs) > 0 {
			code = ""
		}
		reply(w, map[string]any{"code": code, "errors": errs, "notes": notes, "firstSig": sig})
	})
	api("POST /api/holes", func(w http.ResponseWriter, r *http.Request) {
		var f Form
		if !read(w, r, &f) {
			return
		}
		if _, err := a.attachFirst(&f); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if f.op1 != nil {
			if errs := deriveOp2(&f); len(errs) > 0 {
				reply(w, HoleView{Groups: []HolePos{}, Errors: errs})
				return
			}
		}
		reply(w, layoutHoles(&f))
	})
	api("POST /api/cuts", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ D, M, Pitch float64 } // M 이 있으면 안쪽 나사
		if !read(w, r, &q) {
			return
		}
		to := q.M
		if to == 0 {
			to = outerRoot(q.D, q.Pitch)
		}
		if q.D <= 0 || q.Pitch <= 0 || q.Pitch > 6 || to <= 0 || math.Abs(to-q.D) > 2*q.Pitch {
			reply(w, []float64{})
			return
		}
		reply(w, autoCuts(q.D, to, q.Pitch))
	})
	api("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Code string
			Form *Form
		}
		if !read(w, r, &q) {
			return
		}
		text, num, bad, warn := normalize(q.Code)
		if q.Form != nil {
			for _, s := range a.follow(text, *q.Form) {
				if strings.Contains(s, "치수와 다릅니다") { // 일부러 치수를 고쳤을 수 있다
					warn = append(warn, s)
				} else {
					bad = append(bad, s)
				}
			}
		}
		reply(w, map[string]any{"num": num, "bad": bad, "warn": warn, "steps": explain(q.Code)})
	})
	api("GET /api/programs", func(w http.ResponseWriter, r *http.Request) {
		fs, _ := filepath.Glob(filepath.Join(a.dir, "programs", "*.json"))
		out := []Program{}
		for _, f := range fs {
			if p, err := a.load(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
				out = append(out, p)
			}
		}
		sigs := map[string]string{}
		for _, p := range out {
			sigs[p.ID] = formSig(p.Form)
		}
		for i := range out {
			p := &out[i]
			if s, ok := sigs[p.FirstID]; ok && p.FirstSig != "" && s != p.FirstSig {
				p.Stale = true
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
		reply(w, out)
	})
	api("POST /api/programs", func(w http.ResponseWriter, r *http.Request) {
		var p Program
		if !read(w, r, &p) {
			return
		}
		_, p.Num, _, _ = normalize(p.Code)
		p.Stale = false
		if p.Source == "" {
			p.Source = "pc"
		}
		if err := a.store(&p); err != nil {
			fail(w, 500, "저장하지 못했습니다: "+err.Error())
			return
		}
		reply(w, p)
	})
	api("DELETE /api/programs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !reID.MatchString(id) || os.Rename(a.progPath(id), filepath.Join(a.dir, "trash", id+".json")) != nil {
			fail(w, 404, "지우지 못했습니다")
			return
		}
		reply(w, "ok")
	})
	api("POST /api/send", a.send)
	api("POST /api/recv", a.recv)
	api("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) {
		out := []json.RawMessage{}
		for _, j := range a.jobList() {
			j.mu.Lock()
			b, _ := json.Marshal(j)
			j.mu.Unlock()
			out = append(out, b)
		}
		reply(w, out)
	})
	api("POST /api/jobs/{m}/{act}", func(w http.ResponseWriter, r *http.Request) {
		i, _ := strconv.Atoi(r.PathValue("m"))
		a.mu.Lock()
		j := a.jobs[i]
		a.mu.Unlock()
		if j != nil && r.PathValue("act") == "cancel" {
			j.cancel()
		}
		if j != nil && r.PathValue("act") == "force" {
			j.force.Store(true)
		}
		reply(w, "ok")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 다른 웹사이트가 몰래 보내는 요청 차단
		if r.Method != "GET" {
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					fail(w, 403, "허용되지 않은 접속입니다")
					return
				}
			}
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(v); err != nil {
		fail(w, 400, "입력한 내용을 읽을 수 없습니다. 숫자를 확인하세요")
		return false
	}
	return true
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var q struct{ Pin string }
	if !read(w, r, &q) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().Before(a.until) {
		fail(w, 429, "여러 번 틀렸습니다. 5분 뒤에 다시 해 주세요")
		return
	}
	if q.Pin != a.cfg.Pin {
		if a.fails++; a.fails >= 5 {
			a.fails, a.until = 0, time.Now().Add(5*time.Minute)
		}
		fail(w, 401, "비밀번호가 다릅니다")
		return
	}
	a.fails = 0
	http.SetCookie(w, &http.Cookie{Name: "cnc", Value: a.cfg.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 180 * 86400})
	reply(w, "ok")
}

func (a *App) saveMachines(w http.ResponseWriter, r *http.Request) {
	var ms []Machine
	if !read(w, r, &ms) {
		return
	}
	seen := map[string]string{}
	for _, m := range ms {
		if m.Baud < 300 || m.Baud > 115200 || m.GrooveW <= 0 || m.CutW <= 0 || len(cleanLines(m.Home)) == 0 {
			fail(w, 400, m.Name+": 통신 속도, 바이트 폭, 공구 교환 위치를 확인하세요")
			return
		}
		if m.Port != "" && m.Port != "SIM" {
			if o := seen[m.Port]; o != "" {
				fail(w, 400, fmt.Sprintf("%s 와 %s 가 같은 포트(%s)입니다", o, m.Name, m.Port))
				return
			}
			seen[m.Port] = m.Name
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(ms) != len(a.cfg.Machines) {
		fail(w, 400, "기계 수가 맞지 않습니다")
		return
	}
	a.cfg.Machines = ms
	if err := a.saveCfg(); err != nil {
		fail(w, 500, "저장하지 못했습니다: "+err.Error())
		return
	}
	reply(w, "ok")
}

func (a *App) machine(i int) (Machine, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.cfg.Machines) {
		return Machine{}, false
	}
	return a.cfg.Machines[i], true
}
func (a *App) jobList() (o []*Job) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.cfg.Machines {
		if j := a.jobs[i]; j != nil {
			o = append(o, j)
		}
	}
	return
}

// start: 기계 한 대에 작업 하나만
func (a *App) start(i int, kind, title string, run func(context.Context, *Job) (string, error)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updating {
		return fmt.Errorf("프로그램을 업데이트하는 중입니다. 잠시 뒤에 다시 해 주세요")
	}
	if j := a.jobs[i]; j != nil && j.active() {
		return fmt.Errorf("이 기계는 지금 통신 중입니다")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.seq++
	j := &Job{Machine: i, Kind: kind, Title: title, State: "wait", Msg: "연결 중입니다", Seq: a.seq, cancel: cancel}
	a.jobs[i] = j
	go func() {
		defer cancel()
		msg, err := run(ctx, j)
		if err != nil {
			j.set("error", err.Error(), 0)
			return
		}
		j.set("done", msg, 100)
	}()
	return nil
}

func (a *App) send(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Machine int
		Code    string
		Title   string
	}
	if !read(w, r, &q) {
		return
	}
	m, ok := a.machine(q.Machine)
	if !ok {
		fail(w, 400, "기계를 골라 주세요")
		return
	}
	text, num, bad, _ := normalize(q.Code)
	if len(bad) > 0 {
		fail(w, 400, strings.Join(bad, "\n"))
		return
	}
	if m.Port != "SIM" && !m.Checked {
		fail(w, 400, m.Name+": 설정을 아직 확인하지 않아 보내지 않았습니다. PC의 [설정]에서 공구 번호와 바이트 폭 등을 실제 기계와 맞춘 뒤, 맨 아래 '실제 기계와 맞습니다'에 체크하고 저장해 주세요")
		return
	}
	if err := a.start(q.Machine, "send", q.Title, func(ctx context.Context, j *Job) (string, error) {
		done := fmt.Sprintf("다 보냈습니다. 기계 화면에서 O%04d 이 맞는지 확인하세요", num)
		if m.Port == "SIM" {
			done = "연습이 끝났습니다. (실제 기계로는 보내지 않았습니다)"
		}
		return done, sendProgram(ctx, j, m, text, 15*time.Minute, time.Minute)
	}); err != nil {
		fail(w, 409, err.Error())
		return
	}
	reply(w, "ok")
}

// follow: 손으로 고친 코드도 치수 양식의 소재·척 자리에 놓고 따라가 본다
func (a *App) follow(code string, f Form) []string {
	m, ok := a.machine(f.Machine)
	if !ok {
		return nil
	}
	if _, err := a.attachFirst(&f); err != nil {
		return nil
	}
	if f.op1 != nil && len(deriveOp2(&f)) > 0 {
		return nil
	}
	return simulate(code, &f, m)
}

// bare: 빈칸·괄호·빈 줄을 뺀 줄들. 기계를 거쳐 온 코드와 견줄 때 쓴다
func bare(code string) (o []string) {
	text, _, _, _ := normalize(code)
	for _, l := range strings.Split(text, "\n") {
		if l = strings.ReplaceAll(reComment.ReplaceAllString(l, ""), " ", ""); l != "" && l != "%" {
			o = append(o, l)
		}
	}
	return
}

// compareSaved: 기계에서 받은 코드가 보관함의 같은 번호와 같은가
func (a *App) compareSaved(num int, code string) string {
	fs, _ := filepath.Glob(filepath.Join(a.dir, "programs", "*.json"))
	var best *Program
	for _, x := range fs {
		if p, err := a.load(strings.TrimSuffix(filepath.Base(x), ".json")); err == nil && p.Num == num && p.Source != "machine" && (best == nil || p.Updated.After(best.Updated)) {
			best = &p
		}
	}
	if num == 0 || best == nil {
		return ""
	}
	x, y := bare(best.Code), bare(code)
	for i := 0; i < max(len(x), len(y)); i++ {
		at := func(l []string) string {
			if i < len(l) {
				return l[i]
			}
			return "(없음)"
		}
		if at(x) != at(y) {
			return fmt.Sprintf("\nO%04d: 보관함의 「%s」과 다릅니다! PC %s / 기계 %s. 이대로 깎지 말고 확인하세요", num, best.Title, at(x), at(y))
		}
	}
	return fmt.Sprintf("\nO%04d: 보관함의 「%s」과 똑같습니다", num, best.Title)
}

// keepReceived: 받은 프로그램을 보관함에 넣는다. 보관함의 것과 똑같으면 또 넣지 않는다
func (a *App) keepReceived(name string, machine int, ps []string) (string, error) {
	cmp, kept := "", 0
	for _, c := range ps {
		_, num, _, _ := normalize(c)
		s := a.compareSaved(num, c)
		cmp += s
		if strings.HasSuffix(s, "똑같습니다") {
			continue
		}
		if err := a.store(&Program{Title: name + "에서 받음", Num: num, Code: c, Machine: machine, Source: "machine"}); err != nil {
			return "", err
		}
		kept++
	}
	msg := fmt.Sprintf("프로그램 %d개를 받았습니다", len(ps))
	if kept > 0 {
		msg = fmt.Sprintf("프로그램 %d개를 받아서 보관함에 %d개를 넣었습니다", len(ps), kept)
	}
	return msg + cmp, nil
}

func (a *App) recv(w http.ResponseWriter, r *http.Request) {
	var q struct{ Machine int }
	if !read(w, r, &q) {
		return
	}
	m, ok := a.machine(q.Machine)
	if !ok {
		fail(w, 400, "기계를 골라 주세요")
		return
	}
	if err := a.start(q.Machine, "recv", "", func(ctx context.Context, j *Job) (string, error) {
		s, err := recvProgram(ctx, j, m, 15*time.Minute, 15*time.Second)
		if err != nil {
			return "", err
		}
		ps := splitPrograms(s)
		if len(ps) == 0 {
			return "", fmt.Errorf("받은 내용에 프로그램이 없습니다. 통신 속도 설정을 확인하세요")
		}
		return a.keepReceived(m.Name, q.Machine, ps)
	}); err != nil {
		fail(w, 409, err.Error())
		return
	}
	reply(w, "ok")
}

func lanURLs() []string {
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, x := range as {
			if p, ok := x.(*net.IPNet); ok && p.IP.To4() != nil && !p.IP.IsLinkLocalUnicast() {
				out = append(out, "http://"+p.IP.String()+":"+listenPort)
			}
		}
	}
	return out
}

func openBrowser(u string) {
	if runtime.GOOS != "windows" {
		return
	}
	for _, e := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		p := filepath.Join(os.Getenv(e), `Microsoft\Edge\Application\msedge.exe`)
		if _, err := os.Stat(p); err == nil && exec.Command(p, "--app="+u, "--start-maximized").Start() == nil {
			return
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
}

func main() {
	arg := ""
	if len(os.Args) > 1 {
		arg = os.Args[1]
	}
	if arg == argCheck {
		return
	}
	home := "http://localhost:" + listenPort
	ln, err := net.Listen("tcp", ":"+listenPort)
	for i := 0; err != nil && arg == argRestart && i < 100; i++ { // 이전 버전이 꺼지기를 기다림
		time.Sleep(200 * time.Millisecond)
		ln, err = net.Listen("tcp", ":"+listenPort)
	}
	if err != nil { // 이미 켜져 있으면 창만 다시 연다
		openBrowser(home)
		return
	}
	exe, _ := os.Executable()
	dir := filepath.Join(filepath.Dir(exe), "CNC-DATA")
	if d := os.Getenv("CNC_DATA"); d != "" {
		dir = d
	}
	a, err := newApp(dir)
	if err != nil {
		os.WriteFile(filepath.Join(filepath.Dir(exe), "CNC-ERROR.txt"), []byte(err.Error()), 0o644)
		log.Fatal(err)
	}
	go func() { log.Fatal(http.Serve(ln, a.handler())) }()
	if arg != argRestart {
		openBrowser(home)
	}
	<-a.quit
}

// attachFirst: 2차라면 1차 프로그램의 모양을 붙인다
func (a *App) attachFirst(f *Form) (sig string, err error) {
	if f.FirstID == "" {
		return "", nil
	}
	p, err := a.load(f.FirstID)
	if err != nil || p.Form == nil || p.Form.FirstID != "" {
		return "", errors.New("연결된 1차 프로그램을 찾을 수 없습니다. 보관함에서 지웠는지 확인하세요")
	}
	p.Form.Num = p.Num
	f.op1 = p.Form
	return formSig(p.Form), nil
}
