package game

import (
	"slices"
	"strings"
	"time"

	"github.com/lsariol/domestic-dispute/internal/judge"
	"github.com/lsariol/domestic-dispute/internal/questions"
)

// Rules of the main game.
const (
	WinningScore  = 300
	RegularRounds = 4
	MaxStrikes    = 3
)

// multiplier is a round's point multiplier; rounds after the regular ones are triple-point sudden death.
func multiplier(n int) int {
	switch {
	case n <= 2:
		return 1
	case n == 3:
		return 2
	default:
		return 3
	}
}

// The face-off answer slots: an answer index, or one of these.
const (
	noAnswer    = -1
	wrongAnswer = -2
)

// Game is one game: the main rounds, then Fast Money.
type Game struct {
	Order       [2][]string `json:"order"`
	Scores      [2]int      `json:"scores"`
	Rounds      []*Round    `json:"rounds"`
	FaceoffNext [2]int      `json:"faceoff_next"`
	PlayNext    [2]int      `json:"play_next"`
	Winner      int         `json:"winner"`
	FM          *FastMoney  `json:"fm,omitempty"`
	Number      int         `json:"number,omitempty"`     // its place among the session's games started, from 1
	StartedAt   int64       `json:"started_at,omitempty"` // Unix milliseconds
}

// Round is one survey board.
type Round struct {
	Number     int                `json:"number"`
	Multiplier int                `json:"multiplier"`
	Sudden     bool               `json:"sudden"`
	Question   questions.Question `json:"question"`
	Found      []bool             `json:"found"`
	ShowAll    bool               `json:"show_all"`
	Bank       int                `json:"bank"`
	Strikes    int                `json:"strikes"`
	Control    int                `json:"control"`
	Faceoff    Faceoff            `json:"faceoff"`
	Winner     int                `json:"winner"`
	Awarded    int                `json:"awarded"`
	Log        []Entry            `json:"log"`
}

// Faceoff is the head-to-head that decides which team gets the board.
type Faceoff struct {
	Players [2]string `json:"players"`
	First   int       `json:"first"`
	Turn    int       `json:"turn"`
	Answer  [2]int    `json:"answer"`
	Winner  int       `json:"winner"`
}

// Entry is one thing a player did in a round, for statistics.
type Entry struct {
	Player string `json:"player"`
	Team   int    `json:"team"`
	Kind   string `json:"kind"` // correct, wrong, faceoff_win, steal
	Points int    `json:"points,omitempty"`
	Rank   int    `json:"rank,omitempty"`
	Strike bool   `json:"strike,omitempty"`
}

func (g *Game) round() *Round {
	if len(g.Rounds) == 0 {
		return nil
	}
	return g.Rounds[len(g.Rounds)-1]
}

func newFaceoff(players [2]string) Faceoff {
	return Faceoff{Players: players, First: -1, Turn: -1, Answer: [2]int{noAnswer, noAnswer}, Winner: -1}
}

// at is the player at position i of a team's order, wrapping around.
func (g *Game) at(t, i int) string {
	order := g.Order[t]
	return order[((i%len(order))+len(order))%len(order)]
}

// nextFaceoff takes the next face-off pair off each team's rotation.
func (g *Game) nextFaceoff() [2]string {
	var p [2]string
	for t := range 2 {
		p[t] = g.at(t, g.FaceoffNext[t])
		g.FaceoffNext[t]++
	}
	return p
}

// teamOf is the team a player is on in this game, or -1.
func (g *Game) teamOf(id string) int {
	for t := range 2 {
		if slices.Contains(g.Order[t], id) {
			return t
		}
	}
	return -1
}

func (s *Session) startGame(env Env, _ Command) error {
	if err := s.inLobby(); err != nil {
		return err
	}
	if len(s.Teams[0].Players) == 0 || len(s.Teams[1].Players) == 0 {
		return Error("Each team needs at least one player.")
	}
	s.Started++
	g := &Game{Winner: -1, Number: s.Started}
	if !env.Now.IsZero() {
		g.StartedAt = env.Now.UnixMilli()
	}
	for t := range 2 {
		g.Order[t] = slices.Clone(s.Teams[t].Players)
		env.Rand.Shuffle(len(g.Order[t]), func(i, j int) { g.Order[t][i], g.Order[t][j] = g.Order[t][j], g.Order[t][i] })
	}
	s.Game = g
	s.Phase = PhaseIntro
	s.emit(Event{Kind: "intro"})
	return nil
}

