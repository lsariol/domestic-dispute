package judge

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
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
	for _, w := range rep.Warnings {
		t.Logf("warning: %s", w)
	}
	t.Logf("catalogue %d, playable %d, answers %d; main %d, fast money %d, sudden death %d",
		rep.Catalogue, rep.Included, rep.Answers, rep.ByMode[questions.MainGame], rep.ByMode[questions.FastMoney], rep.ByMode[questions.SuddenDeath])
	t.Logf("metadata: %d questions, %d answers, %d aliases, %d clarifications, %d answers without a record",
		rep.AliasQuestion, rep.AliasAnswers, rep.AliasWordings, rep.AliasClarify, rep.NoMetadata)
	if want := os.Getenv("FEUD_EXPECT"); want == "production" {
		checkCounts(t, rep)
	}
	modes := checkSource(t, dir, bank)
	checkJudging(t, bank)
	checkCrossBoard(t, bank)
	checkDraws(t, bank, modes)
}

// checkCounts compares the load with the production catalogue's known size.
func checkCounts(t *testing.T, rep questions.Report) {
	got := []int{rep.Catalogue, rep.Included, rep.Answers, rep.AliasWordings, rep.AliasClarify, rep.ByMode[questions.FastMoney], rep.ByMode[questions.SuddenDeath], rep.ByMode[questions.MainGame], rep.AliasAnswers, rep.NoMetadata}
	want := []int{583, 354, 2697, 7215, 1023, 164, 97, 354, 2697, 0}
	if !slices.Equal(got, want) {
		t.Errorf("counts %v, want %v", got, want)
	}
}

// checkSource rereads the raw files: wording and points are unchanged and
// excluded questions aren't loaded. It returns each mode's question IDs.
func checkSource(t *testing.T, dir string, bank *questions.Bank) map[questions.Mode]map[string]bool {
	var cat struct {
		Questions []struct {
			ID       string             `json:"id"`
			Question string             `json:"question"`
			Answers  []questions.Answer `json:"answers"`
		} `json:"questions"`
	}
	var meta []struct {
		ID      string   `json:"question_id"`
		Include bool     `json:"include"`
		Modes   []string `json:"game_modes"`
	}
	readFile(t, filepath.Join(dir, questions.CatalogueFile), &cat)
	readFile(t, filepath.Join(dir, questions.QuestionMetaFile), &meta)
	raw := map[string]int{}
	for i, q := range cat.Questions {
		raw[q.ID] = i
	}
	changed, excludedLoaded := 0, 0
	modes := map[questions.Mode]map[string]bool{}
	for _, m := range meta {
		q, ok := bank.Get(m.ID)
		if !m.Include {
			if ok {
				excludedLoaded++
			}
			continue
		}
		for _, md := range m.Modes {
			if modes[questions.Mode(md)] == nil {
				modes[questions.Mode(md)] = map[string]bool{}
			}
			modes[questions.Mode(md)][m.ID] = true
		}
		rq := cat.Questions[raw[m.ID]]
		if !ok || q.Text != rq.Question || len(q.Answers) != len(rq.Answers) {
			changed++
			continue
		}
		for _, ra := range rq.Answers {
			i := slices.IndexFunc(q.Answers, func(a questions.Answer) bool { return a.ID == ra.ID })
			if i < 0 || q.Answers[i].Text != ra.Text || q.Answers[i].Points != ra.Points || q.Answers[i].Rank != ra.Rank {
				changed++
			}
		}
	}
	t.Logf("source: %d questions or answers differ from the files, %d excluded questions loaded", changed, excludedLoaded)
	if changed+excludedLoaded > 0 {
		t.Fail()
	}
	return modes
}

func readFile(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatal(err)
	}
}

