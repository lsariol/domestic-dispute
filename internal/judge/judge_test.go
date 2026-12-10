package judge

import (
	"testing"

	"github.com/lsariol/feud/internal/questions"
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
		"Brushing teeth":   "brush teeth",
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
			{AnswerID: "q5_a01", Accept: []string{"slept in", "alarm didn't go off"}},
			{AnswerID: "q5_a02", Accept: []string{"rush hour"}},
		},
		Clarify: []questions.Clarification{{Guess: "something sharp", AnswerIDs: []string{"q5_a03", "q5_a04"}}},
		Reject:  []string{"mustache"},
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
	if !rep.AliasFile || rep.AliasClarify == 0 {
		t.Fatalf("demo alias metadata not loaded: %+v", rep)
	}
	j := New(bank)
	late := findQuestion(t, bank, "Name a reason you might be late for work.")
	if r := j.Judge(late, "slept late", nil); r.Outcome != Correct || late.Answers[r.Answer].Text != "Overslept" {
		t.Fatalf("group alias didn't match: %+v", r)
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