// drawQuestion picks an unused board for a round.
func (s *Session) drawQuestion(env Env, sudden bool) (*questions.Question, error) {
	used := map[string]bool{}
	for _, id := range s.Used {
		used[id] = true
	}
	mode := questions.MainGame
	if sudden {
		mode = questions.SuddenDeath
	}
	q, ok := env.Deck.Pick(mode, used)
	if !ok && sudden {
		q, ok = env.Deck.Pick(questions.MainGame, used)
	}
	if !ok {
		return nil, Error("There are no questions to play. Check the question files on the server.")
	}
	s.Used = append(s.Used, q.ID)
	return q, nil
}

func (s *Session) newRound(env Env) error {
	g := s.Game
	n := len(g.Rounds) + 1
	sudden := n > RegularRounds
	q, err := s.drawQuestion(env, sudden)
	if err != nil {
		return err
	}
	r := &Round{Number: n, Multiplier: multiplier(n), Sudden: sudden, Control: -1, Winner: -1}
	r.setQuestion(q)
	r.Faceoff = newFaceoff(g.nextFaceoff())
	g.Rounds = append(g.Rounds, r)
	s.Phase = PhaseRoundIntro
	s.emit(Event{Kind: "round_intro"})
	return nil
}

func (r *Round) setQuestion(q *questions.Question) {
	r.Question = *q
	r.Question.Answers = slices.Clone(q.Answers)
	r.Found = make([]bool, len(q.Answers))
	r.Bank, r.Strikes, r.Control, r.Log = 0, 0, -1, nil
}

func (r *Round) allFound() bool {
	return !slices.Contains(r.Found, false)
}

// next is the controller's "continue" button on the screens that wait.
func (s *Session) next(env Env, _ Command) error {
	g := s.Game
	switch s.Phase {
	case PhaseIntro:
		return s.newRound(env)
	case PhaseRoundIntro:
		s.Phase = PhaseFaceoff
		s.emit(Event{Kind: "question"})
		return nil
	case PhaseRoundOver:
		if g.Winner >= 0 {
			s.Phase = PhaseGameOver
			s.emit(Event{Kind: "game_won", Team: g.Winner})
			return nil
		}
		return s.newRound(env)
	case PhaseGameOver:
		g.FM = &FastMoney{Team: g.Winner}
		s.Phase = PhaseFMSetup
		s.emit(Event{Kind: "fm_setup"})
		return nil
	case PhaseFMReveal:
		// "Celebrate" on the phone, once every answer has its points
		if fm := g.FM; fm == nil || fm.Step < fmRevealSteps {
			return Error("Reveal the rest of the Fast Money answers first.")
		}
		s.Phase = PhaseFinale
		s.emit(Event{Kind: "finale", Team: g.Winner})
		return nil
	case PhaseFinale:
		s.Phase = PhaseHighlights
		s.emit(Event{Kind: "highlights"})
		return nil
	case PhaseHighlights:
		s.finishGame(env.Now)
		return nil
	}
	return ErrPhase
}

// finishGame adds the game's statistics to the night's and opens the lobby.
func (s *Session) finishGame(now time.Time) {
	s.leftPlay(now)
	if s.Game != nil {
		for id, st := range s.Game.Stats() {
			if s.Totals[id] == nil {
				s.Totals[id] = &Stats{}
			}
			s.Totals[id].Add(st)
		}
		s.Games++
	}
	s.Game = nil
	s.Phase = PhaseLobby
	s.emit(Event{Kind: "lobby"})
}

func (s *Session) endGame(env Env, _ Command) error {
	if s.Game == nil {
		return Error("There's no game to end.")
	}
	s.finishGame(env.Now)
	return nil
}

