package game

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lsariol/feud/internal/judge"
	"github.com/lsariol/feud/internal/questions"
)

var words = []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
var points = []int{40, 25, 15, 10, 6, 4}

// synth makes a made-up board whose answers are "alpha07", "bravo07"...
func synth(i int) *questions.Question {
	q := &questions.Question{ID: fmt.Sprintf("q%02d", i), Text: fmt.Sprintf("Synthetic question %02d?", i)}
	for k, w := range words {
		q.Answers = append(q.Answers, questions.Answer{ID: fmt.Sprintf("q%02d_a%02d", i, k+1), Rank: k + 1, Text: fmt.Sprintf("%s%02d", w, i), Points: points[k]})
	}
	return q
}

type testDeck struct{ qs []*questions.Question }

func newDeck() *testDeck {
	d := &testDeck{}
	for i := 1; i <= 30; i++ {
		d.qs = append(d.qs, synth(i))
	}
	return d
}

func (d *testDeck) Pick(_ questions.Mode, exclude map[string]bool) (*questions.Question, bool) {
	for _, q := range d.qs {
		if !exclude[q.ID] {
			return q, true
		}
	}
	return nil, false
}

func (d *testDeck) PickFastMoney(n int, exclude map[string]bool) ([]*questions.Question, bool) {
	var out []*questions.Question
	for _, q := range d.qs {
		if !exclude[q.ID] && len(out) < n {
			out = append(out, q)
		}
	}
	return out, len(out) == n
}

type harness struct {
	t   *testing.T
	s   *Session
	env Env
	now time.Time

	// meta, when set, is the real answer metadata: views are then checked
	// for aliases and clarifications too, by whole strings, and failures
	// name IDs only.
	meta judge.Aliases
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, s: NewSession(), now: time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)}
	h.env = Env{Deck: newDeck(), Judge: judge.New(nil), Rand: rand.New(rand.NewPCG(1, 2))}
	h.s.Pair()
	for _, n := range []string{"Ann", "Abe", "Amy"} {
		h.do(Command{Name: "addPlayer", Team: 0, Text: n})
	}
	for _, n := range []string{"Bob", "Bea"} {
		h.do(Command{Name: "addPlayer", Team: 1, Text: n})
	}
	return h
}

func (h *harness) do(c Command) {
	h.t.Helper()
	h.env.Now = h.now
	if err := h.s.Apply(h.env, c); err != nil {
		h.t.Fatalf("%s: %v (phase %s)", c.Name, err, h.s.Phase)
	}
	h.checkNoLeak()
}

func (h *harness) fail(c Command) error {
	h.t.Helper()
	h.env.Now = h.now
	err := h.s.Apply(h.env, c)
	if err == nil {
		h.t.Fatalf("%s should have been refused (phase %s)", c.Name, h.s.Phase)
	}
	h.checkNoLeak()
	return err
}

func (h *harness) answer(text string) { h.do(Command{Name: "answer", Text: text}) }

func (h *harness) round() *Round { return h.s.Game.round() }

// ans is the text of the k-th answer (0-based) of the current round's board.
func (h *harness) ans(k int) string { return h.round().Question.Answers[k].Text }

func (h *harness) phase(want Phase) {
	h.t.Helper()
	if h.s.Phase != want {
		h.t.Fatalf("phase = %s, want %s", h.s.Phase, want)
	}
}

// checkNoLeak fails if either screen's view holds a hidden answer.
func (h *harness) checkNoLeak() {
	h.t.Helper()
	g := h.s.Game
	if g == nil {
		return
	}
	if h.meta != nil {
		h.checkNoLeakStrict()
		return
	}
	var hidden []string
	if r := g.round(); r != nil && !r.ShowAll {
		for i, a := range r.Question.Answers {
			if !r.Found[i] {
				hidden = append(hidden, a.Text)
			}
		}
	}
	if fm := g.FM; fm != nil {
		for _, q := range fm.Questions {
			for _, a := range q.Answers {
				hidden = append(hidden, a.Text)
			}
		}
	}
	for _, role := range []Role{RoleTV, RoleController} {
		v := h.s.View(role, h.now)
		v.Event.Text = "" // what a player said out loud is public
		if v.Control != nil {
			v.Control.LastGuess = nil
		}
		data, err := json.Marshal(v)
		if err != nil {
			h.t.Fatal(err)
		}
		for _, text := range hidden {
			if strings.Contains(string(data), text) && !h.typed(text) {
				h.t.Fatalf("%s view in phase %s holds hidden answer %q", role, h.s.Phase, text)
			}
		}
	}
}

