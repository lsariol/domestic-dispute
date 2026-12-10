package judge

import (
	"os"
	"testing"

	"github.com/lsariol/feud/internal/questions"
)

// TestCatalogue checks the judge against a real questions folder named by
// FEUD_QUESTIONS. It reports IDs and counts only, never question content.
func TestCatalogue(t *testing.T) {
	dir := os.Getenv("FEUD_QUESTIONS")
	if dir == "" || dir == "demo" {
		t.Skip("set FEUD_QUESTIONS to a questions folder to check it")
	}
	bank, rep, err := questions.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	j := New(bank)
	var answers, selfFail, revealedFail, aliases, aliasFail, clarify, clarifyFail int
	for _, q := range bank.All() {
		none := make([]bool, len(q.Answers))
		for i, a := range q.Answers {
			answers++
			if r := j.Judge(q, a.Text, none); r.Outcome != Correct || r.Answer != i {
				selfFail++
				t.Logf("answer %s isn't accepted as itself (%s)", a.ID, r.Outcome)
			}
			shown := make([]bool, len(q.Answers))
			shown[i] = true
			if r := j.Judge(q, a.Text, shown); r.Outcome != Revealed {
				revealedFail++
				t.Logf("answer %s isn't recognised once revealed (%s)", a.ID, r.Outcome)
			}
			meta := bank.Aliases(q.ID)
			for k, w := range meta.Accepted(a.ID) {
				aliases++
				if r := j.Judge(q, w, none); r.Outcome != Correct || r.Answer != i {
					aliasFail++
					t.Logf("alias %d of answer %s rules %s", k+1, a.ID, r.Outcome)
				}
			}
		}
		if meta := bank.Aliases(q.ID); meta != nil {
			for k, c := range meta.Clarify {
				clarify++
				if r := j.Judge(q, c.Guess, make([]bool, len(q.Answers))); r.Outcome != Clarify {
					clarifyFail++
					t.Logf("clarification %d of question %s rules %s", k+1, q.ID, r.Outcome)
				}
			}
		}
	}
	t.Logf("questions %d, answers %d: %d not accepted as themselves, %d not recognised once revealed", rep.Included, answers, selfFail, revealedFail)
	t.Logf("aliases %d: %d not accepted; clarifications %d: %d not triggered", aliases, aliasFail, clarify, clarifyFail)
	if selfFail+revealedFail+aliasFail+clarifyFail > 0 {
		t.Fail()
	}
}