func (s *Session) buzz(_ Env, c Command) error {
	if s.Phase != PhaseFaceoff {
		return ErrPhase
	}
	if err := validTeam(c.Team); err != nil {
		return err
	}
	f := &s.Game.round().Faceoff
	if f.First >= 0 {
		return Error("Someone already buzzed in.")
	}
	f.First, f.Turn = c.Team, c.Team
	s.emit(Event{Kind: "buzz", Team: c.Team, Player: f.Players[c.Team]})
	return nil
}

// answer is a guess spoken during the face-off, the play or the steal.
func (s *Session) answer(env Env, c Command) error {
	return s.answerWith(env, c.Text, nil)
}

// answerWith judges a guess, or applies a forced ruling instead.
func (s *Session) answerWith(env Env, text string, forced *judge.Result) error {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return Error("Type the answer first.")
	}
	if len([]rune(text)) > 80 {
		return Error("That answer is too long.")
	}
	g := s.Game
	if g == nil {
		return ErrPhase
	}
	r := g.round()
	var team int
	var player string
	switch s.Phase {
	case PhaseFaceoff:
		if r.Faceoff.Turn < 0 {
			return Error("Pick who buzzed in first.")
		}
		team = r.Faceoff.Turn
		player = r.Faceoff.Players[team]
	case PhasePlay:
		team = r.Control
		player = g.at(team, g.PlayNext[team])
	case PhaseSteal:
		team = 1 - r.Control
		player = g.at(team, g.PlayNext[team])
	default:
		return ErrPhase
	}
	res := judge.Result{}
	if forced != nil {
		res = *forced
	} else {
		res = env.Judge.Judge(&r.Question, text, r.Found)
	}
	ev := Event{Kind: "guess", Team: team, Player: player, Text: text, Outcome: string(res.Outcome), Slot: -1}
	if res.Outcome == judge.Clarify || res.Outcome == judge.Revealed {
		if res.Outcome == judge.Revealed {
			ev.Slot = res.Answer
		}
		ev.Strikes = r.Strikes
		s.emit(ev)
		return nil // the same player tries again
	}
	correct := res.Outcome == judge.Correct
	if correct {
		a := r.Question.Answers[res.Answer]
		r.Found[res.Answer] = true
		r.Bank += a.Points
		r.Log = append(r.Log, Entry{Player: player, Team: team, Kind: "correct", Points: a.Points, Rank: a.Rank})
		ev.Slot, ev.Points = res.Answer, a.Points
	}
	switch s.Phase {
	case PhaseFaceoff:
		s.faceoffAnswer(r, team, player, res, correct)
	case PhasePlay:
		g.PlayNext[team]++
		if !correct {
			r.Strikes++
			r.Log = append(r.Log, Entry{Player: player, Team: team, Kind: "wrong", Strike: true})
			if r.Strikes >= MaxStrikes {
				s.Phase = PhaseSteal
			}
		} else if r.allFound() {
			s.finishRound(team)
		}
	case PhaseSteal:
		g.PlayNext[team]++
		if correct {
			r.Log = append(r.Log, Entry{Player: player, Team: team, Kind: "steal"})
			s.finishRound(team)
		} else {
			r.Log = append(r.Log, Entry{Player: player, Team: team, Kind: "wrong", Strike: true})
			s.finishRound(r.Control)
		}
	}
	ev.Strikes = r.Strikes
	s.emit(ev)
	return nil
}

// faceoffAnswer moves the face-off on after a correct or wrong answer.
func (s *Session) faceoffAnswer(r *Round, team int, player string, res judge.Result, correct bool) {
	f := &r.Faceoff
	if correct {
		f.Answer[team] = res.Answer
	} else {
		f.Answer[team] = wrongAnswer
		r.Log = append(r.Log, Entry{Player: player, Team: team, Kind: "wrong"})
	}
	if team == f.First {
		if correct && r.Question.Answers[res.Answer].Rank == 1 || correct && res.Answer == 0 {
			s.faceoffWon(r, team)
			return
		}
		f.Turn = 1 - team
		return
	}
	first, second := f.Answer[f.First], f.Answer[team]
	switch {
	case second >= 0 && (first < 0 || second < first):
		s.faceoffWon(r, team)
	case first >= 0:
		s.faceoffWon(r, f.First)
	default:
		// nobody found an answer: the next pair tries the same board
		f2 := newFaceoff(s.Game.nextFaceoff())
		r.Faceoff = f2
	}
}