// typed reports whether a Fast Money contestant typed this exact text,
// which the reveal shows on purpose.
func (h *harness) typed(text string) bool {
	fm := h.s.Game.FM
	if fm == nil {
		return false
	}
	for t := range 2 {
		for _, e := range fm.Entries[t] {
			if e.Text == text {
				return true
			}
		}
	}
	return false
}

func (h *harness) start() {
	h.do(Command{Name: "startGame"})
	h.phase(PhaseIntro)
	h.do(Command{Name: "next"})
	h.phase(PhaseRoundIntro)
	h.do(Command{Name: "next"})
	h.phase(PhaseFaceoff)
}

// winFaceoff gives team t the board with the top answer and plays it.
func (h *harness) winFaceoff(t int) {
	h.t.Helper()
	h.do(Command{Name: "buzz", Team: t})
	h.answer(h.ans(0))
	h.phase(PhasePlayOrPass)
	h.do(Command{Name: "choose", Play: true})
	h.phase(PhasePlay)
}

func TestLobby(t *testing.T) {
	h := newHarness(t)
	h.phase(PhaseLobby)
	ann := h.s.Teams[0].Players[0]
	h.do(Command{Name: "movePlayer", Player: ann, Team: 1, Index: 0})
	if h.s.Teams[1].Players[0] != ann || len(h.s.Teams[0].Players) != 2 {
		t.Fatalf("move failed: %+v", h.s.Teams)
	}
	h.do(Command{Name: "renamePlayer", Player: ann, Text: "  Annie   B  "})
	if h.s.Players[ann].Name != "Annie B" {
		t.Fatalf("rename = %q", h.s.Players[ann].Name)
	}
	h.do(Command{Name: "setTeamName", Team: 0, Text: "The Aces"})
	h.fail(Command{Name: "setTeamName", Team: 0, Text: "   "})
	h.fail(Command{Name: "addPlayer", Team: 0, Text: strings.Repeat("x", 30)})
	h.do(Command{Name: "removePlayer", Player: ann})
	if _, ok := h.s.Players[ann]; ok || len(h.s.Teams[1].Players) != 2 {
		t.Fatal("remove failed")
	}
	h.do(Command{Name: "shuffleTeams"})
	if n0, n1 := len(h.s.Teams[0].Players), len(h.s.Teams[1].Players); n0+n1 != 4 || n0 != 2 {
		t.Fatalf("shuffle split %d/%d", n0, n1)
	}
	for range 2 {
		h.do(Command{Name: "removePlayer", Player: h.s.Teams[1].Players[0]})
	}
	if err := h.fail(Command{Name: "startGame"}); !strings.Contains(err.Error(), "at least one") {
		t.Fatalf("got %v", err)
	}
}

func TestFaceoffTopAnswerWinsImmediately(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.do(Command{Name: "buzz", Team: 1})
	h.answer(h.ans(0))
	h.phase(PhasePlayOrPass)
	if r := h.round(); r.Faceoff.Winner != 1 || r.Bank != 40 {
		t.Fatalf("winner %d bank %d", r.Faceoff.Winner, r.Bank)
	}
}

func TestFaceoffHigherAnswerWins(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.do(Command{Name: "buzz", Team: 0})
	h.answer(h.ans(3)) // rank 4
	h.phase(PhaseFaceoff)
	if h.round().Faceoff.Turn != 1 {
		t.Fatal("the other contestant should answer next")
	}
	h.answer(h.ans(1)) // rank 2 beats rank 4
	h.phase(PhasePlayOrPass)
	if r := h.round(); r.Faceoff.Winner != 1 || r.Bank != 35 {
		t.Fatalf("winner %d bank %d, want 1 and 35", r.Faceoff.Winner, r.Bank)
	}
}

