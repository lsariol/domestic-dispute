package game

import (
	"math/rand/v2"
	"os"
	"testing"

	"github.com/lsariol/feud/internal/judge"
	"github.com/lsariol/feud/internal/questions"
)

// bankDeck draws from a real catalogue, as the server does.
type bankDeck struct {
	bank *questions.Bank
	rng  *rand.Rand
}

func (d bankDeck) Pick(m questions.Mode, exclude map[string]bool) (*questions.Question, bool) {
	return d.bank.Pick(m, exclude, nil, d.rng)
}

func (d bankDeck) PickFastMoney(n int, exclude map[string]bool) ([]*questions.Question, bool) {
	return d.bank.PickFastMoney(n, exclude, nil, d.rng)
}

// TestProductionGames plays a night of complete games, rematches included,
// on the questions folder named by FEUD_QUESTIONS. Every view is checked for
// hidden answers, aliases and clarifications; output names IDs only.
func TestProductionGames(t *testing.T) {
	dir := os.Getenv("FEUD_QUESTIONS")
	if dir == "" || dir == "demo" {
		t.Skip("set FEUD_QUESTIONS to a questions folder to play it")
	}
	bank, _, err := questions.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.meta = bank
	h.env.Deck = bankDeck{bank: bank, rng: rand.New(rand.NewPCG(7, 8))}
	h.env.Judge = judge.New(bank)

	const games = 8
	fmWon, rounds, sudden := 0, 0, 0
	for n := range games {
		h.phase(PhaseLobby)
		h.start()
		for h.s.Phase != PhaseGameOver {
			if h.s.Phase == PhaseRoundIntro {
				h.do(Command{Name: "next"})
			}
			r := h.round()
			rounds++
			mode := questions.MainGame
			if r.Sudden {
				mode = questions.SuddenDeath
				sudden++
			}
			if !bank.InMode(r.Question.ID, mode) {
				t.Fatalf("game %d round %d: question %s isn't eligible for %s", n+1, r.Number, r.Question.ID, mode)
			}
			team := n % 2
			h.do(Command{Name: "buzz", Team: team})
			h.answer(h.ans(0))
			if r.Sudden {
				h.phase(PhaseRoundOver)
			} else {
				h.phase(PhasePlayOrPass)
				h.do(Command{Name: "choose", Play: true})
				if n == 1 {
					h.strikeOut() // low scores: this game goes to sudden death
				} else {
					h.playBoard(bank)
				}
			}
			h.do(Command{Name: "next"})
		}
		h.do(Command{Name: "next"})
		h.phase(PhaseFMSetup)
		if h.playFastMoney(bank) {
			fmWon++
		}
		h.do(Command{Name: "next"})
		h.phase(PhaseHighlights)
		h.do(Command{Name: "next"})
	}
	seen := map[string]bool{}
	for _, id := range h.s.Used {
		if seen[id] {
			t.Fatalf("question %s was played twice in one session", id)
		}
		seen[id] = true
	}
	if sudden == 0 {
		t.Errorf("no game reached sudden death")
	}
	t.Logf("%d games, %d rounds (%d sudden death), %d different questions, Fast Money won %d of %d", games, rounds, sudden, len(seen), fmWon, games)
	if fmWon != games {
		t.Errorf("Fast Money played with the top two answers should always win")
	}
}

// strikeOut takes three strikes and a failed steal: only the face-off
// answer is banked.
func (h *harness) strikeOut() {
	h.t.Helper()
	for range MaxStrikes {
		h.answer("zzqx nothing like it")
	}
	h.phase(PhaseSteal)
	h.answer("qqzx nothing at all")
	h.phase(PhaseRoundOver)
}

// playBoard plays the board in control: a wrong guess for a strike, the
// second answer by an alias where one is accepted outright, a repeat, then
// the rest by their survey wording.
func (h *harness) playBoard(bank *questions.Bank) {
	h.t.Helper()
	r := h.round()
	h.answer("zzqx nothing like it")
	if r.Strikes != 1 {
		h.t.Fatalf("question %s: a nonsense guess should strike", r.Question.ID)
	}
	h.answer(h.ans(0))
	if h.s.Event.Outcome != string(judge.Revealed) || r.Strikes != 1 {
		h.t.Fatalf("question %s: a revealed answer should be recognised without a strike", r.Question.ID)
	}
	for i, a := range r.Question.Answers {
		if r.Found[i] {
			continue
		}
		guess := a.Text
		if i == 1 {
			for _, w := range bank.Aliases(r.Question.ID).Accepted(a.ID) {
				if res := h.env.Judge.Judge(&r.Question, w, r.Found); res.Outcome == judge.Correct && res.Answer == i {
					guess = w
					break
				}
			}
		}
		h.answer(guess)
		if !r.Found[i] {
			h.t.Fatalf("question %s: answer %s wasn't accepted", r.Question.ID, a.ID)
		}
		if h.s.Phase != PhasePlay {
			break
		}
	}
	h.phase(PhaseRoundOver)
}

// playFastMoney plays both turns with the top two answers, the second
// player first repeating the first player's answer. It reports a win.
func (h *harness) playFastMoney(bank *questions.Bank) bool {
	h.t.Helper()
	g := h.s.Game
	fm := g.FM
	h.do(Command{Name: "fmChoose", Players: []string{g.Order[fm.Team][0], g.Order[1-fm.Team][0]}})
	total := 0
	for i, q := range fm.Questions {
		if !bank.InMode(q.ID, questions.FastMoney) {
			h.t.Fatalf("Fast Money question %d (%s) isn't eligible", i+1, q.ID)
		}
		total += q.TopTwo()
	}
	if total < questions.FastMoneyTarget {
		h.t.Fatalf("Fast Money set can reach %d points, under %d", total, questions.FastMoneyTarget)
	}
	for turn := range 2 {
		h.do(Command{Name: "fmStart"})
		for i := range FMQuestions {
			q := fm.Questions[i]
			if turn == 1 {
				h.do(Command{Name: "fmAnswer", Text: q.Answers[0].Text})
				if h.s.Event.Kind != "fm_duplicate" {
					h.t.Fatalf("Fast Money question %s: a repeated answer wasn't caught", q.ID)
				}
			}
			h.do(Command{Name: "fmAnswer", Text: q.Answers[turn].Text})
		}
		h.phase(PhaseFMReview)
		h.do(Command{Name: "fmFinalize"})
	}
	h.phase(PhaseFMReveal)
	h.do(Command{Name: "fmRevealAll"})
	v := h.s.View(RoleTV, h.now).FM
	h.do(Command{Name: "next"}) // the phone's Celebrate button
	h.phase(PhaseFinale)
	return v.Won
}
