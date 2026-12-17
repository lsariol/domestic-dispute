// Package game is the rules engine: a game night's state, the controller's commands and each screen's view.
package game

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/lsariol/domestic-dispute/internal/judge"
	"github.com/lsariol/domestic-dispute/internal/questions"
)

// Phase is the screen the game is on.
type Phase string

// The phases, in the order a game night moves through them.
const (
	PhaseWelcome    Phase = "welcome"
	PhaseLobby      Phase = "lobby"
	PhaseIntro      Phase = "intro"
	PhaseRoundIntro Phase = "round_intro"
	PhaseFaceoff    Phase = "faceoff"
	PhasePlayOrPass Phase = "play_or_pass"
	PhasePlay       Phase = "play"
	PhaseSteal      Phase = "steal"
	PhaseRoundOver  Phase = "round_over"
	PhaseGameOver   Phase = "game_over"
	PhaseFMSetup    Phase = "fm_setup"
	PhaseFMReady    Phase = "fm_ready"
	PhaseFMTurn     Phase = "fm_turn"
	PhaseFMReview   Phase = "fm_review"
	PhaseFMReveal   Phase = "fm_reveal"
	PhaseFinale     Phase = "finale"
	PhaseHighlights Phase = "highlights"
)

// Limits on the lobby.
const (
	MaxPlayers    = 24
	MaxNameLength = 24
	historyLimit  = 60
)

// Deck draws questions; the server backs it with the catalogue.
type Deck interface {
	Pick(mode questions.Mode, exclude map[string]bool) (*questions.Question, bool)
	PickFastMoney(n int, exclude map[string]bool) ([]*questions.Question, bool)
}

// Env is what a command needs from outside the state.
type Env struct {
	Deck  Deck
	Judge *judge.Judge
	Rand  *rand.Rand
	Now   time.Time
}

// Player is a person at the party.
type Player struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Team is a lobby team: its name and its players in display order.
type Team struct {
	Name    string   `json:"name"`
	Players []string `json:"players"`
}

