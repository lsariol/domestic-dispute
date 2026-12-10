package judge

import (
	"testing"

	"github.com/lsariol/domestic-dispute/internal/questions"
)

type fakeAliases map[string]*questions.QuestionAliases

func (f fakeAliases) Aliases(id string) *questions.QuestionAliases { return f[id] }

func board(id string, answers ...string) *questions.Question {
	q := &questions.Question{ID: id, Text: "synthetic"}
	for i, a := range answers {
		q.Answers = append(q.Answers, questions.Answer{ID: id + "_a0" + string(rune('1'+i)), Rank: i + 1, Text: a, Points: 40 - i*5})
	}
	return q
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"  The Keys!! ":    "key",
		"T.V. Remote":      "tv remote",
		"Didn't sleep":     "didnt sleep",
		"Café":             "cafe",
		"Seven":            "7",
		"sleeping":         "sleep",
		"Brushing teeth":   "brush tooth",
		"Running":          "run",
		"Glasses":          "glass",
		"Puppies":          "puppy",
		"Salt & Pepper":    "salt and pepper",
		"a":                "a",
		"Tennis":           "tennis",
		"the the the cats": "cat",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDistance(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0}, {"abc", "abc", 0}, {"abc", "acb", 1}, {"kitten", "sitting", 3}, {"abc", "", 3}, {"broccoli", "brocoli", 1},
	}
	for _, c := range cases {
		if got := distance([]rune(c.a), []rune(c.b)); got != c.want {
			t.Errorf("distance(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestJudgeOriginalWording(t *testing.T) {
	q := board("q1", "Hamster", "Soccer/Football", "Remote (TV)", "Brush teeth", "Bat hitting the ball", "7")
	j := New(nil)
	none := make([]bool, len(q.Answers))
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"hamster", Correct, 0},
		{"Hampster", Correct, 0},
		{"hamsters", Correct, 0},
		{"soccer", Correct, 1},
		{"FOOTBALL", Correct, 1},
		{"the remote", Correct, 2},
		{"tv remote", Correct, 2},
		{"brushing my teeth", Correct, 3},
		{"seven", Correct, 5},
		{"bat hitting ball", Correct, 4},
		{"giraffe", Incorrect, -1},
		{"", Incorrect, -1},
		{"   ", Incorrect, -1},
		{"ham", Incorrect, -1},
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, none)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
}

func TestJudgeShortWordsNeedExactSpelling(t *testing.T) {
	q := board("q2", "Cold", "Bird", "Pig")
	j := New(nil)
	for _, g := range []string{"gold", "bord", "pug"} {
		if r := j.Judge(q, g, nil); r.Outcome != Incorrect {
			t.Errorf("Judge(%q) = %v, want incorrect", g, r.Outcome)
		}
	}
}

func TestJudgeRevealed(t *testing.T) {
	q := board("q3", "Keys", "Phone")
	j := New(nil)
	r := j.Judge(q, "my keys", []bool{true, false})
	if r.Outcome != Revealed || r.Answer != 0 {
		t.Fatalf("got %v/%d, want revealed/0", r.Outcome, r.Answer)
	}
}

func TestJudgeAmbiguousPartialAsksToClarify(t *testing.T) {
	q := board("q4", "Watch movies", "Watch sports", "Sleep")
	j := New(nil)
	r := j.Judge(q, "watching", nil)
	if r.Outcome != Clarify || len(r.Candidates) != 2 {
		t.Fatalf("got %v %v, want clarify between two", r.Outcome, r.Candidates)
	}
	if r := j.Judge(q, "watch movies", nil); r.Outcome != Correct || r.Answer != 0 {
		t.Fatalf("a full answer should win outright, got %v/%d", r.Outcome, r.Answer)
	}
	if r := j.Judge(q, "watching", []bool{true, true, false}); r.Outcome != Revealed {
		t.Fatalf("both candidates on the board should be revealed, got %v", r.Outcome)
	}
	if r := j.Judge(q, "watching", []bool{true, false, false}); r.Outcome != Clarify {
		t.Fatalf("one candidate hidden should still clarify, got %v", r.Outcome)
	}
}

