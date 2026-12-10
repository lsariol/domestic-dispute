package game

import (
	"cmp"
	"fmt"
	"slices"
)

// Stats are one player's numbers for a game or a whole night.
type Stats struct {
	Points      int `json:"points"`       // survey points of the answers they found
	Correct     int `json:"correct"`      // answers they found
	Attempts    int `json:"attempts"`     // answers they gave that were ruled right or wrong
	NumberOnes  int `json:"number_ones"`  // top answers they found
	FaceoffWins int `json:"faceoff_wins"` // face-offs they won
	Strikes     int `json:"strikes"`      // strikes they caused
	Steals      int `json:"steals"`       // rounds they stole
	FastMoney   int `json:"fast_money"`   // points they scored in Fast Money
}

// Add adds b's numbers to a.
func (a *Stats) Add(b *Stats) {
	a.Points += b.Points
	a.Correct += b.Correct
	a.Attempts += b.Attempts
	a.NumberOnes += b.NumberOnes
	a.FaceoffWins += b.FaceoffWins
	a.Strikes += b.Strikes
	a.Steals += b.Steals
	a.FastMoney += b.FastMoney
}

func addEntry(m map[string]*Stats, e Entry) {
	st := m[e.Player]
	if st == nil {
		st = &Stats{}
		m[e.Player] = st
	}
	switch e.Kind {
	case "correct":
		st.Points += e.Points
		st.Correct++
		st.Attempts++
		if e.Rank == 1 {
			st.NumberOnes++
		}
	case "wrong":
		st.Attempts++
		if e.Strike {
			st.Strikes++
		}
	case "faceoff_win":
		st.FaceoffWins++
	case "steal":
		st.Steals++
	}
}

// Stats adds up the game's statistics from its round logs and Fast Money.
func (g *Game) Stats() map[string]*Stats {
	m := map[string]*Stats{}
	for _, r := range g.Rounds {
		for _, e := range r.Log {
			addEntry(m, e)
		}
	}
	if fm := g.FM; fm != nil && !fm.Skipped && fm.Players[0] != "" {
		for t, id := range fm.Players {
			for _, e := range fm.Entries[t] {
				if m[id] == nil {
					m[id] = &Stats{}
				}
				m[id].FastMoney += e.Points
			}
		}
	}
	return m
}

// Summary is the screen between rounds.
type Summary struct {
	Winner     int           `json:"winner"`
	Awarded    int           `json:"awarded"`
	Bank       int           `json:"bank"`
	Multiplier int           `json:"multiplier"`
	Scores     [2]int        `json:"scores"`
	Notes      []string      `json:"notes"`
	GameOver   bool          `json:"game_over"`
	Next       string        `json:"next,omitempty"`
	Matchup    [2]PlayerView `json:"matchup"`
}

func roundLabel(n int) string {
	switch {
	case n > RegularRounds:
		return "Sudden Death · Triple points"
	case multiplier(n) == 2:
		return fmt.Sprintf("Round %d · Double points", n)
	case multiplier(n) == 3:
		return fmt.Sprintf("Round %d · Triple points", n)
	}
	return fmt.Sprintf("Round %d", n)
}

func (s *Session) name(id string) string {
	if p, ok := s.Players[id]; ok {
		return p.Name
	}
	return "Someone"
}

func (s *Session) playerView(id string) PlayerView {
	return PlayerView{ID: id, Name: s.name(id)}
}