// checkJudging rules on every original answer, alias, compound part and
// clarification, and counts how each came out.
func checkJudging(t *testing.T, bank *questions.Bank) {
	j := New(bank)
	type tally map[string]int
	orig, shown, alias, part, clar := tally{}, tally{}, tally{}, tally{}, tally{}
	fail := 0
	for _, q := range bank.All() {
		none := make([]bool, len(q.Answers))
		meta := bank.Aliases(q.ID)
		ix := j.index(q)
		for i, a := range q.Answers {
			twin := false // another answer on the board has the same wording
			for k, b := range q.Answers {
				twin = twin || k != i && same(normalize(a.Text), normalize(b.Text))
			}
			r := j.Judge(q, a.Text, none)
			switch {
			case r.Outcome == Correct && r.Answer == i:
				orig["accepted"]++
			case r.Outcome == Clarify && twin:
				orig["clarify: same wording as another answer"]++
			default:
				orig["wrong: "+string(r.Outcome)]++
				fail++
				t.Logf("answer %s isn't accepted as itself (%s)", a.ID, r.Outcome)
			}
			on := make([]bool, len(q.Answers))
			on[i] = true
			if r := j.Judge(q, a.Text, on); r.Outcome == Revealed || twin {
				shown["recognised"]++
			} else {
				shown["missed: "+string(r.Outcome)]++
				fail++
				t.Logf("answer %s isn't recognised once revealed (%s)", a.ID, r.Outcome)
			}
			for k, w := range meta.Accepted(a.ID) {
				r := j.Judge(q, w, none)
				switch {
				case r.Outcome == Correct && r.Answer == i:
					alias["accepted"]++
				case r.Outcome == Clarify && len(ix.clarifyFor(normalize(w), false)) > 0:
					alias["clarify: also a clarification"]++
				case r.Outcome == Clarify:
					alias["clarify: matches several answers"]++
				case r.Outcome == Correct:
					alias["another answer's complete wording"]++
				default:
					alias["wrong: "+string(r.Outcome)]++
					fail++
					t.Logf("alias %d of answer %s rules %s", k+1, a.ID, r.Outcome)
				}
			}
			strong, _ := wordings(a.Text)
			for _, w := range strong[1:] {
				if normalize(w).joined == "" {
					continue // only symbols: nothing a player could type
				}
				r := j.Judge(q, w, none)
				switch {
				case r.Outcome == Correct && r.Answer == i:
					part["accepted"]++
				case r.Outcome == Clarify:
					part["clarify"]++
				case r.Outcome == Correct:
					part["another answer's complete wording"]++
				default:
					part["wrong: "+string(r.Outcome)]++
					fail++
					t.Logf("a part of answer %s rules %s", a.ID, r.Outcome)
				}
			}
		}
		if meta == nil {
			continue
		}
		for k, c := range meta.Clarifications {
			r := j.Judge(q, c.Guess, none)
			g := normalize(c.Guess)
			full := -1
			for i := range q.Answers {
				if slices.ContainsFunc(ix.full[i], func(f form) bool { return same(f, g) }) {
					full = i
				}
			}
			switch {
			case r.Outcome == Clarify:
				clar["clarify"]++
			case r.Outcome == Correct && r.Answer == full:
				clar["accepted: a complete survey answer"]++
			default:
				clar["wrong: "+string(r.Outcome)]++
				fail++
				t.Logf("clarification %d of question %s rules %s", k+1, q.ID, r.Outcome)
			}
		}
	}
	for _, x := range []struct {
		name string
		t    tally
	}{{"original answers", orig}, {"once revealed", shown}, {"aliases", alias}, {"compound parts", part}, {"clarifications", clar}} {
		t.Logf("%s: %v", x.name, map[string]int(x.t))
	}
	if fail > 0 {
		t.Errorf("%d rulings were wrong", fail)
	}
}

// checkDraws draws many questions per mode: each comes from its mode, and
// each Fast Money set has five different questions that can be won.
func checkDraws(t *testing.T, bank *questions.Bank, modes map[questions.Mode]map[string]bool) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, m := range []questions.Mode{questions.MainGame, questions.SuddenDeath} {
		outside, seen := 0, map[string]bool{}
		for range 5000 {
			q, _ := bank.Pick(m, nil, nil, rng)
			seen[q.ID] = true
			if !modes[m][q.ID] {
				outside++
			}
		}
		t.Logf("%s: 5000 draws, %d different questions, %d outside the mode", m, len(seen), outside)
		if outside > 0 {
			t.Fail()
		}
	}
	bad := 0
	for range 2000 {
		qs, ok := bank.PickFastMoney(5, nil, nil, rng)
		if !ok {
			t.Fatal("no Fast Money set could be drawn")
		}
		total, ids := 0, map[string]bool{}
		for _, q := range qs {
			total += q.TopTwo()
			ids[q.ID] = true
			if !modes[questions.FastMoney][q.ID] {
				bad++
			}
		}
		if total < questions.FastMoneyTarget || len(ids) != 5 {
			bad++
		}
	}
	t.Logf("fast money: 2000 sets drawn, %d unwinnable, repeating or outside the mode", bad)
	if bad > 0 {
		t.Fail()
	}
}

// checkCrossBoard judges each board's answers and aliases against other
// boards. Most should be wrong there, so the accepted count tracks how
// loose the matcher is; some are fair, when two boards share an idea.
func checkCrossBoard(t *testing.T, bank *questions.Bank) {
	j := New(bank)
	all := bank.All()
	judged, accepted, clarify := 0, 0, 0
	for qi, q := range all {
		none := make([]bool, len(q.Answers))
		for k := 1; k <= 15; k++ {
			other := all[(qi+k*23)%len(all)]
			meta := bank.Aliases(other.ID)
			for _, a := range other.Answers {
				for _, w := range append([]string{a.Text}, meta.Accepted(a.ID)...) {
					judged++
					switch j.Judge(q, w, none).Outcome {
					case Correct:
						accepted++
					case Clarify:
						clarify++
					}
				}
			}
		}
	}
	t.Logf("cross-board: %d guesses from other boards, %d accepted, %d asked to clarify", judged, accepted, clarify)
}
