package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/lsariol/blackboxlog"

	"github.com/lsariol/domestic-dispute/internal/game"
	"github.com/lsariol/domestic-dispute/internal/questions"
	"github.com/lsariol/domestic-dispute/internal/store"
	"github.com/lsariol/domestic-dispute/web"
)

type rig struct {
	t    *testing.T
	db   *store.Store
	bank *questions.Bank
	srv  *Server
	ts   *httptest.Server
	logs *logBuffer
}

func newRig(t *testing.T, db *store.Store) *rig {
	t.Helper()
	return newRigWith(t, db, Requests{})
}

func newRigWith(t *testing.T, db *store.Store, req Requests) *rig {
	t.Helper()
	ctx := context.Background()
	if db == nil {
		var err error
		db, err = store.Open(ctx, filepath.Join(t.TempDir(), "domestic-dispute.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
	}
	bank, _, err := questions.Demo()
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	log := blackboxlog.New(blackboxlog.Options{Output: logs, Format: blackboxlog.JSON, Level: slog.LevelDebug})
	srv, err := New(ctx, Options{Log: log, Store: db, Bank: bank, Version: "test", Requests: req})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { srv.Close(); ts.Close() })
	return &rig{t: t, db: db, bank: bank, srv: srv, ts: ts, logs: logs}
}

// logBuffer collects log lines from every goroutine.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// lines returns every record logged so far, decoded.
func (b *logBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		if line == "" {
			continue
		}
		rec := map[string]any{}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line isn't JSON: %v", err)
		}
		out = append(out, rec)
	}
	return out
}

// text is everything logged so far.
func (b *logBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (r *rig) post(path string, body any) (int, map[string]any) {
	r.t.Helper()
	data, _ := json.Marshal(body)
	resp, err := http.Post(r.ts.URL+path, "application/json", bytes.NewReader(data))
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

type screen struct {
	t    *testing.T
	conn *websocket.Conn
	last *envelope
	raw  []string
	id   int
}

func (r *rig) dial(session, role, token string) (*screen, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "ws" + strings.TrimPrefix(r.ts.URL, "http") + "/ws?session=" + session + "&role=" + role + "&token=" + token
	conn, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	sc := &screen{t: r.t, conn: conn}
	r.t.Cleanup(func() { conn.Close(websocket.StatusNormalClosure, "") })
	sc.next("state")
	return sc, nil
}

// next reads until a message of the given type arrives.
func (sc *screen) next(typ string) *envelope {
	sc.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := sc.conn.Read(ctx)
		if err != nil {
			sc.t.Fatalf("waiting for %s: %v", typ, err)
		}
		sc.raw = append(sc.raw, string(data))
		var env envelope
		if err := json.Unmarshal(data, &env); err != nil {
			sc.t.Fatal(err)
		}
		if env.Type == "state" {
			sc.last = &env
		}
		if env.Type == typ {
			return &env
		}
	}
}

// do sends a command and waits for its acknowledgement.
func (sc *screen) do(name string, args map[string]any) string {
	sc.t.Helper()
	cmd := map[string]any{"name": name}
	for k, v := range args {
		cmd[k] = v
	}
	return sc.send(map[string]any{"op": "cmd", "cmd": cmd})
}

func (sc *screen) send(req map[string]any) string {
	sc.t.Helper()
	sc.id++
	req["id"] = sc.id
	data, _ := json.Marshal(req)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sc.conn.Write(ctx, websocket.MessageText, data); err != nil {
		sc.t.Fatal(err)
	}
	for {
		env := sc.next("ack")
		if env.ID == sc.id {
			return env.Error
		}
	}
}

// pairedSession creates a session and pairs a controller through the TV's code.
func (r *rig) pairedSession() (session, tvToken, ctlToken string, tv, ctl *screen) {
	r.t.Helper()
	status, created := r.post("/api/sessions", nil)
	if status != http.StatusCreated {
		r.t.Fatalf("create: %d", status)
	}
	session, tvToken = created["session"].(string), created["token"].(string)
	tv, err := r.dial(session, "tv", tvToken)
	if err != nil {
		r.t.Fatal(err)
	}
	if tv.last.State.Phase != game.PhaseWelcome || tv.last.Pair == nil {
		r.t.Fatalf("TV should show a pairing code: %+v", tv.last)
	}
	code := tv.last.Pair.Code
	if resp, err := http.Get(r.ts.URL + "/api/qr/" + code); err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" {
		r.t.Fatalf("qr: %v %v", resp, err)
	}
	status, paired := r.post("/api/pair", map[string]string{"code": strings.ToLower(code)})
	if status != http.StatusOK {
		r.t.Fatalf("pair: %d %v", status, paired)
	}
	ctlToken = paired["token"].(string)
	if s, _ := r.post("/api/pair", map[string]string{"code": code}); s != http.StatusNotFound {
		r.t.Fatalf("a used code must not pair again: %d", s)
	}
	tv.next("state")
	if tv.last.State.Phase != game.PhaseLobby || tv.last.Pair != nil {
		r.t.Fatalf("TV should be in the lobby: %s", tv.last.State.Phase)
	}
	ctl, err = r.dial(session, "controller", ctlToken)
	if err != nil {
		r.t.Fatal(err)
	}
	return
}

