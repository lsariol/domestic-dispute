package questions

import (
	"io/fs"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDemoLoads(t *testing.T) {
	bank, rep, err := Demo()
	if err != nil {
		t.Fatal(err)
	}
	if rep.Included == 0 || rep.NoMetadata != 0 || rep.AliasWordings == 0 || rep.AliasClarify == 0 {
		t.Fatalf("demo report %+v", rep)
	}
	if bank.Count(MainGame) == 0 {
		t.Fatal("demo has no main-game questions")
	}
}

func TestAnswerMetadataIsRequired(t *testing.T) {
	sub, err := fs.Sub(demoFiles, "demo")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, name := range []string{CatalogueFile, QuestionMetaFile} {
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	if _, _, err := LoadFS(files, "test"); err == nil || !strings.Contains(err.Error(), AnswerMetadataFile) {
		t.Fatalf("loading without answer metadata should fail naming the file, got %v", err)
	}
}

// synthBank builds a bank of made-up Fast Money boards with the given top-two totals.
func synthBank(topTwo ...int) *Bank {
	b := &Bank{questions: map[string]*Question{}, modes: map[Mode][]string{}, aliases: map[string]*QuestionAliases{}}
	for i, n := range topTwo {
		id := string(rune('a' + i))
		b.questions[id] = &Question{ID: id, Answers: []Answer{{ID: id + "1", Rank: 1, Points: n - n/2}, {ID: id + "2", Rank: 2, Points: n / 2}}}
		b.modes[FastMoney] = append(b.modes[FastMoney], id)
		b.modes[MainGame] = append(b.modes[MainGame], id)
	}
	return b
}

func TestPickFastMoneyIsWinnableAndFresh(t *testing.T) {
	// Only a, b, c, d, e together reach 200; f to j are too small.
	b := synthBank(45, 45, 40, 40, 30, 20, 20, 20, 20, 20)
	rng := rand.New(rand.NewPCG(3, 4))
	for range 50 {
		qs, ok := b.PickFastMoney(5, map[string]bool{"j": true}, map[string]int{"a": 3}, rng)
		if !ok {
			t.Fatal("a winnable set exists but none was drawn")
		}
		total, seen := 0, map[string]bool{}
		for _, q := range qs {
			total += q.TopTwo()
			if seen[q.ID] || q.ID == "j" {
				t.Fatalf("repeated or excluded question %s", q.ID)
			}
			seen[q.ID] = true
		}
		if total < FastMoneyTarget {
			t.Fatalf("set totals %d, under %d", total, FastMoneyTarget)
		}
	}
}

func TestPickSkipsPlayedQuestions(t *testing.T) {
	b := synthBank(50, 50, 50)
	rng := rand.New(rand.NewPCG(5, 6))
	for range 50 {
		q, _ := b.Pick(MainGame, map[string]bool{"a": true, "b": true}, nil, rng)
		if q.ID != "c" {
			t.Fatalf("drew %s, which was already played", q.ID)
		}
	}
}