func TestJudgeMetadata(t *testing.T) {
	q := board("q5", "Overslept", "Traffic", "Knife", "Scissors", "Mustard")
	meta := &questions.QuestionAliases{
		QuestionID: "q5",
		Answers: []questions.AnswerAliases{
			{AnswerID: "q5_a01", Aliases: []string{"slept in", "alarm didn't go off"}},
			{AnswerID: "q5_a02", Aliases: []string{"rush hour"}},
		},
		Clarifications: []questions.Clarification{{Guess: "something sharp", AnswerIDs: []string{"q5_a03", "q5_a04"}}},
	}
	j := New(fakeAliases{"q5": meta})
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"Slept in", Correct, 0},
		{"my alarm didnt go off", Correct, 0},
		{"rush-hour", Correct, 1},
		{"something sharp", Clarify, -1},
		{"Something sharpp", Clarify, -1},
		{"knife", Correct, 2},
		{"mustache", Incorrect, -1},
		{"mustard", Correct, 4},
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, nil)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
}

func TestJudgeCompoundAnswers(t *testing.T) {
	q := board("q7", "Beer/Hard liquor", "Cheat on wife/husband", "Hot/Cold shower", "24/7", "His/her phone", "Pizza / Ice cream", "W/o pants")
	j := New(nil)
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"beer", Correct, 0},
		{"hard liquor", Correct, 0},
		{"beer/hard liquor", Correct, 0},
		{"cheating on my husband", Correct, 1},
		{"cheat on wife", Correct, 1},
		{"cold shower", Correct, 2},
		{"24/7", Correct, 3},
		{"7", Incorrect, -1},
		{"her phone", Correct, 4},
		{"his", Incorrect, -1},
		{"ice cream", Correct, 5},
		{"pizza", Correct, 5},
		{"w", Incorrect, -1},
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, nil)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
}

func TestWordingsLeaveAbbreviationsWhole(t *testing.T) {
	for _, text := range []string{"24/7", "50/50", "W/o pants", "S/he left", "And/or"} {
		strong, _ := wordings(text)
		if len(strong) != 1 {
			t.Errorf("wordings(%q) split into %d wordings, want it kept whole", text, len(strong))
		}
	}
}

func TestJudgeClarificationConflicts(t *testing.T) {
	q := board("q8", "Wine", "Wine coolers", "Beer/Vodka", "Drinking games", "Shots")
	meta := &questions.QuestionAliases{
		QuestionID: "q8",
		Answers: []questions.AnswerAliases{
			{AnswerID: "q8_a05", Aliases: []string{"alcohol", "tequila shots"}},
		},
		Clarifications: []questions.Clarification{
			// overlaps the complete wording of answer 1
			{Guess: "wine", AnswerIDs: []string{"q8_a01", "q8_a02"}},
			// overlaps a fragment of the compound answer 3
			{Guess: "vodka", AnswerIDs: []string{"q8_a03", "q8_a05"}},
			// one answer only, but too broad to accept; also an alias
			{Guess: "alcohol", AnswerIDs: []string{"q8_a05"}},
			{Guess: "games", AnswerIDs: []string{"q8_a04"}},
		},
	}
	j := New(fakeAliases{"q8": meta})
	none := make([]bool, len(q.Answers))
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"wine", Correct, 0},           // the complete survey answer wins
		{"wine coolers", Correct, 1},   // so does this one
		{"vodka", Clarify, -1},         // a fragment that a clarification names
		{"beer", Correct, 2},           // a fragment nobody flagged
		{"alcohol", Clarify, -1},       // a single-answer clarification isn't accepted
		{"games", Clarify, -1},         // nor is this one
		{"drinking games", Correct, 3}, // the specific answer is
		{"tequila shots", Correct, 4},  // an alias nobody flagged
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, none)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
	// a broad guess whose answers are all up is a repeat, not a question
	if r := j.Judge(q, "games", []bool{false, false, false, true, false}); r.Outcome != Revealed {
		t.Errorf("broad guess on a revealed answer = %v, want revealed", r.Outcome)
	}
	if r := j.Judge(q, "vodka", []bool{false, false, true, false, false}); r.Outcome != Clarify {
		t.Errorf("broad guess with a hidden answer left = %v, want clarify", r.Outcome)
	}
}

