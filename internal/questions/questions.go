// Package questions loads the survey catalogue and picks boards for a game.
package questions

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Mode is a way a question can be played.
type Mode string

// The game modes the curation metadata assigns.
const (
	MainGame    Mode = "main_game"
	FastMoney   Mode = "fast_money"
	SuddenDeath Mode = "sudden_death"
)

// The file names read from a questions folder.
const (
	CatalogueFile      = "questions.json"
	QuestionMetaFile   = "question-metadata.json"
	AnswerMetadataFile = "answer-metadata.json"
)

// Answer is one survey answer on a board.
type Answer struct {
	ID     string `json:"id"`
	Rank   int    `json:"rank"`
	Text   string `json:"text"`
	Points int    `json:"points"`
}

// Question is one survey board, with its answers sorted by rank.
type Question struct {
	ID         string   `json:"id"`
	Text       string   `json:"text"`
	Qualifiers []string `json:"qualifiers,omitempty"`
	Category   string   `json:"category,omitempty"`
	Answers    []Answer `json:"answers"`
}

// TopTwo is the most two different contestants can score on the question.
func (q *Question) TopTwo() int {
	total := 0
	for i := 0; i < len(q.Answers) && i < 2; i++ {
		total += q.Answers[i].Points
	}
	return total
}

// Bank is the loaded catalogue: the playable questions by mode and their alias metadata.
type Bank struct {
	questions map[string]*Question
	modes     map[Mode][]string
	aliases   map[string]*QuestionAliases
}

// Report counts what Load found; it never holds question content.
type Report struct {
	Catalogue     int
	Included      int
	Answers       int
	ByMode        map[Mode]int
	MaxAnswers    int
	AliasQuestion int
	AliasAnswers  int
	AliasWordings int
	AliasClarify  int
	NoMetadata    int
	Warnings      []string
}

type rawCatalogue struct {
	Questions []struct {
		ID         string   `json:"id"`
		Question   string   `json:"question"`
		Qualifiers []string `json:"survey_qualifiers"`
		Answers    []Answer `json:"answers"`
	} `json:"questions"`
}

type rawMeta struct {
	QuestionID string   `json:"question_id"`
	Include    bool     `json:"include"`
	Category   string   `json:"primary_category"`
	GameModes  []string `json:"game_modes"`
}

// Load reads a questions folder: the catalogue, the curation metadata and
// the answer metadata.
func Load(dir string) (*Bank, Report, error) {
	return LoadFS(os.DirFS(dir), dir)
}

// LoadFS reads the question files from fsys; name labels errors.
func LoadFS(fsys fs.FS, name string) (*Bank, Report, error) {
	rep := Report{ByMode: map[Mode]int{}}
	var cat rawCatalogue
	if err := readJSON(fsys, CatalogueFile, &cat); err != nil {
		return nil, rep, fmt.Errorf("questions: %w; put the catalogue in %s", err, filepath.Join(name, CatalogueFile))
	}
	var meta []rawMeta
	if err := readJSON(fsys, QuestionMetaFile, &meta); err != nil {
		return nil, rep, fmt.Errorf("questions: %w; put the curation metadata in %s", err, filepath.Join(name, QuestionMetaFile))
	}
	b := &Bank{questions: map[string]*Question{}, modes: map[Mode][]string{}, aliases: map[string]*QuestionAliases{}}
	all := map[string]*Question{}
	for _, rq := range cat.Questions {
		if rq.ID == "" || strings.TrimSpace(rq.Question) == "" || len(rq.Answers) == 0 {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("catalogue entry %q is incomplete and was skipped", rq.ID))
			continue
		}
		q := &Question{ID: rq.ID, Text: strings.TrimSpace(rq.Question), Qualifiers: rq.Qualifiers, Answers: slices.Clone(rq.Answers)}
		slices.SortStableFunc(q.Answers, func(a, b Answer) int { return cmp.Compare(a.Rank, b.Rank) })
		all[q.ID] = q
	}
	rep.Catalogue = len(all)
	for _, m := range meta {
		if !m.Include {
			continue
		}
		q, ok := all[m.QuestionID]
		if !ok {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("metadata names %q, which isn't in the catalogue", m.QuestionID))
			continue
		}
		if _, dup := b.questions[q.ID]; dup {
			continue
		}
		q.Category = m.Category
		b.questions[q.ID] = q
		rep.Included++
		rep.Answers += len(q.Answers)
		rep.MaxAnswers = max(rep.MaxAnswers, len(q.Answers))
		for _, mode := range m.GameModes {
			md := Mode(mode)
			b.modes[md] = append(b.modes[md], q.ID)
			rep.ByMode[md]++
		}
	}
	for _, ids := range b.modes {
		slices.Sort(ids)
	}
	if rep.Included == 0 {
		return nil, rep, errors.New("questions: no question is marked include; check " + QuestionMetaFile)
	}
	if len(b.modes[MainGame]) == 0 {
		return nil, rep, errors.New("questions: no question is playable in the main game; check the game_modes in " + QuestionMetaFile)
	}

	var am AnswerMetadata
	if err := readJSON(fsys, AnswerMetadataFile, &am); err != nil {
		return nil, rep, fmt.Errorf("questions: %w; put the answer metadata in %s", err, filepath.Join(name, AnswerMetadataFile))
	}
	b.attachAliases(&am, &rep)
	return b, rep, nil
}

