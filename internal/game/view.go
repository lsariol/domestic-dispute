package game

import (
	"time"

	"github.com/lsariol/feud/internal/questions"
)

// Role is who is looking: the TV or the controller phone.
type Role string

// The two screens.
const (
	RoleTV         Role = "tv"
	RoleController Role = "controller"
)

// View is everything one screen may see. Hidden survey answers are never
// in it: a slot carries its text and points only once it's revealed.
type View struct {
	Role       Role         `json:"role"`
	Phase      Phase        `json:"phase"`
	Paused     bool         `json:"paused"`
	Teams      [2]TeamView  `json:"teams"`
	Event      Event        `json:"event"`
	Game       *GameView    `json:"game,omitempty"`
	Round      *RoundView   `json:"round,omitempty"`
	Summary    *Summary     `json:"summary,omitempty"`
	FM         *FMView      `json:"fm,omitempty"`
	Highlights *Highlights  `json:"highlights,omitempty"`
	Control    *ControlView `json:"control,omitempty"`
}

// TeamView is a team as shown: its name, score and players in order.
type TeamView struct {
	Name    string       `json:"name"`
	Score   int          `json:"score"`
	Players []PlayerView `json:"players"`
}

// PlayerView names a player.
type PlayerView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GameView is the state of the game as a whole.
type GameView struct {
	Winner      int           `json:"winner"`
	Round       int           `json:"round"`
	Label       string        `json:"label"`
	NextFaceoff [2]PlayerView `json:"next_faceoff"`
}

// RoundView is the board.
type RoundView struct {
	Number       int          `json:"number"`
	Multiplier   int          `json:"multiplier"`
	Sudden       bool         `json:"sudden"`
	Label        string       `json:"label"`
	Question     string       `json:"question,omitempty"`
	Qualifiers   []string     `json:"qualifiers,omitempty"`
	Slots        []SlotView   `json:"slots"`
	Bank         int          `json:"bank"`
	Strikes      int          `json:"strikes"`
	Control      int          `json:"control"`
	Active       int          `json:"active"`
	ActivePlayer *PlayerView  `json:"active_player,omitempty"`
	Faceoff      *FaceoffView `json:"faceoff,omitempty"`
	Winner       int          `json:"winner"`
	Awarded      int          `json:"awarded"`
}

// SlotView is one answer slot; Text and Points are empty until it's revealed.
type SlotView struct {
	N      int    `json:"n"`
	Shown  bool   `json:"shown"`
	Text   string `json:"text,omitempty"`
	Points int    `json:"points,omitempty"`
	Missed bool   `json:"missed,omitempty"`
}

// FaceoffView is the face-off: who is up and how each did.
type FaceoffView struct {
	Players [2]PlayerView `json:"players"`
	First   int           `json:"first"`
	Turn    int           `json:"turn"`
	Results [2]string     `json:"results"` // "", "correct" or "wrong"
	Winner  int           `json:"winner"`
}

// FMView is Fast Money as the screens may see it.
type FMView struct {
	Team        int            `json:"team"`
	Skipped     bool           `json:"skipped,omitempty"`
	Contestants [2]PlayerView  `json:"contestants"`
	Turn        int            `json:"turn"`
	Target      int            `json:"target"`
	Seconds     [2]int         `json:"seconds"`
	Running     bool           `json:"running"`
	RemainingMs int64          `json:"remaining_ms"`
	Current     int            `json:"current"`
	Question    string         `json:"question,omitempty"`
	Progress    []string       `json:"progress,omitempty"` // per question: open, passed or answered
	Questions   []string       `json:"questions,omitempty"`
	Rows        [2][]FMRowView `json:"rows"`
	Step        int            `json:"step"`
	Total       int            `json:"total"`
	Won         bool           `json:"won"`
	Final       bool           `json:"final"`
	Eligible    []PlayerView   `json:"eligible,omitempty"`
}