// Event is the latest thing that happened, for the screens' sounds and animations; Seq only grows.
type Event struct {
	Seq     int    `json:"seq"`
	Kind    string `json:"kind"`
	Team    int    `json:"team"`
	Player  string `json:"player,omitempty"`
	Text    string `json:"text,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Slot    int    `json:"slot"`
	Points  int    `json:"points,omitempty"`
	Strikes int    `json:"strikes,omitempty"`
}

// Session is a whole game night on one TV: the lobby, the current game and everyone's statistics.
type Session struct {
	Phase   Phase              `json:"phase"`
	Paired  bool               `json:"paired"`
	Paused  bool               `json:"paused"`
	Teams   [2]Team            `json:"teams"`
	Players map[string]*Player `json:"players"`
	NextID  int                `json:"next_id"`
	Totals  map[string]*Stats  `json:"totals"`
	Used    []string           `json:"used"`
	Games   int                `json:"games"`
	Game    *Game              `json:"game,omitempty"`
	Event   Event              `json:"event"`

	// Started counts every game started in this session and Reported what was handed out; both outlast a reset.
	Started  int      `json:"started,omitempty"`
	Reported Reported `json:"reported"`

	history [][]byte
	ended   []Milestone // games that left play since Milestones last ran
}

// Command is one request from the controller; each command reads the fields it needs.
type Command struct {
	Name    string   `json:"name"`
	Team    int      `json:"team"`
	Player  string   `json:"player"`
	Players []string `json:"players"`
	Text    string   `json:"text"`
	Index   int      `json:"index"`
	Delta   int      `json:"delta"`
	Play    bool     `json:"play"`
}

// Error is a refusal the controller shows as it is.
type Error string

func (e Error) Error() string { return string(e) }

// The refusals more than one command gives.
const (
	ErrPhase  = Error("That can't be done right now.")
	ErrPaused = Error("The game is paused. Resume it first.")
)

// NewSession starts an empty game night waiting for its controller.
func NewSession() *Session {
	return &Session{
		Phase:   PhaseWelcome,
		Teams:   [2]Team{{Name: "Red Team"}, {Name: "Blue Team"}},
		Players: map[string]*Player{},
		Totals:  map[string]*Stats{},
	}
}

// Pair records that a controller has joined; the lobby opens on the first one.
func (s *Session) Pair() {
	s.Paired = true
	if s.Phase == PhaseWelcome {
		s.Phase = PhaseLobby
	}
	s.emit(Event{Kind: "paired"})
}

// CanUndo reports whether there's an action to take back.
func (s *Session) CanUndo() bool { return len(s.history) > 0 }

func (s *Session) emit(e Event) {
	e.Seq = s.Event.Seq + 1
	if e.Kind == "" {
		e.Kind = "update"
	}
	s.Event = e
}

// commands that change nothing a player would want taken back.
var notUndoable = map[string]bool{"pause": true, "resume": true, "undo": true, "fmEdit": true, "rejudge": true, "ruleWrong": true}

// Apply runs one controller command. A refused command changes nothing.
func (s *Session) Apply(env Env, c Command) error {
	s.Tick(env.Now)
	switch c.Name {
	case "pause":
		return s.pause(env.Now)
	case "resume":
		return s.resume(env.Now)
	case "undo":
		return s.undo()
	}
	if s.Paused {
		return ErrPaused
	}
	h, ok := handlers[c.Name]
	if !ok {
		return Error(fmt.Sprintf("Unknown command %q.", c.Name))
	}
	before, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("game: snapshot: %w", err)
	}
	ended := s.ended
	if err := h(s, env, c); err != nil {
		s.restore(before)
		s.ended = ended
		return err
	}
	if s.Game != nil && !notUndoable[c.Name] || c.Name == "startGame" {
		s.history = append(s.history, before)
		if len(s.history) > historyLimit {
			s.history = s.history[1:]
		}
	}
	if s.Game == nil && c.Name != "startGame" {
		s.history = nil // nothing in the lobby is undone
	}
	return nil
}

func (s *Session) restore(data []byte) {
	n := Session{}
	if err := json.Unmarshal(data, &n); err != nil {
		return // our own snapshot; can't fail
	}
	n.history, n.ended = s.history, s.ended
	*s = n
}

func (s *Session) undo() error {
	if len(s.history) == 0 {
		return Error("There's nothing to undo.")
	}
	last := s.history[len(s.history)-1]
	s.history = s.history[:len(s.history)-1]
	seq, paused, paired, reported := s.Event.Seq, s.Paused, s.Paired, s.Reported
	s.restore(last)
	s.Paused, s.Paired, s.Reported = paused, paired, reported
	s.Event = Event{Seq: seq}
	s.emit(Event{Kind: "undo"})
	return nil
}

type handler func(s *Session, env Env, c Command) error

var handlers map[string]handler

func init() {
	handlers = map[string]handler{
		"setTeamName":   (*Session).setTeamName,
		"addPlayer":     (*Session).addPlayer,
		"renamePlayer":  (*Session).renamePlayer,
		"removePlayer":  (*Session).removePlayer,
		"movePlayer":    (*Session).movePlayer,
		"shuffleTeams":  (*Session).shuffleTeams,
		"startGame":     (*Session).startGame,
		"next":          (*Session).next,
		"buzz":          (*Session).buzz,
		"answer":        (*Session).answer,
		"choose":        (*Session).choose,
		"fmChoose":      (*Session).fmChoose,
		"fmStart":       (*Session).fmStart,
		"fmAnswer":      (*Session).fmAnswer,
		"fmPass":        (*Session).fmPass,
		"fmGoto":        (*Session).fmGoto,
		"fmEnd":         (*Session).fmEnd,
		"fmEdit":        (*Session).fmEdit,
		"fmFinalize":    (*Session).fmFinalize,
		"fmReveal":      (*Session).fmReveal,
		"fmRevealAll":   (*Session).fmRevealAll,
		"skipFastMoney": (*Session).skipFastMoney,
		"rejudge":       (*Session).rejudge,
		"ruleWrong":     (*Session).ruleWrong,
		"forgiveStrike": (*Session).forgiveStrike,
		"setContestant": (*Session).setContestant,
		"adjustScore":   (*Session).adjustScore,
		"skipQuestion":  (*Session).skipQuestion,
		"endGame":       (*Session).endGame,
	}
}

// cleanName trims a typed name and checks its length.
func cleanName(raw, what string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" {
		return "", Error("Type a " + what + " first.")
	}
	if len([]rune(name)) > MaxNameLength {
		return "", Error(fmt.Sprintf("Keep the %s to %d characters.", what, MaxNameLength))
	}
	return name, nil
}

func (s *Session) inLobby() error {
	if s.Phase != PhaseLobby {
		return Error("Teams can only be changed in the lobby.")
	}
	return nil
}

func validTeam(t int) error {
	if t != 0 && t != 1 {
		return Error("Pick team 1 or team 2.")
	}
	return nil
}

func (s *Session) setTeamName(_ Env, c Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	if err := validTeam(c.Team); err != nil {
		return err
	}
	name, err := cleanName(c.Text, "team name")
	if err != nil {
		return err
	}
	s.Teams[c.Team].Name = name
	s.emit(Event{Kind: "lobby"})
	return nil
}

func (s *Session) addPlayer(_ Env, c Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	if err := validTeam(c.Team); err != nil {
		return err
	}
	name, err := cleanName(c.Text, "name")
	if err != nil {
		return err
	}
	if len(s.Players) >= MaxPlayers {
		return Error(fmt.Sprintf("A game holds at most %d players.", MaxPlayers))
	}
	s.NextID++
	p := &Player{ID: fmt.Sprintf("p%d", s.NextID), Name: name}
	s.Players[p.ID] = p
	s.Teams[c.Team].Players = append(s.Teams[c.Team].Players, p.ID)
	s.emit(Event{Kind: "lobby"})
	return nil
}

func (s *Session) player(id string) (*Player, error) {
	p, ok := s.Players[id]
	if !ok {
		return nil, Error("That player isn't in the game any more.")
	}
	return p, nil
}

func (s *Session) renamePlayer(_ Env, c Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	p, err := s.player(c.Player)
	if err != nil {
		return err
	}
	name, err := cleanName(c.Text, "name")
	if err != nil {
		return err
	}
	p.Name = name
	s.emit(Event{Kind: "lobby"})
	return nil
}

func (s *Session) removePlayer(_ Env, c Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	if _, err := s.player(c.Player); err != nil {
		return err
	}
	for t := range s.Teams {
		s.Teams[t].Players = slices.DeleteFunc(s.Teams[t].Players, func(id string) bool { return id == c.Player })
	}
	delete(s.Players, c.Player)
	s.emit(Event{Kind: "lobby"})
	return nil
}

func (s *Session) movePlayer(_ Env, c Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	if err := validTeam(c.Team); err != nil {
		return err
	}
	if _, err := s.player(c.Player); err != nil {
		return err
	}
	for t := range s.Teams {
		s.Teams[t].Players = slices.DeleteFunc(s.Teams[t].Players, func(id string) bool { return id == c.Player })
	}
	list := s.Teams[c.Team].Players
	i := c.Index
	if i < 0 || i > len(list) {
		i = len(list)
	}
	s.Teams[c.Team].Players = slices.Insert(list, i, c.Player)
	s.emit(Event{Kind: "lobby"})
	return nil
}

func (s *Session) shuffleTeams(env Env, _ Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	all := append(slices.Clone(s.Teams[0].Players), s.Teams[1].Players...)
	env.Rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	first := env.Rand.IntN(2) // which team gets the extra player
	s.Teams[0].Players, s.Teams[1].Players = nil, nil
	for i, id := range all {
		t := (i + first) % 2
		s.Teams[t].Players = append(s.Teams[t].Players, id)
	}
	s.emit(Event{Kind: "shuffle"})
	return nil
}

func (s *Session) pause(now time.Time) error {
	if s.Paused {
		return nil
	}
	if s.Game == nil {
		return Error("There's no game to pause.")
	}
	if fm := s.Game.FM; fm != nil && s.Phase == PhaseFMTurn && fm.Running {
		fm.Remaining = max(0, fm.Deadline-now.UnixMilli())
	}
	s.Paused = true // no event: a pause mustn't hide the last guess from a correction
	return nil
}

func (s *Session) resume(now time.Time) error {
	if !s.Paused {
		return nil
	}
	if s.Game != nil && s.Game.FM != nil && s.Phase == PhaseFMTurn && s.Game.FM.Running {
		s.Game.FM.Deadline = now.UnixMilli() + s.Game.FM.Remaining
	}
	s.Paused = false
	return nil
}

// Tick ends a Fast Money turn whose time has run out and reports whether anything changed.
func (s *Session) Tick(now time.Time) bool {
	if s.Paused || s.Game == nil || s.Game.FM == nil || s.Phase != PhaseFMTurn {
		return false
	}
	fm := s.Game.FM
	if !fm.Running || now.UnixMilli() < fm.Deadline {
		return false
	}
	s.endTurn(now, "fm_time")
	return true
}

// Deadline is when Tick next has work to do, or zero.
func (s *Session) Deadline() time.Time {
	if s.Paused || s.Game == nil || s.Game.FM == nil || s.Phase != PhaseFMTurn || !s.Game.FM.Running {
		return time.Time{}
	}
	return time.UnixMilli(s.Game.FM.Deadline)
}

// Reset ends the game night: the next controller starts from scratch.
func (s *Session) Reset(now time.Time) {
	s.leftPlay(now)
	seq, started, reported, ended := s.Event.Seq, s.Started, s.Reported, s.ended
	*s = *NewSession()
	s.Event.Seq, s.Started, s.Reported, s.ended = seq, started, reported, ended
	s.emit(Event{Kind: "reset"})
}