func TestFaceoffLowerSecondAnswerLoses(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.do(Command{Name: "buzz", Team: 0})
	h.answer(h.ans(1))
	h.answer(h.ans(4))
	if r := h.round(); r.Faceoff.Winner != 0 {
		t.Fatalf("winner %d, want 0", r.Faceoff.Winner)
	}
	h.do(Command{Name: "choose", Play: false})
	if r := h.round(); r.Control != 1 {
		t.Fatalf("passing should give team 1 control, got %d", r.Control)
	}
}

func TestFaceoffWrongThenValid(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.do(Command{Name: "buzz", Team: 0})
	h.answer("nothing like it")
	h.answer(h.ans(5))
	if r := h.round(); r.Faceoff.Winner != 1 {
		t.Fatalf("winner %d, want 1", r.Faceoff.Winner)
	}
}

func TestFaceoffBothWrongRotates(t *testing.T) {
	h := newHarness(t)
	h.start()
	g := h.s.Game
	first := h.round().Faceoff.Players
	h.do(Command{Name: "buzz", Team: 0})
	h.answer("nope")
	h.answer("nope again")
	h.phase(PhaseFaceoff)
	f := h.round().Faceoff
	if f.Players == first || f.Players[0] != g.Order[0][1] || f.Players[1] != g.Order[1][1] {
		t.Fatalf("contestants should rotate: %v -> %v", first, f.Players)
	}
	if f.First != -1 {
		t.Fatal("the retry should wait for a buzz")
	}
}

func TestClarifyAndRevealedDontStrike(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	player := h.s.Game.PlayNext[0]
	h.answer(h.ans(0)) // already on the board
	if r := h.round(); r.Strikes != 0 || h.s.Event.Outcome != "revealed" || h.s.Game.PlayNext[0] != player {
		t.Fatalf("revealed answer: strikes %d outcome %s", r.Strikes, h.s.Event.Outcome)
	}
}

func TestPlayRotationAndSteal(t *testing.T) {
	h := newHarness(t)
	h.start()
	g := h.s.Game
	h.winFaceoff(0)
	fo := h.round().Faceoff.Players[0]
	want := g.Order[0][(slices.Index(g.Order[0], fo)+1)%3]
	if p := h.s.View(RoleTV, h.now).Round.ActivePlayer; p.ID != want {
		t.Fatalf("first player after the face-off should be %s, got %s", want, p.ID)
	}
	h.answer(h.ans(1)) // +25
	h.answer("wrong one")
	h.answer("wrong two")
	h.phase(PhasePlay)
	h.answer("wrong three")
	h.phase(PhaseSteal)
	if v := h.s.View(RoleTV, h.now).Round; v.Active != 1 || v.Strikes != 3 {
		t.Fatalf("steal: active %d strikes %d", v.Active, v.Strikes)
	}
	h.answer(h.ans(2)) // +15, stolen
	h.phase(PhaseRoundOver)
	if g.Scores != [2]int{0, 80} {
		t.Fatalf("scores %v, want [0 80]", g.Scores)
	}
	v := h.s.View(RoleTV, h.now)
	for _, slot := range v.Round.Slots {
		if !slot.Shown {
			t.Fatal("every answer should show after the round")
		}
	}
	if v.Summary == nil || v.Summary.Winner != 1 || v.Summary.Awarded != 80 {
		t.Fatalf("summary %+v", v.Summary)
	}
}

func TestFailedStealPaysControllingTeam(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(1)
	for range 3 {
		h.answer("miss")
	}
	h.answer("still a miss")
	h.phase(PhaseRoundOver)
	if h.s.Game.Scores != [2]int{0, 40} {
		t.Fatalf("scores %v", h.s.Game.Scores)
	}
}

// clearBoard plays the rest of the board for the team in control.
func (h *harness) clearBoard() {
	r := h.round()
	for k := range r.Question.Answers {
		if !r.Found[k] {
			h.answer(h.ans(k))
		}
	}
	h.phase(PhaseRoundOver)
}

func TestMultipliersAndWinningScore(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	h.clearBoard() // 100
	for _, want := range []int{200, 400} {
		h.do(Command{Name: "next"})
		h.do(Command{Name: "next"})
		h.winFaceoff(0)
		h.clearBoard()
		if h.s.Game.Scores[0] != want {
			t.Fatalf("score %d, want %d", h.s.Game.Scores[0], want)
		}
	}
	if h.round().Multiplier != 2 || h.s.Game.Winner != 0 {
		t.Fatalf("round 3 should double and end the game: mult %d winner %d", h.round().Multiplier, h.s.Game.Winner)
	}
	if v := h.s.View(RoleTV, h.now); !v.Summary.GameOver {
		t.Fatal("summary should say the game is over")
	}
	h.do(Command{Name: "next"})
	h.phase(PhaseGameOver)
}

