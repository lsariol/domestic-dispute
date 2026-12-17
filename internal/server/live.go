package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	mrand "math/rand/v2"
	"sync"
	"time"

	"github.com/lsariol/domestic-dispute/internal/game"
	"github.com/lsariol/domestic-dispute/internal/questions"
	"github.com/lsariol/domestic-dispute/internal/store"
)

// live is a session in memory with the screens connected to it.
type live struct {
	srv *Server
	mu  sync.Mutex
	rec store.Record
	s   *game.Session
	rng *mrand.Rand

	// pairFrom is who asked for the pending pairing code: "tv" or "controller".
	pairFrom string
	clients  map[*client]struct{}
	timer    *time.Timer
	lastSeen time.Time
}

// pairAlphabet leaves out letters and digits that look alike.
const pairAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand: " + err.Error()) // never fails on supported platforms
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func randomCode() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	for i := range b {
		b[i] = pairAlphabet[int(b[i])%len(pairAlphabet)]
	}
	return string(b)
}

func newRand() *mrand.Rand {
	var seed [16]byte
	if _, err := rand.Read(seed[:]); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return mrand.New(mrand.NewPCG(binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:])))
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func tokenMatches(token, hash string) bool {
	if token == "" || hash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(hash)) == 1
}

// deck draws from the catalogue, preferring questions played least often.
type deck struct {
	bank *questions.Bank
	uses map[string]int
	rng  *mrand.Rand
}

func (d deck) Pick(m questions.Mode, exclude map[string]bool) (*questions.Question, bool) {
	return d.bank.Pick(m, exclude, d.uses, d.rng)
}

func (d deck) PickFastMoney(n int, exclude map[string]bool) ([]*questions.Question, bool) {
	return d.bank.PickFastMoney(n, exclude, d.uses, d.rng)
}

// env is what the rules engine needs for one command. Call with l.mu held.
func (l *live) env(now time.Time) game.Env {
	return game.Env{
		Deck:  deck{bank: l.srv.bank, uses: l.srv.questionUses(), rng: l.rng},
		Judge: l.srv.judge,
		Rand:  l.rng,
		Now:   now,
	}
}

// apply runs a controller command, then saves and broadcasts. Call with l.mu held.
func (l *live) apply(c game.Command) error {
	now := time.Now()
	before := len(l.s.Used)
	if err := l.s.Apply(l.env(now), c); err != nil {
		return err
	}
	if len(l.s.Used) > before {
		l.srv.markUsed(l.s.Used[before:], now)
	}
	l.changed()
	return nil
}

// changed saves the session, re-arms its timer, updates every screen and reports games that started or ended; call with l.mu held.
func (l *live) changed() {
	milestones := l.s.Milestones() // marked as reported in the state about to be saved
	l.persist()
	l.arm()
	l.broadcast()
	l.srv.reportGames(l.rec.ID, milestones)
}

func (l *live) persist() {
	state, err := json.Marshal(l.s)
	if err != nil {
		l.srv.log.Error("session not saved", "component", "session", "session", l.rec.ID, "err", err)
		return
	}
	l.rec.State = state
	l.rec.UpdatedAt = time.Now().UTC()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := l.srv.store.Save(ctx, l.rec); err != nil {
		l.srv.log.Error("session not saved", "component", "session", "session", l.rec.ID, "err", err)
	}
}

// arm schedules the next Fast Money timeout. Call with l.mu held.
func (l *live) arm() {
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	d := l.s.Deadline()
	if d.IsZero() {
		return
	}
	l.timer = time.AfterFunc(time.Until(d)+20*time.Millisecond, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.s.Tick(time.Now()) {
			l.changed()
		} else {
			l.arm()
		}
	})
}

// pairInfo is the pending pairing code, for the screen that should show it.
type pairInfo struct {
	Code string `json:"code"`
	URL  string `json:"url"`
	QR   string `json:"qr"`
	For  string `json:"for"`
}

// envelope is every message the server sends.
type envelope struct {
	Type    string     `json:"type"`
	ID      int        `json:"id,omitempty"`
	Error   string     `json:"error,omitempty"`
	State   *game.View `json:"state,omitempty"`
	Pair    *pairInfo  `json:"pair,omitempty"`
	Version string     `json:"version,omitempty"`
}

func (l *live) message(role game.Role) []byte {
	v := l.s.View(role, time.Now())
	env := envelope{Type: "state", State: &v, Version: l.srv.version}
	if l.rec.PairCode != "" && (role == game.RoleTV || l.pairFrom == "controller") {
		env.Pair = &pairInfo{Code: l.rec.PairCode, URL: "/r/" + l.rec.PairCode, QR: "/api/qr/" + l.rec.PairCode, For: l.pairFrom}
	}
	data, err := json.Marshal(env)
	if err != nil {
		l.srv.log.Error("state not sent", "component", "session", "session", l.rec.ID, "err", err)
		return nil
	}
	return data
}

// broadcast sends each screen its view. Call with l.mu held.
func (l *live) broadcast() {
	cache := map[game.Role][]byte{}
	for c := range l.clients {
		if c.role == game.RoleController && !tokenMatches(c.token, l.rec.ControllerHash) {
			c.revoke()
			delete(l.clients, c)
			continue
		}
		msg, ok := cache[c.role]
		if !ok {
			msg = l.message(c.role)
			cache[c.role] = msg
		}
		c.push(msg)
	}
}

// newPairCode starts pairing a new controller. Call with l.mu held.
func (l *live) newPairCode(from string) {
	l.rec.PairCode = randomCode()
	l.pairFrom = from
}
