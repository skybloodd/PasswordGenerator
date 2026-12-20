package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type M = map[string]any
type Reply struct {
	method    string
	data      M
	code, mid int
	end       time.Time
}

func (r Reply) text() string { v, _ := r.data["text"].(string); return v }

type Stand struct {
	dir, data string
	server    *httptest.Server
	proc      *exec.Cmd
	log       *os.File
	updates   chan []M
	replies   chan Reply
	mu        sync.Mutex
	fail      bool
	ids, mid  int
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func newStand(binary, root string) *Stand {
	dir, e := os.MkdirTemp("", "passwordbot-check-")
	must(e)
	s := &Stand{dir: dir, data: filepath.Join(dir, "settings.json"), updates: make(chan []M, 128), replies: make(chan Reply, 256), mid: 100}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var d M
		if json.NewDecoder(r.Body).Decode(&d) != nil {
			http.Error(w, "invalid JSON", 400)
			return
		}
		method := filepath.Base(r.URL.Path)
		code := 200
		var result any = true
		switch method {
		case "getUpdates":
			select {
			case result = <-s.updates:
			case <-time.After(50 * time.Millisecond):
				result = []M{}
			case <-r.Context().Done():
				return
			}
		case "sendMessage", "editMessageText", "answerCallbackQuery":
			s.mu.Lock()
			s.mid++
			mid := s.mid
			if s.fail {
				code = 503
				s.fail = false
			}
			s.mu.Unlock()
			if method == "sendMessage" {
				result = M{"message_id": mid}
			}
			s.replies <- Reply{method, d, code, mid, time.Now()}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(M{"ok": code == 200, "result": result})
	}))
	s.log, e = os.Create(filepath.Join(dir, "bot.log"))
	must(e)
	s.proc = exec.Command(binary, "-test-api", s.server.URL, "-policy", filepath.Join(root, "config/policy.json"), "-settings", s.data)
	s.proc.Dir = dir
	s.proc.Stdout = s.log
	s.proc.Stderr = s.log
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TELEGRAM_BOT_TOKEN=") {
			s.proc.Env = append(s.proc.Env, v)
		}
	}
	if e = s.proc.Start(); e != nil {
		s.server.Close()
		s.log.Close()
		os.RemoveAll(dir)
		panic(e)
	}
	return s
}
func (s *Stand) close() {
	_ = s.proc.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() { _ = s.proc.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = s.proc.Process.Kill()
		<-done
	}
	s.server.Close()
	s.log.Close()
	os.RemoveAll(s.dir)
}
func (s *Stand) update(text string, user, chat int) M {
	s.ids++
	typ := "private"
	if chat != user {
		typ = "group"
	}
	return M{"update_id": s.ids, "message": M{"message_id": s.ids, "from": M{"id": user}, "chat": M{"id": chat, "type": typ}, "text": text}}
}
func (s *Stand) callback(data string, mid int) M {
	s.ids++
	return M{"update_id": s.ids, "callback_query": M{"id": strconv.Itoa(s.ids), "from": M{"id": 11}, "message": M{"message_id": mid, "chat": M{"id": 11, "type": "private"}}, "data": data}}
}
func (s *Stand) receive(t time.Duration) (Reply, bool) {
	select {
	case r := <-s.replies:
		return r, true
	case <-time.After(t):
		return Reply{}, false
	}
}
func (s *Stand) recv() Reply {
	r, ok := s.receive(3 * time.Second)
	if !ok {
		panic("response timeout")
	}
	return r
}
func (s *Stand) send(text string, ids ...int) Reply {
	u, c := 11, 11
	if len(ids) > 0 {
		u = ids[0]
		c = u
	}
	if len(ids) > 1 {
		c = ids[1]
	}
	s.updates <- []M{s.update(text, u, c)}
	return s.recv()
}
func (s *Stand) state() M {
	b, e := os.ReadFile(s.data)
	if os.IsNotExist(e) {
		return M{}
	}
	must(e)
	var m M
	must(json.Unmarshal(b, &m))
	return m
}
func (s *Stand) logs() string { b, e := os.ReadFile(s.log.Name()); must(e); return string(b) }
func length(m M, id string) float64 {
	v, _ := m[id].(map[string]any)
	n, _ := v["length"].(float64)
	return n
}
func status(ok bool) string {
	if ok {
		return "PASS"
	}
	return "FAIL"
}
func run(binary, root, mode string) []M {
	rows := []M{}
	check := func(id, expected string, f func() (any, bool)) {
		row := M{"id": id, "expected": expected, "status": "FAIL"}
		func() {
			defer func() {
				if e := recover(); e != nil {
					row["actual"] = fmt.Sprint(e)
				}
			}()
			a, ok := f()
			row["actual"] = a
			row["status"] = status(ok)
		}()
		rows = append(rows, row)
	}
	if mode == "load" {
		for i, count := range []int{8, 100, 100, 100} {
			func() {
				s := newStand(binary, root)
				defer s.close()
				lat := []float64{}
				errs := 0
				start := time.Now()
				for j := 0; j < count; {
					batch := []M{}
					pending := map[int]time.Time{}
					for k := 0; k < 4 && j < count; k++ {
						u := 100 + j
						j++
						pending[u] = time.Now()
						batch = append(batch, s.update("/evaluate "+strings.Repeat("я", 128), u, u))
					}
					s.updates <- batch
					for range batch {
						r, ok := s.receive(3 * time.Second)
						if !ok {
							errs++
							continue
						}
						u, _ := r.data["chat_id"].(float64)
						t, exists := pending[int(u)]
						if !exists {
							errs++
							continue
						}
						delete(pending, int(u))
						lat = append(lat, float64(r.end.Sub(t))/float64(time.Millisecond))
						if r.code != 200 || !strings.Contains(r.text(), "Довжина: 128") || !strings.Contains(r.text(), "weak") {
							errs++
						}
					}
				}
				elapsed := time.Since(start).Seconds()
				var p95 any
				pass := false
				if len(lat) > 0 {
					sorted := append([]float64(nil), lat...)
					sort.Float64s(sorted)
					p := sorted[int(math.Ceil(.95*float64(len(sorted))))-1]
					p95 = round(p, 3)
					pass = errs == 0 && len(lat) == count && p <= 200
				}
				id := fmt.Sprintf("run-%d", i)
				if i == 0 {
					id = "pilot"
				}
				rows = append(rows, M{"id": id, "n": count, "received": len(lat), "p95_ms": p95, "elapsed_s": round(elapsed, 3), "ops_s": round(float64(count)/elapsed, 2), "errors": errs, "status": status(pass), "latencies_ms": lat})
			}()
		}
		return rows
	}
	s := newStand(binary, root)
	defer s.close()
	if mode == "e2e" {
		check("E01", "20 ASCII digits and saved length 20", func() (any, bool) {
			s.send("/setlength 20")
			s.send("/groups digits")
			r := s.send("/generate")
			_, tail, ok := strings.Cut(r.text(), "<code>")
			v, _, closed := strings.Cut(tail, "</code>")
			v = html.UnescapeString(v)
			digits := ok && closed && len(v) == 20 && strings.Trim(v, "0123456789") == ""
			st := s.state()
			return M{"length": len(v), "digits_only": digits, "stored": st}, digits && length(st, "11") == 20
		})
		check("E02", "invalid length rejected, settings unchanged", func() (any, bool) {
			before := s.state()
			r := s.send("/setlength 129")
			same := reflect.DeepEqual(before, s.state())
			return M{"response": r.text(), "unchanged": same}, same && strings.Contains(r.text(), "8 до 128")
		})
		check("E03", "dialog returns weak, masked keyboard finding", func() (any, bool) {
			s.send("/evaluate")
			v := s.send("qwerty123!!!").text()
			return v, strings.Contains(v, "weak") && strings.Contains(v, "KeyboardWalk") && !strings.Contains(v, "qwerty123!!!")
		})
		check("E04", "cancel clears evaluation state", func() (any, bool) {
			p := s.send("/evaluate")
			s.updates <- []M{s.callback("evaluate:cancel", p.mid)}
			a, b := s.recv(), s.recv()
			v := s.send("not-a-command").text()
			return []string{a.text(), b.text(), v}, strings.Contains(v, "Скористайтеся")
		})
	} else {
		check("S01", "separate user IDs preserve separate settings", func() (any, bool) {
			s.send("/setlength 20", 11)
			s.send("/setlength 25", 22)
			st := s.state()
			return st, length(st, "11") == 20 && length(st, "22") == 25
		})
		check("S02", "duplicate update produces one response", func() (any, bool) {
			u := s.update("/generate", 11, 11)
			s.updates <- []M{u, u}
			s.recv()
			n := 1
			if _, ok := s.receive(300 * time.Millisecond); ok {
				n++
			}
			return M{"responses": n}, n == 1
		})
		check("S03", "stale cancellation is rejected", func() (any, bool) {
			s.updates <- []M{s.callback("evaluate:cancel", 999)}
			r := s.recv()
			return r.data, strings.Contains(strings.ToLower(r.text()), "недоступ")
		})
		check("S04", "129 runes rejected", func() (any, bool) {
			v := s.send("/evaluate " + strings.Repeat("я", 129)).text()
			return v, strings.Contains(v, "Не вдалося оцінити")
		})
		check("S05", "503 handled without leak; next request works", func() (any, bool) {
			before := s.state()
			s.mu.Lock()
			s.fail = true
			s.mu.Unlock()
			secret := "Lab-Synthetic-739!<>&"
			a := s.send("/evaluate " + secret)
			b := s.send("/start")
			leak := strings.Contains(s.logs(), secret)
			same := reflect.DeepEqual(before, s.state())
			return M{"http": a.code, "log_has_input": leak, "state_unchanged": same, "next_response": b.code}, a.code == 503 && !leak && same && b.code == 200
		})
		check("S06", "no generated password in group chat", func() (any, bool) {
			v := s.send("/generate", 11, -100).text()
			ok := !strings.Contains(v, "<code>")
			if !ok {
				v = "[generated password redacted]"
			}
			return v, ok
		})
		check("S07", "unsupported admin command cannot change state", func() (any, bool) {
			before := s.state()
			v := s.send("/admin").text()
			return v, strings.Contains(v, "Невідома команда") && reflect.DeepEqual(before, s.state())
		})
	}
	return rows
}
func round(x float64, n int) float64 { p := math.Pow10(n); return math.Round(x*p) / p }
func revision(root string) string {
	h := sha256.New()
	paths := []string{}
	for _, d := range []string{"cmd", "internal", "tools"} {
		must(filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() && strings.HasSuffix(p, ".go") {
				paths = append(paths, p)
			}
			return nil
		}))
	}
	sort.Strings(paths)
	for _, p := range paths {
		rel, e := filepath.Rel(root, p)
		must(e)
		h.Write([]byte(filepath.ToSlash(rel)))
		b, e := os.ReadFile(p)
		must(e)
		h.Write(b)
	}
	b, e := os.ReadFile(filepath.Join(root, "config/policy.json"))
	must(e)
	h.Write(b)
	return fmt.Sprintf("%x", h.Sum(nil))[:16]
}
func main() { os.Exit(entry()) }
func entry() (code int) {
	defer func() {
		if e := recover(); e != nil {
			fmt.Fprintln(os.Stderr, e)
			code = 1
		}
	}()
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: go run ./scripts/process_checks.go e2e|security|load --out FILE [--binary FILE] [--revision ID]")
		return 2
	}
	mode := os.Args[1]
	f := flag.NewFlagSet(mode, flag.ContinueOnError)
	out := f.String("out", "", "JSON report")
	binary := f.String("binary", "", "existing bot binary")
	rev := f.String("revision", "", "revision override")
	if f.Parse(os.Args[2:]) != nil || *out == "" || (mode != "e2e" && mode != "security" && mode != "load") {
		return 2
	}
	root, e := os.Getwd()
	must(e)
	tmp, e := os.MkdirTemp("", "passwordbot-build-")
	must(e)
	defer os.RemoveAll(tmp)
	b := *binary
	if b == "" {
		b = filepath.Join(tmp, "bot")
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", b, "./cmd/bot")
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		must(cmd.Run())
	} else {
		b, e = filepath.Abs(b)
		must(e)
	}
	rows := run(b, root, mode)
	if *rev == "" {
		*rev = revision(root)
	}
	report := M{"mode": mode, "revision": *rev, "results": rows}
	raw, e := json.MarshalIndent(report, "", "  ")
	must(e)
	must(os.MkdirAll(filepath.Dir(*out), 0755))
	must(os.WriteFile(*out, raw, 0600))
	for _, r := range rows {
		delete(r, "latencies_ms")
		if r["status"] != "PASS" {
			code = 1
		}
	}
	raw, e = json.MarshalIndent(report, "", "  ")
	must(e)
	fmt.Println(string(raw))
	return code
}