func TestSuddenDeath(t *testing.T) {
	h := newHarness(t)
	h.start()
	for n := 1; n <= 4; n++ {
		h.do(Command{Name: "buzz", Team: n % 2})
		h.answer(h.ans(5))
		h.answer("miss")
		h.do(Command{Name: "choose", Play: true})
		for range 3 {
			h.answer("miss")
		}
		h.answer("miss")
		h.phase(PhaseRoundOver)
		h.do(Command{Name: "next"})
		h.do(Command{Name: "next"})
	}
	r := h.round()
	if !r.Sudden || r.Multiplier != 3 || r.Number != 5 {
		t.Fatalf("round 5 should be triple sudden death: %+v", r.Number)
	}
	before := h.s.Game.Scores
	h.do(Command{Name: "buzz", Team: 1})
	h.answer(h.ans(2))
	h.answer(h.ans(1)) // team 0 beats it
	h.phase(PhaseRoundOver)
	if h.s.Game.Winner != 0 || h.s.Game.Scores[0] != before[0]+25*3 {
		t.Fatalf("winner %d score %d", h.s.Game.Winner, h.s.Game.Scores[0])
	}
}

func TestUndo(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	h.answer("miss")
	if h.round().Strikes != 1 {
		t.Fatal("expected a strike")
	}
	seq := h.s.Event.Seq
	h.do(Command{Name: "undo"})
	if h.round().Strikes != 0 || h.s.Event.Seq <= seq || h.s.Event.Kind != "undo" {
		t.Fatalf("undo: strikes %d event %+v", h.round().Strikes, h.s.Event)
	}
	h.do(Command{Name: "undo"})
	h.phase(PhasePlayOrPass)
}

func TestRulingCorrections(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	h.answer("completely off") // a transcription error
	if h.round().Strikes != 1 {
		t.Fatal("expected a strike")
	}
	h.do(Command{Name: "rejudge", Text: h.ans(1)})
	if r := h.round(); r.Strikes != 0 || !r.Found[1] {
		t.Fatalf("rejudge: strikes %d found %v", r.Strikes, r.Found)
	}
	h.do(Command{Name: "ruleWrong"})
	if r := h.round(); r.Strikes != 1 || r.Found[1] || r.Bank != 40 {
		t.Fatalf("ruleWrong: strikes %d found %v bank %d", r.Strikes, r.Found, r.Bank)
	}
	h.do(Command{Name: "forgiveStrike"})
	if h.round().Strikes != 0 {
		t.Fatal("forgive should remove the strike")
	}
	h.fail(Command{Name: "rejudge", Text: "x"}) // the last event isn't a guess any more
}

func TestAdminTools(t *testing.T) {
	h := newHarness(t)
	h.start()
	old := h.round().Question.ID
	h.do(Command{Name: "skipQuestion"})
	if h.round().Question.ID == old {
		t.Fatal("skip should change the board")
	}
	g := h.s.Game
	other := g.Order[0][2]
	h.do(Command{Name: "setContestant", Player: other})
	if h.round().Faceoff.Players[0] != other {
		t.Fatal("contestant not changed")
	}
	h.do(Command{Name: "adjustScore", Team: 1, Delta: 25})
	h.do(Command{Name: "adjustScore", Team: 1, Delta: -100})
	if g.Scores[1] != 0 {
		t.Fatalf("score %d, want 0", g.Scores[1])
	}
	h.do(Command{Name: "pause"})
	if err := h.fail(Command{Name: "buzz", Team: 0}); err != ErrPaused {
		t.Fatalf("got %v", err)
	}
	h.do(Command{Name: "resume"})
	h.do(Command{Name: "endGame"})
	h.phase(PhaseLobby)
}