func TestPairingAndAuth(t *testing.T) {
	r := newRig(t, nil)
	session, tvToken, ctlToken, tv, _ := r.pairedSession()
	if _, err := r.dial(session, "controller", "wrong"); err == nil {
		t.Fatal("a wrong token must be refused")
	}
	if _, err := r.dial(session, "controller", tvToken); err == nil {
		t.Fatal("the TV token must not control the game")
	}
	if e := tv.do("startGame", nil); e != "Only the controller can do that." {
		t.Fatalf("TV command: %q", e)
	}
	_, ok := r.post("/api/check", map[string]string{"session": session, "role": "controller", "token": ctlToken})
	if ok["ok"] != true {
		t.Fatal("check should accept the controller")
	}
	_, bad := r.post("/api/check", map[string]string{"session": "nope", "role": "tv", "token": tvToken})
	if bad["ok"] != false {
		t.Fatal("check should refuse an unknown session")
	}
	if s, _ := r.post("/api/pair", map[string]string{"code": "ZZZZZZ"}); s != http.StatusNotFound {
		t.Fatalf("bad code: %d", s)
	}
}

func TestGameOverSockets(t *testing.T) {
	r := newRig(t, nil)
	_, _, _, tv, ctl := r.pairedSession()
	for _, p := range []struct {
		team int
		name string
	}{{0, "Ann"}, {0, "Abe"}, {1, "Bob"}} {
		if e := ctl.do("addPlayer", map[string]any{"team": p.team, "text": p.name}); e != "" {
			t.Fatal(e)
		}
	}
	if e := ctl.do("startGame", nil); e != "" {
		t.Fatal(e)
	}
	ctl.do("next", nil)
	ctl.do("next", nil)
	if e := ctl.do("answer", map[string]any{"text": "x"}); !strings.Contains(e, "buzzed") {
		t.Fatalf("answer before buzz: %q", e)
	}
	ctl.do("buzz", map[string]any{"team": 0})
	ctl.do("answer", map[string]any{"text": "definitely not an answer"})
	ctl.do("answer", map[string]any{"text": "also not an answer"})
	// Drain the TV and check nothing hidden ever reached either screen.
	time.Sleep(200 * time.Millisecond)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, data, err := tv.conn.Read(ctx)
		cancel()
		if err != nil {
			break
		}
		tv.raw = append(tv.raw, string(data))
	}
	sess := r.srv.sessions
	var q *questions.Question
	for _, l := range sess {
		l.mu.Lock()
		if l.s.Game != nil {
			rq := l.s.Game.Rounds[0].Question
			q = &rq
		}
		l.mu.Unlock()
	}
	if q == nil {
		t.Fatal("no game found")
	}
	for _, sc := range []*screen{tv, ctl} {
		for _, msg := range sc.raw {
			for _, a := range q.Answers {
				if strings.Contains(msg, `"`+a.Text+`"`) {
					t.Fatalf("a hidden answer reached a screen")
				}
			}
		}
	}
}

func TestTransferRevokesOldController(t *testing.T) {
	r := newRig(t, nil)
	session, _, oldToken, _, ctl := r.pairedSession()
	if e := ctl.send(map[string]any{"op": "transfer"}); e != "" {
		t.Fatal(e)
	}
	if ctl.last.Pair == nil || ctl.last.Pair.For != "controller" {
		t.Fatalf("controller should get the handover code: %+v", ctl.last.Pair)
	}
	status, paired := r.post("/api/pair", map[string]string{"code": ctl.last.Pair.Code})
	if status != http.StatusOK {
		t.Fatalf("pair: %d", status)
	}
	ctl.next("revoked")
	if _, err := r.dial(session, "controller", oldToken); err == nil {
		t.Fatal("the old controller must be refused")
	}
	if _, err := r.dial(session, "controller", paired["token"].(string)); err != nil {
		t.Fatal(err)
	}
}

func TestSessionSurvivesRestart(t *testing.T) {
	r := newRig(t, nil)
	session, tvToken, ctlToken, _, ctl := r.pairedSession()
	ctl.do("addPlayer", map[string]any{"team": 0, "text": "Ann"})
	ctl.do("addPlayer", map[string]any{"team": 1, "text": "Bob"})
	ctl.do("startGame", nil)
	r.srv.Close()
	r.ts.Close()

	r2 := newRig(t, r.db)
	tv, err := r2.dial(session, "tv", tvToken)
	if err != nil {
		t.Fatal(err)
	}
	if tv.last.State.Phase != game.PhaseIntro || len(tv.last.State.Teams[0].Players) != 1 {
		t.Fatalf("restored state: %s", tv.last.State.Phase)
	}
	ctl2, err := r2.dial(session, "controller", ctlToken)
	if err != nil {
		t.Fatal(err)
	}
	if e := ctl2.do("next", nil); e != "" {
		t.Fatal(e)
	}
}

