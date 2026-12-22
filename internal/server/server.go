// Package server serves the TV and controller pages and runs each game session over WebSockets.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/lsariol/domestic-dispute/internal/game"
	"github.com/lsariol/domestic-dispute/internal/judge"
	"github.com/lsariol/domestic-dispute/internal/questions"
	"github.com/lsariol/domestic-dispute/internal/store"
	"github.com/lsariol/domestic-dispute/web"
)

// How long sessions are kept.
const (
	sessionTTL  = 14 * 24 * time.Hour
	unpairedTTL = 24 * time.Hour
	idleInMem   = 6 * time.Hour
)

// Options configure a Server.
type Options struct {
	Log      *slog.Logger // from blackboxlog.New, which events and the request log need
	Store    *store.Store
	Bank     *questions.Bank
	Version  string
	ClientIP string // header holding the client's address, or "" for the connection's
	Theme    string // one of Themes; "" is classic
	Requests Requests
}

// Themes are the looks the pages can wear; each but classic adds themes/<name>/<page>.css and .js.
var Themes = []string{"classic", "christmas"}

// Server is the HTTP handler and the sessions it runs.
type Server struct {
	log      *slog.Logger
	store    *store.Store
	bank     *questions.Bank
	judge    *judge.Judge
	version  string
	clientIP string
	limits   *limiter
	static   http.Handler
	pages    map[string][]byte
	handler  http.Handler

	mu       sync.Mutex
	sessions map[string]*live

	usesMu sync.Mutex
	uses   map[string]int
}

// New builds a server and loads how often each question has been played.
func New(ctx context.Context, o Options) (*Server, error) {
	uses, err := o.Store.Uses(ctx)
	if err != nil {
		return nil, err
	}
	assets, err := fs.Sub(web.Files, "static")
	if err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	pages, err := themedPages(assets, o.Theme)
	if err != nil {
		return nil, err
	}
	s := &Server{
		log: o.Log, store: o.Store, bank: o.Bank, judge: judge.New(o.Bank), version: o.Version,
		clientIP: o.ClientIP, limits: newLimiter(), static: http.FileServerFS(assets), pages: pages,
		sessions: map[string]*live{}, uses: uses,
	}
	if s.handler, err = s.logRequests(s.routes(), o.Requests); err != nil {
		return nil, err
	}
	return s, nil
}

// themedPages reads the TV and controller pages and links the theme's files into them.
func themedPages(assets fs.FS, theme string) (map[string][]byte, error) {
	if theme == "" {
		theme = "classic"
	}
	if !slices.Contains(Themes, theme) {
		return nil, fmt.Errorf("web: unknown theme %q; set DOMESTIC_DISPUTE_THEME to one of %s", theme, strings.Join(Themes, ", "))
	}
	pages := map[string][]byte{}
	for _, name := range []string{"tv", "remote"} {
		data, err := fs.ReadFile(assets, name+".html")
		if err != nil {
			return nil, fmt.Errorf("web: %w", err)
		}
		if theme != "classic" {
			base := "themes/" + theme + "/" + name
			for _, ext := range []string{".css", ".js"} {
				if _, err := fs.Stat(assets, base+ext); err != nil {
					return nil, fmt.Errorf("web: theme %q is missing %s: %w", theme, base+ext, err)
				}
			}
			tags := fmt.Sprintf("<link rel=\"stylesheet\" href=\"/static/%[1]s.css\">\n<script type=\"module\" src=\"/static/%[1]s.js\"></script>\n</head>", base)
			data = bytes.Replace(data, []byte("</head>"), []byte(tags), 1)
		}
		pages[name+".html"] = data
	}
	return pages, nil
}

// Handler logs and routes every request.
func (s *Server) Handler() http.Handler { return s.handler }

