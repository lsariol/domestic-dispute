package server

import (
	"bufio"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/lsariol/domestic-dispute/internal/game"
)

var hexID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// events returns the canonical events logged so far with the given name.
func (r *rig) events(name string) []map[string]any {
	r.t.Helper()
	var out []map[string]any
	for _, rec := range r.logs.lines(r.t) {
		if rec["event"] == name {
			out = append(out, rec)
		}
	}
	return out
}

// waitEvents waits until n events with the given name have been logged.
func (r *rig) waitEvents(name string, n int) []map[string]any {
	r.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := r.events(name)
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// gameStart is the current game's start, in Unix milliseconds.
func (r *rig) gameStart(id string) int64 {
	r.t.Helper()
	l := r.liveSession(id)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.s.Game == nil {
		r.t.Fatal("no game in play")
	}
	return l.s.Game.StartedAt
}

func milestone(number int, start int64) game.Milestone {
	return game.Milestone{Game: number, Start: start}
}

// liveSession is the server's copy of a session, for tests that set up a state directly.
func (r *rig) liveSession(id string) *live {
	r.t.Helper()
	r.srv.mu.Lock()
	defer r.srv.mu.Unlock()
	l, ok := r.srv.sessions[id]
	if !ok {
		r.t.Fatalf("session not in memory")
	}
	return l
}

func addPlayers(t *testing.T, ctl *screen, names map[int][]string) {
	t.Helper()
	for team, list := range names {
		for _, n := range list {
			if e := ctl.do("addPlayer", map[string]any{"team": team, "text": n}); e != "" {
				t.Fatal(e)
			}
		}
	}
}

func checkGameEvent(t *testing.T, ev map[string]any, action string, players int) {
	t.Helper()
	if ev["action"] != action || ev["schema_version"] != float64(1) || ev["level"] != "INFO" || ev["msg"] != "game "+action {
		t.Fatalf("game event: %v", ev)
	}
	if ev["player_count"] != float64(players) || ev["component"] != "game" {
		t.Fatalf("game event fields: %v", ev)
	}
	if id, _ := ev["event_id"].(string); !hexID.MatchString(id) {
		t.Fatalf("event_id %q isn't 32 hex characters", id)
	}
	for _, k := range []string{"request_id", "client_ip", "session", "session_id", "visitor_id", "attrs_dropped"} {
		if _, ok := ev[k]; ok {
			t.Fatalf("game event has %s: %v", k, ev)
		}
	}
}

func TestGameEventsOnceOverReconnects(t *testing.T) {
	r := newRig(t, nil)
	session, tvToken, ctlToken, tv, ctl := r.pairedSession()
	addPlayers(t, ctl, map[int][]string{0: {"Ann", "Abe"}, 1: {"Bob"}})
	if len(r.events("game")) != 0 {
		t.Fatal("the lobby isn't a game")
	}
	if e := ctl.do("startGame", nil); e != "" {
		t.Fatal(e)
	}
	started := r.waitEvents("game", 1)
	if len(started) != 1 {
		t.Fatalf("want one game event, got %d", len(started))
	}
	checkGameEvent(t, started[0], "started", 3)
	if started[0]["event_id"] != gameEventID(session, milestone(1, r.gameStart(session)), "started") {
		t.Fatal("event_id isn't the game's")
	}

	// Reconnects, syncs, refused repeats and pairing changes report nothing more.
	if e := ctl.do("startGame", nil); e == "" {
		t.Fatal("a second start must be refused")
	}
	tv.conn.Close(websocket.StatusNormalClosure, "")
	ctl.conn.Close(websocket.StatusNormalClosure, "")
	tv, err := r.dial(session, "tv", tvToken)
	if err != nil {
		t.Fatal(err)
	}
	ctl, err = r.dial(session, "controller", ctlToken)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"sync", "showPairing", "cancelPairing"} {
		if e := tv.send(map[string]any{"op": op}); e != "" {
			t.Fatalf("%s: %s", op, e)
		}
	}
	for _, name := range []string{"next", "pause", "resume", "undo"} {
		if e := ctl.do(name, nil); e != "" {
			t.Fatalf("%s: %s", name, e)
		}
	}
	if e := ctl.do("undo", nil); e != "" {
		t.Fatal(e) // back to the lobby
	}
	if e := ctl.do("startGame", nil); e != "" {
		t.Fatal(e) // the same game again: an undone start isn't a new game
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(r.events("game")); n != 1 {
		t.Fatalf("want still one game event, got %d", n)
	}
	restarted := r.gameStart(session)

	if e := ctl.do("endGame", nil); e != "" {
		t.Fatal(e)
	}
	all := r.waitEvents("game", 2)
	if len(all) != 2 {
		t.Fatalf("want two game events, got %d", len(all))
	}
	done := all[1]
	checkGameEvent(t, done, "completed", 3)
	if done["outcome"] != "aborted" || done["round_count"] != float64(0) || done["event_id"] != gameEventID(session, milestone(1, restarted), "completed") {
		t.Fatalf("completed: %v", done)
	}
	if d, ok := done["duration_ms"].(float64); !ok || d < 0 {
		t.Fatalf("duration_ms: %v", done["duration_ms"])
	}
	if e := ctl.do("endGame", nil); e == "" {
		t.Fatal("a second end must be refused")
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(r.events("game")); n != 2 {
		t.Fatalf("want still two game events, got %d", n)
	}
	r.checkNoPrivateData(session, tvToken, ctlToken, "Ann", "Abe", "Bob")
}

func TestGameCompletedWithAWinner(t *testing.T) {
	r := newRig(t, nil)
	session, _, _, _, ctl := r.pairedSession()
	addPlayers(t, ctl, map[int][]string{0: {"Ann"}, 1: {"Bob"}})
	ctl.do("startGame", nil)
	r.waitEvents("game", 1)

	l := r.liveSession(session)
	l.mu.Lock()
	l.s.Game.Winner = 1 // as when a team reaches the target; the rules are tested in package game
	l.s.Phase = game.PhaseHighlights
	l.mu.Unlock()
	if e := ctl.do("next", nil); e != "" {
		t.Fatal(e)
	}
	all := r.waitEvents("game", 2)
	if len(all) != 2 {
		t.Fatalf("want two game events, got %d", len(all))
	}
	checkGameEvent(t, all[1], "completed", 2)
	if all[1]["outcome"] != "ok" {
		t.Fatalf("outcome: %v", all[1]["outcome"])
	}
}

func TestGameEventsAcrossARestart(t *testing.T) {
	r := newRig(t, nil)
	session, tvToken, ctlToken, _, ctl := r.pairedSession()
	addPlayers(t, ctl, map[int][]string{0: {"Ann"}, 1: {"Bob"}})
	ctl.do("startGame", nil)
	r.waitEvents("game", 1)
	start := r.gameStart(session)
	r.srv.Close()
	r.ts.Close()

	r2 := newRig(t, r.db)
	ctl2, err := r2.dial(session, "controller", ctlToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r2.dial(session, "tv", tvToken); err != nil {
		t.Fatal(err)
	}
	if e := ctl2.do("next", nil); e != "" {
		t.Fatal(e)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(r2.events("game")); n != 0 {
		t.Fatalf("a restart reported the start again: %d events", n)
	}
	if e := ctl2.send(map[string]any{"op": "endSession"}); e != "" {
		t.Fatal(e)
	}
	got := r2.waitEvents("game", 1)
	if len(got) != 1 {
		t.Fatalf("want one game event, got %d", len(got))
	}
	checkGameEvent(t, got[0], "completed", 2)
	if got[0]["outcome"] != "aborted" || got[0]["event_id"] != gameEventID(session, milestone(1, start), "completed") {
		t.Fatalf("completed after restart: %v", got[0])
	}
}

func TestGameEventIDs(t *testing.T) {
	first := milestone(1, 1765569600000)
	a := gameEventID("sess-a", first, "started")
	if a != gameEventID("sess-a", first, "started") || !hexID.MatchString(a) {
		t.Fatalf("event_id %q isn't stable 32 hex", a)
	}
	ids := []string{a, gameEventID("sess-a", first, "completed"), gameEventID("sess-a", milestone(2, 1765569600000), "started"),
		gameEventID("sess-b", first, "started"), gameEventID("sess-a", milestone(1, 1765573200000), "started")}
	for i := range ids {
		if slices.Contains(ids[i+1:], ids[i]) {
			t.Fatalf("event_ids collide: %v", ids)
		}
		if strings.Contains(ids[i], "sess") {
			t.Fatal("event_id shows the session")
		}
	}
}

// TestGameEventFixtures checks the documented synthetic events have the shape the server writes.
func TestGameEventFixtures(t *testing.T) {
	f, err := os.Open("testdata/events/game-v1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fixtures := &logBuffer{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fixtures.Write(append(sc.Bytes(), '\n'))
	}
	want := map[string][]string{
		"started":   {"time", "level", "msg", "schema_version", "event", "action", "event_id", "component", "player_count"},
		"completed": {"time", "level", "msg", "schema_version", "event", "action", "event_id", "component", "player_count", "round_count", "outcome", "duration_ms"},
	}
	seen := map[string]bool{}
	for _, ev := range fixtures.lines(t) {
		action, _ := ev["action"].(string)
		players, _ := ev["player_count"].(float64)
		checkGameEvent(t, ev, action, int(players))
		for k := range ev {
			if !slices.Contains(want[action], k) {
				t.Fatalf("fixture %s has an undocumented field %s", action, k)
			}
		}
		if action == "completed" && ev["outcome"] != "ok" && ev["outcome"] != "aborted" {
			t.Fatalf("fixture outcome %v", ev["outcome"])
		}
		seen[action+":"+toString(ev["outcome"])] = true
	}
	for _, k := range []string{"started:", "completed:ok", "completed:aborted"} {
		if !seen[k] {
			t.Fatalf("no fixture for %s", k)
		}
	}

	// The live events have exactly the fixtures' fields.
	r := newRig(t, nil)
	_, _, _, _, ctl := r.pairedSession()
	addPlayers(t, ctl, map[int][]string{0: {"Ann"}, 1: {"Bob"}})
	ctl.do("startGame", nil)
	ctl.do("endGame", nil)
	for _, ev := range r.waitEvents("game", 2) {
		var keys []string
		for k := range ev {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		exp := slices.Clone(want[ev["action"].(string)])
		slices.Sort(exp)
		if !slices.Equal(keys, exp) {
			t.Fatalf("%s fields %v, fixtures have %v", ev["action"], keys, exp)
		}
	}
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

// checkNoPrivateData fails if a token, pairing code or player name was logged anywhere, or the session in an event.
func (r *rig) checkNoPrivateData(session string, secrets ...string) {
	r.t.Helper()
	text := r.logs.text()
	for _, s := range secrets {
		if strings.Contains(text, s) {
			r.t.Fatal("a token or player name was logged")
		}
	}
	for _, rec := range r.logs.lines(r.t) {
		if rec["event"] == nil {
			continue
		}
		for k, v := range rec {
			if s, ok := v.(string); ok && strings.Contains(s, session) {
				r.t.Fatalf("event field %s shows the session", k)
			}
		}
	}
}

func TestRequestLog(t *testing.T) {
	r := newRigWith(t, nil, Requests{DirectClients: true, Hosts: []string{"dispute.example.com"}})
	session, tvToken, ctlToken, tv, _ := r.pairedSession()
	code := "ABCDEF"
	for _, path := range []string{"/", "/r/" + code, "/remote", "/healthz", "/static/js/tv.js", "/api/qr/" + code} {
		resp, err := http.Get(r.ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	tv.conn.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(3 * time.Second)
	var ws map[string]any
	for ws == nil && time.Now().Before(deadline) {
		for _, ev := range r.events("http") {
			if ev["path"] == "/ws" {
				ws = ev
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ws == nil {
		t.Fatal("the closed WebSocket wasn't logged")
	}
	if ws["status"] != float64(101) || ws["hijacked"] != true || ws["route"] != "GET /ws" || ws["client_ip"] != "127.0.0.1" {
		t.Fatalf("WebSocket request: %v", ws)
	}

	paths := map[string]int{}
	for _, ev := range r.events("http") {
		if ev["action"] != "request" {
			t.Fatalf("http event: %v", ev)
		}
		paths[ev["path"].(string)]++
	}
	for _, p := range []string{"/", "/r/{id}", "/remote", "/api/qr/{id}", "/api/sessions", "/api/pair"} {
		if paths[p] == 0 {
			t.Fatalf("%s wasn't logged: %v", p, paths)
		}
	}
	for p := range paths {
		if strings.HasPrefix(p, "/static/") || p == "/healthz" || strings.Contains(p, code) {
			t.Fatalf("%s shouldn't be logged as it is: %v", p, paths)
		}
	}
	r.checkNoPrivateData(session, tvToken, ctlToken, code)
}

func TestRequestLogCloudflareAndMonitors(t *testing.T) {
	r := newRigWith(t, nil, Requests{TrustedProxies: []string{"127.0.0.1"}, Monitors: []string{"203.0.113.50"}})
	get := func(ip, ua string) {
		req, _ := http.NewRequest(http.MethodGet, r.ts.URL+"/", nil)
		req.Header.Set("CF-Connecting-IP", ip)
		req.Header.Set("CF-Ray", "8c3f0b1e2a4d5f6e-AMS")
		req.Header.Set("User-Agent", ua)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	get("203.0.113.50", "Sonar/1.0")   // the uptime checker: not logged
	get("203.0.113.50", "Mozilla/5.0") // the same address without its User-Agent: logged
	get("198.51.100.7", "Mozilla/5.0") // a visitor
	got := r.waitEvents("http", 2)
	if len(got) != 2 || got[0]["client_ip"] != "203.0.113.50" || got[1]["client_ip"] != "198.51.100.7" || got[1]["ray_id"] != "8c3f0b1e2a4d5f6e-AMS" {
		t.Fatalf("http events: %v", got)
	}
}

func TestRequestLogSettingErrors(t *testing.T) {
	for setting, req := range map[string]Requests{
		"HTTP_TRUSTED_PROXIES": {TrustedProxies: []string{"10.0.0.0/8"}},
		"HTTP_MONITORS":        {Monitors: []string{"10.0.0.0/8"}},
		"HTTP_HOSTS":           {Hosts: []string{"not a host"}},
	} {
		s := &Server{log: newRig(t, nil).srv.log}
		if _, err := s.logRequests(http.NotFoundHandler(), req); err == nil || !strings.Contains(err.Error(), setting) {
			t.Fatalf("%s: %v", setting, err)
		}
	}
}