// notLoaded counts the "session not loaded" errors logged so far.
func (r *rig) notLoaded() int {
	n := 0
	for _, rec := range r.logs.lines(r.t) {
		if rec["msg"] == "session not loaded" && rec["level"] == "ERROR" {
			n++
		}
	}
	return n
}

func TestDatabaseErrorsKeepTheSession(t *testing.T) {
	first := newRig(t, nil)
	session, tvToken, _, _, _ := first.pairedSession()
	r := newRig(t, first.db) // a restarted server, with nothing in memory
	check := map[string]any{"session": session, "role": "tv", "token": tvToken}

	first.db.Close()
	if code, body := r.post("/api/check", check); code != http.StatusServiceUnavailable || body["ok"] != nil {
		t.Errorf("check with the database down: %d %v, want 503 without ok", code, body)
	}
	if code, body := r.post("/api/pair", map[string]any{"code": "ABCDEF"}); code != http.StatusServiceUnavailable || body["error"] == nil {
		t.Errorf("pair with the database down: %d %v, want 503 with an error", code, body)
	}
	if _, err := r.dial(session, "tv", tvToken); err == nil {
		t.Error("a socket opened with the database down")
	}
	if n := r.notLoaded(); n != 3 {
		t.Errorf("%d errors logged, want 3", n)
	}
}

func TestLostSessionsStartOver(t *testing.T) {
	r := newRig(t, nil)
	check := func(id string) {
		t.Helper()
		if code, body := r.post("/api/check", map[string]any{"session": id, "role": "tv", "token": "x"}); code != http.StatusOK || body["ok"] != false {
			t.Errorf("check of a %s session: %d %v, want 200 with ok false", id, code, body)
		}
	}
	check("missing")
	if n := r.notLoaded(); n != 0 {
		t.Errorf("%d errors logged for a missing session, want 0", n)
	}
	now := time.Now()
	if err := r.db.Save(context.Background(), store.Record{ID: "damaged", TVHash: hashToken("x"), State: []byte("{"), CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	check("damaged")
	if n := r.notLoaded(); n != 1 {
		t.Errorf("%d errors logged for a damaged session, want 1", n)
	}
}

func TestEndSession(t *testing.T) {
	r := newRig(t, nil)
	session, _, ctlToken, tv, ctl := r.pairedSession()
	if e := ctl.send(map[string]any{"op": "endSession"}); e != "" {
		t.Fatal(e)
	}
	tv.next("state")
	if tv.last.State.Phase != game.PhaseWelcome || tv.last.Pair == nil {
		t.Fatalf("TV should be back to pairing: %s", tv.last.State.Phase)
	}
	if _, err := r.dial(session, "controller", ctlToken); err == nil {
		t.Fatal("the controller must be unpaired")
	}
}

func TestPagesAndHealth(t *testing.T) {
	r := newRig(t, nil)
	for path, want := range map[string]string{"/": "tv.js", "/r/ABCDEF": "remote.js", "/remote": "remote.js", "/static/js/tv.js": "animateGuess", "/healthz": "ok"} {
		resp, err := http.Get(r.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Fatalf("%s: no CSP", path)
		}
	}
	if resp, _ := http.Get(r.ts.URL + "/api/qr/bad!!"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad qr code: %d", resp.StatusCode)
	}
}

func TestThemes(t *testing.T) {
	assets, err := fs.Sub(web.Files, "static")
	if err != nil {
		t.Fatal(err)
	}
	for _, theme := range Themes {
		pages, err := themedPages(assets, theme)
		if err != nil {
			t.Fatalf("%s: %v", theme, err)
		}
		for name, data := range pages {
			linked := strings.Contains(string(data), "/static/themes/")
			if linked != (theme != "classic") {
				t.Errorf("%s %s: theme files linked = %v", theme, name, linked)
			}
		}
	}
	if _, err := themedPages(assets, "halloween"); err == nil {
		t.Error("an unknown theme was accepted")
	}
}

func TestBranding(t *testing.T) {
	r := newRig(t, nil)
	for path, want := range map[string]string{"/": "<title>Domestic Dispute</title>", "/remote": "<title>Domestic Dispute controller</title>", "/static/logo.svg": "<svg", "/static/favicon.svg": "<svg"} {
		resp, err := http.Get(r.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("%s: %d, missing %q", path, resp.StatusCode, want)
		}
	}
	// The old name is gone everywhere, technical identifiers included.
	err := fs.WalkDir(web.Files, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(web.Files, path)
		if err != nil {
			return err
		}
		lower := strings.ToLower(string(data))
		for _, old := range []string{"feud", "after dark", "survey says"} {
			if strings.Contains(lower, old) {
				t.Errorf("%s still says %q", path, old)
			}
		}
		if strings.Contains(string(data), "Family") {
			t.Errorf("%s still says %q", path, "Family")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