func (h *harness) playToFastMoney() {
	h.start()
	h.winFaceoff(0)
	h.clearBoard()
	h.do(Command{Name: "adjustScore", Team: 0, Delta: 250})
	// a team crossing the target by adjustment wins when the next round ends
	h.do(Command{Name: "next"})
	h.do(Command{Name: "next"})
	h.winFaceoff(0)
	h.clearBoard()
	h.do(Command{Name: "next"})
	h.phase(PhaseGameOver)
	h.do(Command{Name: "next"})
	h.phase(PhaseFMSetup)
}

func TestFastMoney(t *testing.T) {
	h := newHarness(t)
	h.playToFastMoney()
	g := h.s.Game
	p1, p2 := g.Order[0][0], g.Order[0][1]
	h.fail(Command{Name: "fmChoose", Players: []string{p1, p1}})
	h.do(Command{Name: "fmChoose", Players: []string{p1, p2}})
	h.phase(PhaseFMReady)
	q := func(i int) *questions.Question { return &h.s.Game.FM.Questions[i] }
	h.do(Command{Name: "fmStart"})
	h.phase(PhaseFMTurn)
	if v := h.s.View(RoleTV, h.now).FM; v.RemainingMs != 45000 || v.Question != q(0).Text {
		t.Fatalf("fm view %+v", v)
	}
	h.do(Command{Name: "fmAnswer", Text: q(0).Answers[0].Text}) // 40
	h.do(Command{Name: "fmPass"})                               // pass q2
	h.do(Command{Name: "fmAnswer", Text: q(2).Answers[1].Text}) // 25
	h.do(Command{Name: "fmAnswer", Text: "nothing"})            // 0
	h.do(Command{Name: "fmAnswer", Text: q(4).Answers[0].Text}) // 40
	if h.s.Game.FM.Current != 1 {
		t.Fatalf("should come back to the passed question, at %d", h.s.Game.FM.Current)
	}
	h.now = h.now.Add(46 * time.Second)
	if !h.s.Tick(h.now) {
		t.Fatal("the timer should end the turn")
	}
	h.phase(PhaseFMReview)
	if err := h.fail(Command{Name: "fmAnswer", Text: "late"}); !strings.Contains(err.Error(), "Time is up") {
		t.Fatalf("got %v", err)
	}
	h.fail(Command{Name: "fmEdit", Index: 1, Text: "late answer"})
	h.do(Command{Name: "fmEdit", Index: 3, Text: q(3).Answers[0].Text}) // fix a typo: 40
	h.do(Command{Name: "fmFinalize"})
	h.phase(PhaseFMReady)
	if h.s.Game.FM.Turn != 1 || h.s.Game.FM.Remaining != 60000 {
		t.Fatalf("second turn: %d %d", h.s.Game.FM.Turn, h.s.Game.FM.Remaining)
	}
	h.do(Command{Name: "fmStart"})
	if c := h.s.View(RoleController, h.now).Control; c.Prior != q(0).Answers[0].Text {
		t.Fatalf("controller should see the first answer, got %q", c.Prior)
	}
	if strings.Contains(mustJSON(h.s.View(RoleTV, h.now)), q(0).Answers[0].Text) {
		t.Fatal("the TV must not show the first contestant's answers during the second turn")
	}
	h.do(Command{Name: "fmAnswer", Text: q(0).Answers[0].Text + "s"})
	if h.s.Event.Kind != "fm_duplicate" || h.s.Game.FM.Current != 0 {
		t.Fatalf("duplicate not caught: %+v", h.s.Event)
	}
	h.do(Command{Name: "fmAnswer", Text: q(0).Answers[1].Text}) // 25
	for i := 1; i < 5; i++ {
		h.do(Command{Name: "fmAnswer", Text: q(i).Answers[2].Text}) // 15 each
	}
	h.phase(PhaseFMReview)
	h.do(Command{Name: "fmFinalize"})
	h.phase(PhaseFMReveal)
	// Each player's answers show when their column starts; points come one at a time.
	for step := range 11 {
		rows := h.s.View(RoleTV, h.now).FM.Rows
		for p := range 2 {
			for i, row := range rows[p] {
				shown, scored := step >= p*5, step > p*5+i
				if row.Shown != shown || !shown && row.Text != "" || row.Scored != scored || !scored && row.Points != 0 {
					t.Fatalf("step %d player %d answer %d: %+v", step, p, i, row)
				}
			}
		}
		if step < 10 {
			if step == 3 {
				h.fail(Command{Name: "next"}) // Celebrate isn't offered mid-reveal
			}
			h.do(Command{Name: "fmReveal"})
		}
	}
	v := h.s.View(RoleTV, h.now).FM
	want := 40 + 25 + 0 + 40 + 40 + 25 + 15*4
	if v.Total != want || !v.Won || !v.Final {
		t.Fatalf("total %d won %v, want %d", v.Total, v.Won, want)
	}
	h.do(Command{Name: "next"}) // the phone's Celebrate button
	h.phase(PhaseFinale)
	h.do(Command{Name: "next"})
	h.phase(PhaseHighlights)
	hl := h.s.View(RoleTV, h.now).Highlights
	if len(hl.Awards) == 0 || len(hl.Tonight) == 0 {
		t.Fatalf("highlights %+v", hl)
	}
	h.do(Command{Name: "next"})
	h.phase(PhaseLobby)
	if h.s.Games != 1 || h.s.Totals[p1].FastMoney != 145 {
		t.Fatalf("totals not kept: games %d %+v", h.s.Games, h.s.Totals[p1])
	}
	if h.s.CanUndo() {
		t.Fatal("the lobby has nothing to undo")
	}
}