// summary describes the round that just ended.
func (s *Session) summary() *Summary {
	g := s.Game
	r := g.round()
	sum := &Summary{Winner: r.Winner, Awarded: r.Awarded, Bank: r.Bank, Multiplier: r.Multiplier, Scores: g.Scores, GameOver: g.Winner >= 0}
	pts := map[string]int{}
	var order []string
	for _, e := range r.Log {
		if e.Kind == "correct" && e.Points > 0 {
			if _, seen := pts[e.Player]; !seen {
				order = append(order, e.Player)
			}
			pts[e.Player] += e.Points
		}
	}
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(pts[b], pts[a]) })
	for _, e := range r.Log {
		switch {
		case e.Kind == "faceoff_win" && r.Sudden:
			sum.Notes = append(sum.Notes, fmt.Sprintf("%s won sudden death!", s.name(e.Player)))
		case e.Kind == "faceoff_win":
			sum.Notes = append(sum.Notes, fmt.Sprintf("%s won the face-off", s.name(e.Player)))
		case e.Kind == "correct" && e.Rank == 1:
			sum.Notes = append(sum.Notes, fmt.Sprintf("%s found the number-one answer", s.name(e.Player)))
		case e.Kind == "steal":
			sum.Notes = append(sum.Notes, fmt.Sprintf("%s stole the round!", s.name(e.Player)))
		}
	}
	if r.Strikes >= MaxStrikes && r.Winner == r.Control && !r.Sudden {
		sum.Notes = append(sum.Notes, fmt.Sprintf("%s couldn't steal it", s.Teams[1-r.Control].Name))
	}
	for i, id := range order {
		if i == 3 {
			break
		}
		sum.Notes = append(sum.Notes, fmt.Sprintf("%s found %d points", s.name(id), pts[id]))
	}
	if !sum.GameOver {
		n := len(g.Rounds) + 1
		sum.Next = roundLabel(n)
		sum.Matchup = [2]PlayerView{s.playerView(g.at(0, g.FaceoffNext[0])), s.playerView(g.at(1, g.FaceoffNext[1]))}
	}
	return sum
}

// Award is one highlight: who did best at something.
type Award struct {
	Title string   `json:"title"`
	Names []string `json:"names"`
	Value string   `json:"value"`
}

// Leader is one row of the night's standings.
type Leader struct {
	Name     string `json:"name"`
	Points   int    `json:"points"`
	Correct  int    `json:"correct"`
	Accuracy int    `json:"accuracy"`
}

// Highlights is the end-of-game screen.
type Highlights struct {
	Awards  []Award  `json:"awards"`
	Tonight []Leader `json:"tonight"`
	Games   int      `json:"games"`
}

func accuracy(st *Stats) int {
	if st.Attempts == 0 {
		return 0
	}
	return st.Correct * 100 / st.Attempts
}

func (s *Session) highlights() *Highlights {
	stats := s.Game.Stats()
	ids := append(slices.Clone(s.Game.Order[0]), s.Game.Order[1]...)
	var awards []Award
	award := func(title, one, many string, value func(*Stats) int, eligible func(*Stats) bool) {
		best := 0
		var names []string
		for _, id := range ids {
			st := stats[id]
			if st == nil || (eligible != nil && !eligible(st)) {
				continue
			}
			v := value(st)
			switch {
			case v <= 0 || v < best:
			case v > best:
				best, names = v, []string{s.name(id)}
			default:
				names = append(names, s.name(id))
			}
		}
		if best > 0 {
			unit := many
			if best == 1 {
				unit = one
			}
			awards = append(awards, Award{Title: title, Names: names, Value: fmt.Sprintf(unit, best)})
		}
	}
	award("Top Scorer", "%d point found", "%d points found", func(st *Stats) int { return st.Points }, nil)
	award("Answer Machine", "%d correct answer", "%d correct answers", func(st *Stats) int { return st.Correct }, nil)
	award("Number One Hunter", "%d top answer", "%d top answers", func(st *Stats) int { return st.NumberOnes }, nil)
	award("Fastest Finger", "%d face-off won", "%d face-offs won", func(st *Stats) int { return st.FaceoffWins }, nil)
	award("Sharpshooter", "%d%% accuracy", "%d%% accuracy", accuracy, func(st *Stats) bool { return st.Attempts >= 3 })
	award("Master Thief", "%d steal", "%d steals", func(st *Stats) int { return st.Steals }, nil)
	award("Strike Magnet", "%d strike", "%d strikes", func(st *Stats) int { return st.Strikes }, nil)
	h := &Highlights{Awards: awards, Games: s.Games + 1}

	night := map[string]*Stats{}
	for id, st := range s.Totals {
		cp := *st
		night[id] = &cp
	}
	for id, st := range stats {
		if night[id] == nil {
			night[id] = &Stats{}
		}
		night[id].Add(st)
	}
	for id, st := range night {
		if _, ok := s.Players[id]; ok && st.Attempts > 0 {
			h.Tonight = append(h.Tonight, Leader{Name: s.name(id), Points: st.Points, Correct: st.Correct, Accuracy: accuracy(st)})
		}
	}
	slices.SortFunc(h.Tonight, func(a, b Leader) int {
		return cmp.Or(cmp.Compare(b.Points, a.Points), cmp.Compare(b.Correct, a.Correct), cmp.Compare(a.Name, b.Name))
	})
	if len(h.Tonight) > 6 {
		h.Tonight = h.Tonight[:6]
	}
	return h
}