// FMRowView is one Fast Money answer on the reveal board: a player's answers
// all show when their column starts, then the points show one at a time.
type FMRowView struct {
	Shown     bool   `json:"shown"`
	Text      string `json:"text,omitempty"`
	Scored    bool   `json:"scored"`
	Points    int    `json:"points"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

// ControlView is what only the controller sees. It holds no hidden answers
// either: the operator plays too.
type ControlView struct {
	CanUndo   bool            `json:"can_undo"`
	LastGuess *Event          `json:"last_guess,omitempty"`
	Entries   []FMEntryView   `json:"entries,omitempty"`
	Prior     string          `json:"prior,omitempty"`
	Roster    [2][]PlayerView `json:"roster"`
}

// FMEntryView is one of the current contestant's Fast Money answers as typed.
type FMEntryView struct {
	Question string `json:"question"`
	Text     string `json:"text"`
	Done     bool   `json:"done"`
	Passed   bool   `json:"passed"`
}

// View builds what a screen may see now.
func (s *Session) View(role Role, now time.Time) View {
	v := View{Role: role, Phase: s.Phase, Paused: s.Paused, Event: s.Event}
	for t := range 2 {
		v.Teams[t].Name = s.Teams[t].Name
		ids := s.Teams[t].Players
		if s.Game != nil {
			ids = s.Game.Order[t]
			v.Teams[t].Score = s.Game.Scores[t]
		}
		v.Teams[t].Players = []PlayerView{}
		for _, id := range ids {
			v.Teams[t].Players = append(v.Teams[t].Players, s.playerView(id))
		}
	}
	if g := s.Game; g != nil {
		v.Game = &GameView{Winner: g.Winner, Round: len(g.Rounds)}
		n := len(g.Rounds)
		if s.Phase == PhaseIntro {
			n = 1
		}
		v.Game.Label = roundLabel(max(n, 1))
		v.Game.NextFaceoff = [2]PlayerView{s.playerView(g.at(0, g.FaceoffNext[0])), s.playerView(g.at(1, g.FaceoffNext[1]))}
		if r := g.round(); r != nil && s.inRound() {
			v.Round = s.roundView(r)
		}
		if s.Phase == PhaseRoundOver {
			v.Summary = s.summary()
		}
		if g.FM != nil {
			v.FM = s.fmView(g.FM, now)
		}
		if s.Phase == PhaseHighlights {
			v.Highlights = s.highlights()
		}
	}
	if role == RoleController {
		v.Control = s.controlView()
	}
	return v
}

func (s *Session) inRound() bool {
	switch s.Phase {
	case PhaseRoundIntro, PhaseFaceoff, PhasePlayOrPass, PhasePlay, PhaseSteal, PhaseRoundOver, PhaseGameOver:
		return true
	}
	return false
}

func (s *Session) roundView(r *Round) *RoundView {
	g := s.Game
	rv := &RoundView{
		Number: r.Number, Multiplier: r.Multiplier, Sudden: r.Sudden, Label: roundLabel(r.Number),
		Bank: r.Bank, Strikes: r.Strikes, Control: r.Control, Active: -1, Winner: r.Winner, Awarded: r.Awarded,
	}
	if s.Phase != PhaseRoundIntro {
		rv.Question, rv.Qualifiers = r.Question.Text, r.Question.Qualifiers
	}
	for i, a := range r.Question.Answers {
		slot := SlotView{N: i + 1}
		if r.Found[i] || r.ShowAll {
			slot.Shown, slot.Text, slot.Points, slot.Missed = true, a.Text, a.Points, !r.Found[i]
		}
		rv.Slots = append(rv.Slots, slot)
	}
	f := r.Faceoff
	fv := &FaceoffView{First: f.First, Turn: f.Turn, Winner: f.Winner}
	for t := range 2 {
		fv.Players[t] = s.playerView(f.Players[t])
		switch {
		case f.Answer[t] == wrongAnswer:
			fv.Results[t] = "wrong"
		case f.Answer[t] >= 0:
			fv.Results[t] = "correct"
		}
	}
	rv.Faceoff = fv
	switch s.Phase {
	case PhaseFaceoff:
		if f.Turn >= 0 {
			rv.Active = f.Turn
			p := s.playerView(f.Players[f.Turn])
			rv.ActivePlayer = &p
		}
	case PhasePlayOrPass:
		rv.Active = f.Winner
	case PhasePlay:
		rv.Active = r.Control
		p := s.playerView(g.at(r.Control, g.PlayNext[r.Control]))
		rv.ActivePlayer = &p
	case PhaseSteal:
		rv.Active = 1 - r.Control
		p := s.playerView(g.at(1-r.Control, g.PlayNext[1-r.Control]))
		rv.ActivePlayer = &p
	}
	return rv
}

func (s *Session) fmView(fm *FastMoney, now time.Time) *FMView {
	v := &FMView{
		Team: fm.Team, Skipped: fm.Skipped, Turn: fm.Turn, Target: questions.FastMoneyTarget,
		Seconds: [2]int{int(FMFirstTimer.Seconds()), int(FMSecondTimer.Seconds())},
		Running: fm.Running, RemainingMs: fm.Remaining, Current: fm.Current, Step: fm.Step,
	}
	if fm.Running && !s.Paused {
		v.RemainingMs = max(0, fm.Deadline-now.UnixMilli())
	}
	for t := range 2 {
		if fm.Players[t] != "" {
			v.Contestants[t] = s.playerView(fm.Players[t])
		}
		v.Rows[t] = []FMRowView{}
	}
	if s.Phase == PhaseFMSetup || s.Phase == PhaseFMReady && fm.Turn == 0 {
		for _, id := range s.Game.Order[fm.Team] {
			v.Eligible = append(v.Eligible, s.playerView(id))
		}
		for _, id := range s.Game.Order[1-fm.Team] {
			v.Eligible = append(v.Eligible, s.playerView(id))
		}
	}
	if s.Phase == PhaseFMTurn {
		v.Question = fm.Questions[fm.Current].Text
		for _, e := range fm.Entries[fm.Turn] {
			switch {
			case e.Done:
				v.Progress = append(v.Progress, "answered")
			case e.Passed:
				v.Progress = append(v.Progress, "passed")
			default:
				v.Progress = append(v.Progress, "open")
			}
		}
	}
	if s.Phase == PhaseFMReveal || s.Phase == PhaseFinale || s.Phase == PhaseHighlights {
		for _, q := range fm.Questions {
			v.Questions = append(v.Questions, q.Text)
		}
		step := fm.Step
		if s.Phase != PhaseFMReveal {
			step = fmRevealSteps
		}
		for t := range 2 {
			for i, e := range fm.Entries[t] {
				row := FMRowView{}
				if t*FMQuestions <= step {
					row.Shown, row.Text = true, e.Text
				}
				if t*FMQuestions+i < step {
					row.Scored, row.Points, row.Duplicate = true, e.Points, e.Duplicate
					v.Total += e.Points
				}
				v.Rows[t] = append(v.Rows[t], row)
			}
		}
		v.Final = step >= fmRevealSteps
		v.Won = v.Final && v.Total >= questions.FastMoneyTarget
	}
	return v
}

func (s *Session) controlView() *ControlView {
	c := &ControlView{CanUndo: s.CanUndo()}
	if s.Event.Kind == "guess" {
		ev := s.Event
		c.LastGuess = &ev
	}
	ids := [2][]string{s.Teams[0].Players, s.Teams[1].Players}
	if s.Game != nil {
		ids = s.Game.Order
	}
	for t := range 2 {
		c.Roster[t] = []PlayerView{}
		for _, id := range ids[t] {
			c.Roster[t] = append(c.Roster[t], s.playerView(id))
		}
	}
	if s.Game != nil && s.Game.FM != nil && (s.Phase == PhaseFMTurn || s.Phase == PhaseFMReview) {
		fm := s.Game.FM
		for i, e := range fm.Entries[fm.Turn] {
			c.Entries = append(c.Entries, FMEntryView{Question: fm.Questions[i].Text, Text: e.Text, Done: e.Done, Passed: e.Passed})
		}
		if fm.Turn == 1 && s.Phase == PhaseFMTurn {
			c.Prior = fm.Entries[0][fm.Current].Text
			if c.Prior == "" {
				c.Prior = "(no answer)"
			}
		}
	}
	return c
}