func TestFastMoneyPauseStopsTheClock(t *testing.T) {
	h := newHarness(t)
	h.playToFastMoney()
	g := h.s.Game
	h.do(Command{Name: "fmChoose", Players: []string{g.Order[0][0], g.Order[1][0]}})
	h.do(Command{Name: "fmStart"})
	h.now = h.now.Add(10 * time.Second)
	h.do(Command{Name: "pause"})
	h.now = h.now.Add(5 * time.Minute)
	if h.s.Tick(h.now) {
		t.Fatal("a paused turn mustn't time out")
	}
	h.do(Command{Name: "resume"})
	if ms := h.s.View(RoleTV, h.now).FM.RemainingMs; ms != 35000 {
		t.Fatalf("remaining %d, want 35000", ms)
	}
	if d := h.s.Deadline(); !d.Equal(h.now.Add(35 * time.Second)) {
		t.Fatalf("deadline %v", d)
	}
}

func TestSkipFastMoney(t *testing.T) {
	h := newHarness(t)
	h.playToFastMoney()
	h.do(Command{Name: "skipFastMoney"})
	h.phase(PhaseFinale)
	if v := h.s.View(RoleTV, h.now); !v.FM.Skipped {
		t.Fatal("skipped flag missing")
	}
}

func TestSessionSurvivesJSON(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	h.answer(h.ans(2))
	data, err := json.Marshal(h.s)
	if err != nil {
		t.Fatal(err)
	}
	var back Session
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	h.s = &back
	h.answer(h.ans(3))
	if r := h.round(); r.Bank != 40+15+10 {
		t.Fatalf("bank %d after reload", r.Bank)
	}
}