func (s *Session) faceoffWon(r *Round, team int) {
	f := &r.Faceoff
	f.Winner, f.Turn = team, -1
	r.Log = append(r.Log, Entry{Player: f.Players[team], Team: team, Kind: "faceoff_win"})
	if r.Sudden {
		s.finishRound(team)
		return
	}
	s.Phase = PhasePlayOrPass
}

func (s *Session) choose(_ Env, c Command) error {
	if s.Phase != PhasePlayOrPass {
		return ErrPhase
	}
	g := s.Game
	r := g.round()
	w := r.Faceoff.Winner
	r.Control = w
	if !c.Play {
		r.Control = 1 - w
	}
	for t := range 2 {
		g.PlayNext[t] = slices.Index(g.Order[t], r.Faceoff.Players[t]) + 1
	}
	s.Phase = PhasePlay
	kind := "play"
	if !c.Play {
		kind = "pass"
	}
	s.emit(Event{Kind: kind, Team: r.Control})
	if r.allFound() {
		s.finishRound(r.Control)
	}
	return nil
}

// finishRound awards the bank, shows the whole board and checks for a winner.
func (s *Session) finishRound(team int) {
	g := s.Game
	r := g.round()
	award := r.Bank * r.Multiplier
	if r.Sudden {
		award = r.Question.Answers[r.Faceoff.Answer[team]].Points * r.Multiplier
	}
	g.Scores[team] += award
	r.Winner, r.Awarded, r.ShowAll = team, award, true
	s.Phase = PhaseRoundOver
	if r.Sudden || g.Scores[team] >= WinningScore {
		g.Winner = team
	}
}

// --- Fast Money ---

// Fast Money rules.
const (
	FMQuestions   = 5
	FMFirstTimer  = 45 * time.Second
	FMSecondTimer = 60 * time.Second
	fmRevealSteps = 2 * FMQuestions
)

// FastMoney is the bonus round: two players, the same five questions.
type FastMoney struct {
	Team      int                  `json:"team"`
	Skipped   bool                 `json:"skipped,omitempty"`
	Questions []questions.Question `json:"questions"`
	Players   [2]string            `json:"players"`
	Turn      int                  `json:"turn"`
	Entries   [2][]FMEntry         `json:"entries"`
	Current   int                  `json:"current"`
	Running   bool                 `json:"running"`
	Deadline  int64                `json:"deadline"`
	Remaining int64                `json:"remaining"`
	Step      int                  `json:"step"`
}

// FMEntry is one Fast Money answer as typed, and how it scored.
type FMEntry struct {
	Text      string `json:"text"`
	Done      bool   `json:"done"`
	Passed    bool   `json:"passed"`
	Answer    int    `json:"answer"`
	Points    int    `json:"points"`
	Duplicate bool   `json:"duplicate,omitempty"`
}

func timerFor(turn int) time.Duration {
	if turn == 0 {
		return FMFirstTimer
	}
	return FMSecondTimer
}

// Total is the points revealed so far, or all of them when all is true.
func (fm *FastMoney) Total(all bool) int {
	total := 0
	for t := range 2 {
		for i, e := range fm.Entries[t] {
			if all || t*FMQuestions+i < fm.Step {
				total += e.Points
			}
		}
	}
	return total
}

func (s *Session) fm(phases ...Phase) (*FastMoney, error) {
	if s.Game == nil || s.Game.FM == nil || !slices.Contains(phases, s.Phase) {
		return nil, ErrPhase
	}
	return s.Game.FM, nil
}

func (s *Session) fmChoose(env Env, c Command) error {
	fm, err := s.fm(PhaseFMSetup, PhaseFMReady)
	if err != nil {
		return err
	}
	if s.Phase == PhaseFMReady && fm.Turn > 0 {
		return ErrPhase
	}
	if len(c.Players) != 2 || c.Players[0] == c.Players[1] {
		return Error("Pick two different players.")
	}
	for _, id := range c.Players {
		if s.Game.teamOf(id) < 0 {
			return Error("Pick players from this game.")
		}
	}
	if fm.Questions == nil {
		if err := s.drawFastMoney(env, fm); err != nil {
			return err
		}
	}
	fm.Players = [2]string{c.Players[0], c.Players[1]}
	fm.Turn, fm.Current, fm.Step = 0, 0, 0
	fm.Remaining = timerFor(0).Milliseconds()
	s.Phase = PhaseFMReady
	s.emit(Event{Kind: "fm_ready"})
	return nil
}