func readJSON(fsys fs.FS, file string, v any) error {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s isn't valid: %w", file, err)
	}
	return nil
}

// Get returns a playable question by ID.
func (b *Bank) Get(id string) (*Question, bool) {
	q, ok := b.questions[id]
	return q, ok
}

// All returns every playable question, sorted by ID.
func (b *Bank) All() []*Question {
	out := make([]*Question, 0, len(b.questions))
	for _, q := range b.questions {
		out = append(out, q)
	}
	slices.SortFunc(out, func(a, b *Question) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// InMode reports whether a playable question may be drawn in a mode.
func (b *Bank) InMode(id string, m Mode) bool { return slices.Contains(b.modes[m], id) }

// Count is the number of playable questions in a mode.
func (b *Bank) Count(m Mode) int { return len(b.modes[m]) }

// Aliases returns the alias metadata of a question, or nil.
func (b *Bank) Aliases(id string) *QuestionAliases {
	if b == nil {
		return nil
	}
	return b.aliases[id]
}

// Pick draws a question of the mode that isn't excluded, preferring the
// least used ones; it reuses questions only when every one is excluded.
func (b *Bank) Pick(m Mode, exclude map[string]bool, uses map[string]int, rng *rand.Rand) (*Question, bool) {
	ids := b.candidates(m, exclude, uses)
	if len(ids) == 0 {
		return nil, false
	}
	return b.questions[ids[rng.IntN(len(ids))]], true
}

// candidates are the unexcluded IDs of a mode with the fewest uses.
func (b *Bank) candidates(m Mode, exclude map[string]bool, uses map[string]int) []string {
	pool := b.modes[m]
	var fresh []string
	for _, id := range pool {
		if !exclude[id] {
			fresh = append(fresh, id)
		}
	}
	if len(fresh) == 0 {
		fresh = slices.Clone(pool)
	}
	least := -1
	var out []string
	for _, id := range fresh {
		n := uses[id]
		switch {
		case least < 0 || n < least:
			least, out = n, []string{id}
		case n == least:
			out = append(out, id)
		}
	}
	return out
}

// FastMoneyTarget is the combined score the two contestants play for.
const FastMoneyTarget = 200

// PickFastMoney draws n different fast money questions whose best two
// answers add up to at least the target, so winning is possible. It reuses
// questions played this session only when the unplayed ones can't reach it.
func (b *Bank) PickFastMoney(n int, exclude map[string]bool, uses map[string]int, rng *rand.Rand) ([]*Question, bool) {
	if len(b.modes[FastMoney]) < n {
		return nil, false
	}
	// Least played first, then any unplayed, then repeats as a last resort.
	tries := []struct {
		ex       map[string]bool
		uses     map[string]int
		attempts int
	}{{exclude, uses, 100}, {exclude, nil, 100}, {nil, nil, 100}}
	for k, t := range tries {
		if k == 2 {
			if best := b.bestFastMoney(n, exclude); best != nil {
				return best, true
			}
		}
		for range t.attempts {
			var picked []*Question
			used := map[string]bool{}
			total := 0
			for len(picked) < n {
				ids := b.candidates(FastMoney, mergeSets(t.ex, used), t.uses)
				ids = slices.DeleteFunc(ids, func(id string) bool { return used[id] })
				if len(ids) == 0 {
					break
				}
				q := b.questions[ids[rng.IntN(len(ids))]]
				used[q.ID] = true
				picked = append(picked, q)
				total += q.TopTwo()
			}
			if len(picked) == n && total >= FastMoneyTarget {
				return picked, true
			}
		}
	}
	return nil, false
}

// bestFastMoney is the n unexcluded questions with the highest top two, if
// they reach the target: the set a random draw may miss in a thin pool.
func (b *Bank) bestFastMoney(n int, exclude map[string]bool) []*Question {
	var pool []*Question
	for _, id := range b.modes[FastMoney] {
		if !exclude[id] {
			pool = append(pool, b.questions[id])
		}
	}
	if len(pool) < n {
		return nil
	}
	slices.SortStableFunc(pool, func(x, y *Question) int { return cmp.Compare(y.TopTwo(), x.TopTwo()) })
	total := 0
	for _, q := range pool[:n] {
		total += q.TopTwo()
	}
	if total < FastMoneyTarget {
		return nil
	}
	return pool[:n]
}

func mergeSets(a, b map[string]bool) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
