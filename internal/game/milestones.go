package game

import "time"

// The milestone actions.
const (
	MilestoneStarted   = "started"
	MilestoneCompleted = "completed"
)

// Milestone is a game starting or leaving play, for the server to report once.
type Milestone struct {
	Action   string        // MilestoneStarted or MilestoneCompleted
	Game     int           // the game's number in its session, counting every game started there
	Start    int64         // when the game started, in Unix milliseconds, or 0 when unknown
	Players  int           // players on the two teams when the game started
	Rounds   int           // completed only: main-game rounds played to the end
	Duration time.Duration // completed only: time since the start, when Timed
	Timed    bool          // completed only: the start and end times are known
	Decided  bool          // completed only: a team had won before the game left play
}

// Reported is the last game whose start and end were handed out by Milestones.
type Reported struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Milestones returns the game starts and ends not handed out before, oldest first, and marks them handed out.
func (s *Session) Milestones() []Milestone {
	var out []Milestone
	for _, m := range s.ended {
		if m.Game > s.Reported.End {
			out = append(out, m)
			s.Reported.End = m.Game
		}
	}
	s.ended = nil
	if g := s.Game; g != nil && g.Number > s.Reported.Start {
		out = append(out, Milestone{Action: MilestoneStarted, Game: g.Number, Start: g.StartedAt, Players: g.players()})
		s.Reported.Start = g.Number
	}
	return out
}

// leftPlay records that the current game has left play, as finished, ended early or reset.
func (s *Session) leftPlay(now time.Time) {
	g := s.Game
	if g == nil || g.Number == 0 {
		return // a game started before games were numbered is never reported
	}
	m := Milestone{Action: MilestoneCompleted, Game: g.Number, Start: g.StartedAt, Players: g.players(), Decided: g.Winner >= 0}
	for _, r := range g.Rounds {
		if r.Winner >= 0 {
			m.Rounds++
		}
	}
	if g.StartedAt > 0 && !now.IsZero() {
		m.Duration, m.Timed = max(0, now.Sub(time.UnixMilli(g.StartedAt))), true
	}
	s.ended = append(s.ended, m)
}

func (g *Game) players() int { return len(g.Order[0]) + len(g.Order[1]) }