func (s *Session) drawFastMoney(env Env, fm *FastMoney) error {
	used := map[string]bool{}
	for _, id := range s.Used {
		used[id] = true
	}
	qs, ok := env.Deck.PickFastMoney(FMQuestions, used)
	if !ok {
		return Error("There aren't enough Fast Money questions. Skip Fast Money from the admin menu.")
	}
	fm.Questions = nil
	for _, q := range qs {
		cp := *q
		cp.Answers = slices.Clone(q.Answers)
		fm.Questions = append(fm.Questions, cp)
		s.Used = append(s.Used, q.ID)
	}
	for t := range 2 {
		fm.Entries[t] = make([]FMEntry, FMQuestions)
		for i := range fm.Entries[t] {
			fm.Entries[t][i].Answer = -1
		}
	}
	return nil
}

func (s *Session) fmStart(env Env, _ Command) error {
	fm, err := s.fm(PhaseFMReady)
	if err != nil {
		return err
	}
	if fm.Players[0] == "" {
		return Error("Pick the two players first.")
	}
	fm.Running = true
	fm.Deadline = env.Now.UnixMilli() + fm.Remaining
	s.Phase = PhaseFMTurn
	s.emit(Event{Kind: "fm_start", Team: fm.Turn})
	return nil
}

// fmAdvance moves to the next unanswered question, passed ones included; false when all are answered.
func (fm *FastMoney) fmAdvance() bool {
	entries := fm.Entries[fm.Turn]
	for k := 1; k <= FMQuestions; k++ {
		i := (fm.Current + k) % FMQuestions
		if !entries[i].Done {
			fm.Current = i
			return true
		}
	}
	return false
}

func (s *Session) fmAnswer(env Env, c Command) error {
	fm, err := s.fm(PhaseFMTurn)
	if err != nil {
		if s.Phase == PhaseFMReview {
			return Error("Time is up. Fix typos in the review instead.")
		}
		return err
	}
	text := strings.Join(strings.Fields(c.Text), " ")
	if text == "" {
		return Error("Type the answer, or pass.")
	}
	q := &fm.Questions[fm.Current]
	e := &fm.Entries[fm.Turn][fm.Current]
	if fm.Turn == 1 {
		if prior := fm.Entries[0][fm.Current].Text; prior != "" && env.Judge.Same(q, prior, text) {
			s.emit(Event{Kind: "fm_duplicate", Team: fm.Turn})
			return nil
		}
	}
	res := env.Judge.Judge(q, text, nil)
	if res.Outcome == judge.Clarify {
		s.emit(Event{Kind: "fm_clarify", Team: fm.Turn})
		return nil
	}
	e.Text, e.Done, e.Passed, e.Answer, e.Points = text, true, false, -1, 0
	if res.Outcome == judge.Correct {
		e.Answer, e.Points = res.Answer, q.Answers[res.Answer].Points
	}
	if !fm.fmAdvance() {
		s.endTurn(env.Now, "fm_done")
		return nil
	}
	s.emit(Event{Kind: "fm_answer", Team: fm.Turn})
	return nil
}

func (s *Session) fmPass(_ Env, _ Command) error {
	fm, err := s.fm(PhaseFMTurn)
	if err != nil {
		return err
	}
	fm.Entries[fm.Turn][fm.Current].Passed = true
	fm.fmAdvance()
	s.emit(Event{Kind: "fm_pass", Team: fm.Turn})
	return nil
}

func (s *Session) fmGoto(_ Env, c Command) error {
	fm, err := s.fm(PhaseFMTurn)
	if err != nil {
		return err
	}
	if c.Index < 0 || c.Index >= FMQuestions || fm.Entries[fm.Turn][c.Index].Done {
		return Error("That question already has an answer.")
	}
	fm.Current = c.Index
	s.emit(Event{Kind: "fm_goto", Team: fm.Turn})
	return nil
}