func TestQuestionsAreNotRepeated(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.do(Command{Name: "endGame"})
	h.start()
	seen := map[string]bool{}
	for _, id := range h.s.Used {
		if seen[id] {
			t.Fatalf("question %s used twice", id)
		}
		seen[id] = true
	}
	if len(h.s.Used) != 2 {
		t.Fatalf("used %v", h.s.Used)
	}
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// broadGuesses gives every synthetic board a clarification naming its top two answers.
type broadGuesses struct{}

func (broadGuesses) Aliases(id string) *questions.QuestionAliases {
	return &questions.QuestionAliases{QuestionID: id, Clarifications: []questions.Clarification{
		{Guess: "phonetic word", AnswerIDs: []string{id + "_a01", id + "_a02"}},
	}}
}

func TestFastMoneyBroadGuesses(t *testing.T) {
	h := newHarness(t)
	h.env.Judge = judge.New(broadGuesses{})
	h.playToFastMoney()
	g := h.s.Game
	h.do(Command{Name: "fmChoose", Players: []string{g.Order[0][0], g.Order[0][1]}})
	h.do(Command{Name: "fmStart"})
	h.do(Command{Name: "fmAnswer", Text: "phonetic word"})
	if h.s.Event.Kind != "fm_clarify" || h.s.Game.FM.Current != 0 || h.s.Game.FM.Entries[0][0].Done {
		t.Fatalf("a broad guess should ask for more, got %+v", h.s.Event)
	}
	for range 5 {
		h.do(Command{Name: "fmAnswer", Text: "nothing"})
	}
	h.phase(PhaseFMReview)
	if err := h.fail(Command{Name: "fmEdit", Index: 2, Text: "phonetic word"}); !strings.Contains(err.Error(), "more specifically") {
		t.Fatalf("a broad correction should be refused, got %v", err)
	}
	if e := h.s.Game.FM.Entries[0][2]; e.Text != "nothing" || e.Points != 0 {
		t.Fatalf("a refused correction changed the entry: %+v", e)
	}
}

// secret is hidden text and where it comes from, for reporting by ID.
type secret struct{ question, kind string }

// checkNoLeakStrict fails if any string in either view is a hidden answer,
// alias or clarification of a board in play. Public strings are allowed:
// question text, revealed answers and what a player typed.
func (h *harness) checkNoLeakStrict() {
	h.t.Helper()
	g := h.s.Game
	hidden := map[string]secret{}
	public := map[string]bool{}
	norm := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	addBoard := func(q *questions.Question, found []bool, all bool) {
		public[norm(q.Text)] = true
		for _, x := range q.Qualifiers {
			public[norm(x)] = true
		}
		meta := h.meta.Aliases(q.ID)
		for i, a := range q.Answers {
			if all || found != nil && found[i] {
				public[norm(a.Text)] = true
				continue
			}
			hidden[norm(a.Text)] = secret{q.ID, "answer"}
			for _, w := range meta.Accepted(a.ID) {
				hidden[norm(w)] = secret{q.ID, "alias"}
			}
		}
		if meta != nil && !all {
			for _, c := range meta.Clarifications {
				hidden[norm(c.Guess)] = secret{q.ID, "clarification"}
			}
		}
	}
	if r := g.round(); r != nil {
		addBoard(&r.Question, r.Found, r.ShowAll)
	}
	if fm := g.FM; fm != nil {
		for i := range fm.Questions {
			addBoard(&fm.Questions[i], nil, false)
		}
		for t := range 2 {
			for _, e := range fm.Entries[t] {
				public[norm(e.Text)] = true
			}
		}
	}
	for _, p := range h.s.Players {
		public[norm(p.Name)] = true
	}
	for _, role := range []Role{RoleTV, RoleController} {
		v := h.s.View(role, h.now)
		public[norm(v.Event.Text)] = true
		var tree any
		if err := json.Unmarshal([]byte(mustJSON(v)), &tree); err != nil {
			h.t.Fatal(err)
		}
		walkStrings(tree, "", func(path, s string) {
			if fixedField.MatchString(path) {
				return // the app's own words: "tv", "faceoff", "correct", "Round 2"
			}
			n := norm(s)
			if sec, ok := hidden[n]; ok && !public[n] {
				h.t.Fatalf("%s view in phase %s holds a hidden %s of question %s at %s", role, h.s.Phase, sec.kind, sec.question, path)
			}
		})
	}
}

// fixedField matches view fields whose values come from the app, not the survey.
var fixedField = regexp.MustCompile(`(^\.role|\.phase|\.kind|\.outcome|\.label|\.progress\[\d+\]|\.results\[\d+\])$`)

// walkStrings calls f with every string in a decoded JSON value and its path.
func walkStrings(v any, path string, f func(path, s string)) {
	switch x := v.(type) {
	case string:
		f(path, x)
	case []any:
		for i, e := range x {
			walkStrings(e, fmt.Sprintf("%s[%d]", path, i), f)
		}
	case map[string]any:
		for k, e := range x {
			walkStrings(e, path+"."+k, f)
		}
	}
}

// toSteal plays the current board to three strikes after one correct answer.
func (h *harness) toSteal() {
	h.t.Helper()
	h.winFaceoff(0) // 40 in the bank
	for _, g := range []string{"miss one", "miss two", "miss three"} {
		h.answer(g)
	}
	h.phase(PhaseSteal)
}

func TestCorrectFailedStealAfterReveal(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.toSteal()
	h.answer("garbled steal") // really the second answer, typed wrong
	h.phase(PhaseRoundOver)
	r := h.round()
	if r.Winner != 0 || h.s.Game.Scores != [2]int{40, 0} || !r.ShowAll {
		t.Fatalf("before: winner %d scores %v", r.Winner, h.s.Game.Scores)
	}
	// The board is up; the host sees the steal was right and corrects it.
	if c := h.s.View(RoleController, h.now).Control; c.LastGuess == nil || c.LastGuess.Text != "garbled steal" {
		t.Fatalf("the phone should offer the steal for correction, got %+v", c.LastGuess)
	}
	h.do(Command{Name: "rejudge", Text: h.ans(1)})
	h.phase(PhaseRoundOver)
	r = h.round()
	if r.Winner != 1 || r.Awarded != 65 || h.s.Game.Scores != [2]int{0, 65} {
		t.Fatalf("after: winner %d awarded %d scores %v", r.Winner, r.Awarded, h.s.Game.Scores)
	}
	h.do(Command{Name: "ruleWrong"}) // and back again
	if r := h.round(); r.Winner != 0 || h.s.Game.Scores != [2]int{40, 0} {
		t.Fatalf("rule wrong: winner %d scores %v", r.Winner, h.s.Game.Scores)
	}
}

func TestCorrectThirdStrike(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.toSteal()
	h.do(Command{Name: "rejudge", Text: h.ans(2)}) // the third "miss" was right
	h.phase(PhasePlay)
	if r := h.round(); r.Strikes != 2 || !r.Found[2] || r.Bank != 55 {
		t.Fatalf("strikes %d found %v bank %d", r.Strikes, r.Found, r.Bank)
	}
}

func TestRuleWrongAfterBoardCleared(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	for i := 1; i < len(h.round().Question.Answers)-1; i++ {
		h.answer(h.ans(i))
	}
	h.answer("lucky guess") // ruled correct by mistake: pretend with a forced ruling
	h.do(Command{Name: "rejudge", Text: h.ans(5)})
	h.phase(PhaseRoundOver)
	won := h.s.Game.Scores[0]
	h.do(Command{Name: "ruleWrong"}) // the last answer wasn't really on the board
	h.phase(PhasePlay)
	if r := h.round(); r.Strikes != 1 || r.Found[5] || h.s.Game.Scores[0] != 0 || won != 100 {
		t.Fatalf("strikes %d found %v scores %v (was %d)", r.Strikes, r.Found, h.s.Game.Scores, won)
	}
}

func TestCorrectSuddenDeathFaceoff(t *testing.T) {
	h := newHarness(t)
	h.start()
	for range RegularRounds {
		h.do(Command{Name: "buzz", Team: 0})
		h.answer("nothing")
		h.answer("nothing either")
		h.do(Command{Name: "buzz", Team: 1}) // the next pair tries the same board
		h.answer(h.ans(5))
		h.answer("nothing")
		h.phase(PhasePlayOrPass)
		h.do(Command{Name: "choose", Play: true})
		for range MaxStrikes {
			h.answer("miss")
		}
		h.answer("miss")
		h.phase(PhaseRoundOver)
		h.do(Command{Name: "next"})
		h.do(Command{Name: "next"})
	}
	if !h.round().Sudden {
		t.Fatal("expected sudden death")
	}
	h.do(Command{Name: "buzz", Team: 1})
	h.answer(h.ans(1))
	h.answer("typo for the top answer") // team 0 really said the top answer
	h.phase(PhaseRoundOver)
	if h.s.Game.Winner != 1 {
		t.Fatalf("before: winner %d", h.s.Game.Winner)
	}
	h.do(Command{Name: "rejudge", Text: h.ans(0)})
	h.phase(PhaseRoundOver)
	if h.s.Game.Winner != 0 {
		t.Fatalf("after: the game should go to team 0, winner %d scores %v", h.s.Game.Winner, h.s.Game.Scores)
	}
}

func TestNoCorrectionOnceTheNextRoundStarts(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.toSteal()
	h.answer("garbled steal")
	h.do(Command{Name: "next"})
	if c := h.s.View(RoleController, h.now).Control; c.LastGuess != nil {
		t.Fatal("the phone shouldn't offer a correction after moving on")
	}
	h.fail(Command{Name: "rejudge", Text: "anything"})
}