func TestJudgeAliasOnTwoAnswersAsksToClarify(t *testing.T) {
	q := board("q9", "Mother-in-law", "Mother", "Boss")
	meta := &questions.QuestionAliases{
		QuestionID: "q9",
		Answers: []questions.AnswerAliases{
			{AnswerID: "q9_a01", Aliases: []string{"mom"}},
			{AnswerID: "q9_a02", Aliases: []string{"mom"}},
		},
	}
	j := New(fakeAliases{"q9": meta})
	if r := j.Judge(q, "mom", nil); r.Outcome != Clarify {
		t.Errorf("an alias on two answers = %v, want clarify, never the higher-scoring one", r.Outcome)
	}
}

func TestJudgeFuzzyIsConservative(t *testing.T) {
	q := board("q10", "Mother", "Horse", "Beer", "Bathroom", "Drinking")
	j := New(nil)
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"bother", Incorrect, -1},       // first letter differs
		{"house", Incorrect, -1},        // five letters: no tolerance
		{"deer", Incorrect, -1},         // four letters: no tolerance
		{"bathrom", Correct, 3},         // a real typo
		{"mothr", Incorrect, -1},        // five letters: no tolerance
		{"not drinking", Incorrect, -1}, // the opposite
		{"drinkin", Correct, 4},
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, nil)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
}

func TestSame(t *testing.T) {
	q := board("q6", "Hamster", "Bird", "Soccer/Football")
	j := New(nil)
	cases := []struct {
		a, b string
		want bool
	}{
		{"hamster", "hampster", true},
		{"soccer", "football", true},
		{"pizza", "pizza", true},
		{"pizza", "pasta", false},
		{"bird", "hamster", false},
		{"", "", false},
	}
	for _, c := range cases {
		if got := j.Same(q, c.a, c.b); got != c.want {
			t.Errorf("Same(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestDemoCatalogueMetadata(t *testing.T) {
	bank, rep, err := questions.Demo()
	if err != nil {
		t.Fatal(err)
	}
	if rep.AliasClarify == 0 || rep.AliasWordings == 0 || rep.NoMetadata != 0 {
		t.Fatalf("demo alias metadata not loaded: %+v", rep)
	}
	j := New(bank)
	late := findQuestion(t, bank, "Name a reason you might be late for work.")
	if r := j.Judge(late, "slept late", nil); r.Outcome != Correct || late.Answers[r.Answer].Text != "Overslept" {
		t.Fatalf("alias didn't match: %+v", r)
	}
}

func findQuestion(t *testing.T, bank *questions.Bank, text string) *questions.Question {
	t.Helper()
	for _, q := range bank.All() {
		if q.Text == text {
			return q
		}
	}
	t.Fatalf("demo question %q not found", text)
	return nil
}

func TestSameThroughAliases(t *testing.T) {
	q := board("q11", "Sweetheart", "Wine", "Red wine")
	meta := &questions.QuestionAliases{
		QuestionID: "q11",
		Answers:    []questions.AnswerAliases{{AnswerID: "q11_a01", Aliases: []string{"darling", "honey"}}},
	}
	j := New(fakeAliases{"q11": meta})
	cases := []struct {
		a, b string
		want bool
	}{
		{"darling", "honey", true},
		{"sweetheart", "darling", true},
		{"wine", "red wine", false},
		{"honey", "wine", false},
	}
	for _, c := range cases {
		if got := j.Same(q, c.a, c.b); got != c.want {
			t.Errorf("Same(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestJudgeWordForms(t *testing.T) {
	q := board("q12", "Knife", "Broccoli", "Pray", "Cheat", "Diner", "Wives")
	j := New(nil)
	cases := []struct {
		guess string
		want  Outcome
		ans   int
	}{
		{"knives", Correct, 0},         // an irregular plural
		{"a big knife", Correct, 0},    //
		{"brocolli", Correct, 1},       // a doubled letter moved
		{"broccolli", Correct, 1},      //
		{"say my prayers", Correct, 2}, // another form of the word
		{"praying", Correct, 2},        //
		{"cheated", Correct, 3},        //
		{"cheater", Correct, 3},        //
		{"dinner", Incorrect, -1},      // short words keep their doubles apart
		{"wife", Correct, 5},           // the singular finds the plural
		{"prey", Incorrect, -1},        // four letters: no spelling tolerance
	}
	for _, c := range cases {
		r := j.Judge(q, c.guess, nil)
		if r.Outcome != c.want || r.Answer != c.ans {
			t.Errorf("Judge(%q) = %v/%d, want %v/%d", c.guess, r.Outcome, r.Answer, c.want, c.ans)
		}
	}
}