func (s *Session) fmEnd(env Env, _ Command) error {
	if _, err := s.fm(PhaseFMTurn); err != nil {
		return err
	}
	s.endTurn(env.Now, "fm_done")
	return nil
}

func (s *Session) endTurn(now time.Time, kind string) {
	fm := s.Game.FM
	if fm.Running {
		fm.Remaining = max(0, fm.Deadline-now.UnixMilli())
	}
	fm.Running = false
	s.Phase = PhaseFMReview
	s.emit(Event{Kind: kind, Team: fm.Turn})
}

func (s *Session) fmEdit(env Env, c Command) error {
	fm, err := s.fm(PhaseFMReview)
	if err != nil {
		return err
	}
	if c.Index < 0 || c.Index >= FMQuestions {
		return Error("Pick one of the five answers.")
	}
	e := &fm.Entries[fm.Turn][c.Index]
	if !e.Done {
		return Error("No answer was given in time, so there's nothing to fix.")
	}
	text := strings.Join(strings.Fields(c.Text), " ")
	if text == "" {
		return Error("Type the corrected answer.")
	}
	q := &fm.Questions[c.Index]
	dup := fm.Turn == 1 && env.Judge.Same(q, fm.Entries[0][c.Index].Text, text)
	res := judge.Result{Outcome: judge.Incorrect, Answer: -1}
	if !dup {
		res = env.Judge.Judge(q, text, nil)
		if res.Outcome == judge.Clarify {
			return Error("That correction is too broad. Type what the player meant more specifically.")
		}
	}
	e.Text, e.Answer, e.Points, e.Duplicate = text, -1, 0, dup
	if res.Outcome == judge.Correct {
		e.Answer, e.Points = res.Answer, q.Answers[res.Answer].Points
	}
	s.emit(Event{Kind: "fm_edit", Team: fm.Turn})
	return nil
}

func (s *Session) fmFinalize(_ Env, _ Command) error {
	fm, err := s.fm(PhaseFMReview)
	if err != nil {
		return err
	}
	if fm.Turn == 0 {
		fm.Turn, fm.Current = 1, 0
		fm.Remaining = timerFor(1).Milliseconds()
		s.Phase = PhaseFMReady
		s.emit(Event{Kind: "fm_ready"})
		return nil
	}
	fm.Step = 0
	s.Phase = PhaseFMReveal
	s.emit(Event{Kind: "fm_reveal_start"})
	return nil
}

func (s *Session) fmReveal(_ Env, _ Command) error {
	fm, err := s.fm(PhaseFMReveal)
	if err != nil {
		return err
	}
	if fm.Step >= fmRevealSteps {
		s.Phase = PhaseFinale
		s.emit(Event{Kind: "finale", Team: s.Game.Winner})
		return nil
	}
	e := fm.Entries[fm.Step/FMQuestions][fm.Step%FMQuestions]
	fm.Step++
	s.emit(Event{Kind: "fm_reveal", Slot: fm.Step - 1, Points: e.Points, Text: e.Text})
	return nil
}

func (s *Session) fmRevealAll(_ Env, _ Command) error {
	fm, err := s.fm(PhaseFMReveal)
	if err != nil {
		return err
	}
	fm.Step = fmRevealSteps
	s.emit(Event{Kind: "fm_reveal_all"})
	return nil
}

func (s *Session) skipFastMoney(_ Env, _ Command) error {
	if s.Game == nil {
		return ErrPhase
	}
	switch s.Phase {
	case PhaseGameOver, PhaseFMSetup, PhaseFMReady:
	default:
		return Error("Fast Money can only be skipped before it starts.")
	}
	if fm := s.Game.FM; fm != nil && fm.Turn > 0 {
		return Error("Fast Money has already started.")
	}
	s.Game.FM = &FastMoney{Team: s.Game.Winner, Skipped: true}
	s.Phase = PhaseFinale
	s.emit(Event{Kind: "finale", Team: s.Game.Winner})
	return nil
}