// routes routes every request.
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page("tv.html"))
	mux.HandleFunc("GET /r/{code}", s.page("remote.html"))
	mux.HandleFunc("GET /remote", s.page("remote.html"))
	mux.Handle("GET /static/", http.StripPrefix("/static/", noCache(s.static)))
	mux.HandleFunc("POST /api/sessions", s.createSession)
	mux.HandleFunc("POST /api/pair", s.pair)
	mux.HandleFunc("POST /api/check", s.check)
	mux.HandleFunc("GET /api/qr/{code}", s.qr)
	mux.HandleFunc("GET /ws", s.socket)
	mux.HandleFunc("GET /healthz", s.health)
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, ok := s.pages[name]
		if !ok {
			http.Error(w, "page missing", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(data)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

// ip is the client's address, from the configured header when set.
func (s *Server) ip(r *http.Request) string {
	if s.clientIP != "" {
		if v := r.Header.Get(s.clientIP); v != "" {
			return v
		}
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return host
}

// createSession starts a game night for a TV that has none.
func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	if !s.limits.allow("create:"+s.ip(r), 30, time.Hour) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many new games from this network. Try again later."})
		return
	}
	token := randomToken(24)
	now := time.Now().UTC()
	l := &live{
		srv: s, s: game.NewSession(), rng: newRand(), clients: map[*client]struct{}{}, lastSeen: now,
		rec: store.Record{ID: randomToken(12), TVHash: hashToken(token), CreatedAt: now},
	}
	l.mu.Lock()
	l.newPairCode("tv")
	l.persist()
	l.mu.Unlock()
	s.mu.Lock()
	s.sessions[l.rec.ID] = l
	s.mu.Unlock()
	s.log.Info("session created", "component", "session", "session", l.rec.ID)
	writeJSON(w, http.StatusCreated, map[string]string{"session": l.rec.ID, "token": token})
}

// errUnreadable means a stored session is damaged, so trying again won't help.
var errUnreadable = errors.New("stored state is unreadable")

// session finds a session in memory or in the database.
func (s *Server) session(ctx context.Context, id string) (*live, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.sessions[id]; ok {
		return l, nil
	}
	rec, err := s.store.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	sess := game.NewSession()
	if err := json.Unmarshal(rec.State, sess); err != nil {
		return nil, fmt.Errorf("database: session %s: %w: %w; its screens start over", id, errUnreadable, err)
	}
	l := &live{srv: s, rec: rec, s: sess, rng: newRand(), clients: map[*client]struct{}{}, lastSeen: time.Now(), pairFrom: "tv"}
	s.sessions[id] = l
	l.mu.Lock()
	if l.s.Tick(time.Now()) { // a Fast Money turn ran out while the server was down
		l.persist()
	}
	l.arm()
	l.mu.Unlock()
	return l, nil
}

// sessionGone reports whether a failed lookup means the session is lost for good, and logs any failure but a missing session.
func (s *Server) sessionGone(r *http.Request, err error) bool {
	if errors.Is(err, store.ErrNotFound) {
		return true
	}
	if r.Context().Err() == nil { // the visitor leaving mid-request isn't a failure
		s.log.Error("session not loaded", "component", "session", "err", err)
	}
	return errors.Is(err, errUnreadable)
}

// check tells a screen whether its saved session and token still work, so it reconnects or starts over.
func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Session string    `json:"session"`
		Role    game.Role `json:"role"`
		Token   string    `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false})
		return
	}
	l, err := s.session(r.Context(), body.Session)
	if err != nil {
		if !s.sessionGone(r, err) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The game couldn't be loaded. Try again in a moment."})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false})
		return
	}
	l.mu.Lock()
	hash := l.rec.TVHash
	if body.Role == game.RoleController {
		hash = l.rec.ControllerHash
	}
	l.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": tokenMatches(body.Token, hash)})
}

// pair claims a pairing code: the phone becomes the session's controller.
func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	if !s.limits.allow("pair:"+s.ip(r), 20, time.Minute) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts. Wait a minute and scan again."})
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The pairing request was malformed."})
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.Code))
	id, err := s.sessionByCode(r.Context(), code)
	if err != nil {
		if !s.sessionGone(r, err) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The code couldn't be checked. Scan it again in a moment."})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "That code has expired. Scan the code on the TV again."})
		return
	}
	l, err := s.session(r.Context(), id)
	if err != nil {
		if !s.sessionGone(r, err) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The game couldn't be loaded. Scan the code again in a moment."})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "That game has ended. Scan the code on the TV again."})
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rec.PairCode != code {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "That code has expired. Scan the code on the TV again."})
		return
	}
	token := randomToken(24)
	l.rec.ControllerHash = hashToken(token)
	l.rec.PairCode = ""
	l.s.Pair()
	l.changed()
	s.log.Info("controller paired", "component", "session", "session", id)
	writeJSON(w, http.StatusOK, map[string]string{"session": id, "token": token})
}

func (s *Server) sessionByCode(ctx context.Context, code string) (string, error) {
	if len(code) != 6 {
		return "", store.ErrNotFound
	}
	s.mu.Lock()
	for id, l := range s.sessions {
		l.mu.Lock()
		match := l.rec.PairCode == code
		l.mu.Unlock()
		if match {
			s.mu.Unlock()
			return id, nil
		}
	}
	s.mu.Unlock()
	return s.store.SessionByPairCode(ctx, code)
}

// questionUses is a copy of how often each question has been played.
func (s *Server) questionUses() map[string]int {
	s.usesMu.Lock()
	defer s.usesMu.Unlock()
	out := make(map[string]int, len(s.uses))
	for k, v := range s.uses {
		out[k] = v
	}
	return out
}

func (s *Server) markUsed(ids []string, now time.Time) {
	s.usesMu.Lock()
	for _, id := range ids {
		s.uses[id]++
	}
	s.usesMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		if err := s.store.MarkUsed(ctx, id, now); err != nil {
			s.log.Warn("question use not saved", "component", "questions", "err", err)
		}
	}
}

// Janitor prunes old sessions and forgets idle ones until ctx ends.
func (s *Server) Janitor(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		now := time.Now()
		n, err := s.store.Prune(ctx, now.Add(-sessionTTL), now.Add(-unpairedTTL))
		switch {
		case err != nil && !errors.Is(err, context.Canceled):
			s.log.Warn("old sessions not pruned", "component", "store", "err", err)
		case n > 0:
			s.log.Info("old sessions pruned", "component", "store", "count", n)
		}
		s.mu.Lock()
		for id, l := range s.sessions {
			l.mu.Lock()
			idle := len(l.clients) == 0 && now.Sub(l.lastSeen) > idleInMem && l.timer == nil
			l.mu.Unlock()
			if idle {
				delete(s.sessions, id)
			}
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Close disconnects every screen within two seconds; their browsers reconnect to the next server.
func (s *Server) Close() {
	var conns []*websocket.Conn
	s.mu.Lock()
	for _, l := range s.sessions {
		l.mu.Lock()
		if l.timer != nil {
			l.timer.Stop()
		}
		for c := range l.clients {
			conns = append(conns, c.conn)
		}
		l.mu.Unlock()
	}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close(websocket.StatusGoingAway, "server restarting")
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		for _, c := range conns {
			c.CloseNow()
		}
	}
}
