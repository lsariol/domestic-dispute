package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/lsariol/domestic-dispute/internal/game"
	"github.com/lsariol/domestic-dispute/internal/store"
)

// client is one connected screen.
type client struct {
	role  game.Role
	token string
	conn  *websocket.Conn
	send  chan []byte
}

// push queues a message; a screen that can't keep up is dropped and reconnects.
func (c *client) push(msg []byte) {
	if msg == nil {
		return
	}
	select {
	case c.send <- msg:
	default:
		c.conn.CloseNow() // never block while the session is locked
	}
}

// revoke tells a controller it has been replaced, then disconnects it.
func (c *client) revoke() {
	msg, _ := json.Marshal(envelope{Type: "revoked"})
	select {
	case c.send <- msg:
	default:
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		c.conn.Close(websocket.StatusNormalClosure, "controller replaced")
	}()
}

// request is every message a screen sends.
type request struct {
	ID  int          `json:"id"`
	Op  string       `json:"op"`
	Cmd game.Command `json:"cmd"`
}

const (
	pingEvery = 25 * time.Second
	writeWait = 10 * time.Second
)

// socket connects a TV or controller to its session.
func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	role := game.Role(q.Get("role"))
	if role != game.RoleTV && role != game.RoleController {
		http.Error(w, "role must be tv or controller", http.StatusBadRequest)
		return
	}
	l, err := s.session(r.Context(), q.Get("session"))
	if err != nil {
		status := http.StatusNotFound
		if !errors.Is(err, store.ErrNotFound) {
			status = http.StatusInternalServerError
			s.log.Error("session not loaded", "component", "session", "err", err)
		}
		http.Error(w, "session not found", status)
		return
	}
	token := q.Get("token")
	l.mu.Lock()
	hash := l.rec.TVHash
	if role == game.RoleController {
		hash = l.rec.ControllerHash
	}
	l.mu.Unlock()
	if !tokenMatches(token, hash) {
		http.Error(w, "not paired with this game", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has answered the request
	}
	conn.SetReadLimit(8 << 10)
	c := &client{role: role, token: token, conn: conn, send: make(chan []byte, 32)}

	l.mu.Lock()
	l.clients[c] = struct{}{}
	l.lastSeen = time.Now()
	c.push(l.message(role))
	l.mu.Unlock()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go c.writeLoop(ctx)
	s.readLoop(ctx, l, c)

	l.mu.Lock()
	delete(l.clients, c)
	l.lastSeen = time.Now()
	l.mu.Unlock()
	conn.Close(websocket.StatusNormalClosure, "")
}

func (c *client) writeLoop(ctx context.Context) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, writeWait)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				c.conn.CloseNow()
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeWait)
			err := c.conn.Ping(pctx)
			cancel()
			if err != nil {
				c.conn.CloseNow()
				return
			}
		}
	}
}

func (s *Server) readLoop(ctx context.Context, l *live, c *client) {
	for {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return
		}
		var req request
		if err := json.Unmarshal(data, &req); err != nil {
			c.reply(req.ID, "The message was malformed.")
			continue
		}
		c.reply(req.ID, s.handle(l, c, req))
	}
}

func (c *client) reply(id int, errText string) {
	msg, _ := json.Marshal(envelope{Type: "ack", ID: id, Error: errText})
	c.push(msg)
}

// handle runs one request and returns the error to show, or "".
func (s *Server) handle(l *live, c *client, req request) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lastSeen = time.Now()
	if c.role == game.RoleController && !tokenMatches(c.token, l.rec.ControllerHash) {
		return "This phone is no longer the controller."
	}
	switch {
	case req.Op == "sync":
		c.push(l.message(c.role))
		return ""
	case c.role == game.RoleTV && req.Op == "showPairing":
		l.newPairCode("tv")
		l.changed()
		return ""
	case req.Op == "cancelPairing":
		if l.rec.PairCode != "" && l.s.Paired {
			l.rec.PairCode = ""
			l.changed()
		}
		return ""
	case c.role != game.RoleController:
		return "Only the controller can do that."
	case req.Op == "transfer":
		l.newPairCode("controller")
		l.changed()
		return ""
	case req.Op == "endSession":
		l.s.Reset(time.Now())
		l.rec.ControllerHash = ""
		l.newPairCode("tv")
		l.changed()
		s.log.Info("session ended", "component", "session", "session", l.rec.ID)
		return ""
	case req.Op == "cmd":
		if err := l.apply(req.Cmd); err != nil {
			var gerr game.Error
			if errors.As(err, &gerr) {
				return gerr.Error()
			}
			s.log.Error("command failed", "component", "session", "session", l.rec.ID, "command", req.Cmd.Name, "err", err)
			return "Something went wrong. Try again."
		}
		return ""
	}
	return "Unknown request."
}
