// Package judge decides whether a spoken guess matches a survey answer.
package judge

import (
	"regexp"
	"strings"
	"sync"

	"github.com/lsariol/feud/internal/questions"
)

// Outcome is what a guess turned out to be.
type Outcome string

// The four outcomes of a guess.
const (
	Correct   Outcome = "correct"   // matches an answer that's still hidden
	Incorrect Outcome = "incorrect" // matches nothing
	Revealed  Outcome = "revealed"  // matches an answer already on the board
	Clarify   Outcome = "clarify"   // could mean several answers: be more specific
)

// Result is the ruling on one guess. Answer indexes the question's answers.
type Result struct {
	Outcome    Outcome
	Answer     int
	Candidates []int
}

// Aliases supplies the optional answer metadata of a question.
type Aliases interface {
	Aliases(questionID string) *questions.QuestionAliases
}

// Judge rules on guesses. It's safe for concurrent use.
type Judge struct {
	src   Aliases
	mu    sync.Mutex
	cache map[string]*index
}

// New returns a judge that also reads alias metadata from src, which may be nil.
func New(src Aliases) *Judge {
	return &Judge{src: src, cache: map[string]*index{}}
}

// Scores of a guess against one wording; a guess needs minScore to count.
const (
	scoreExact    = 100
	scoreCompact  = 96
	scoreSpelling = 90
	scoreContains = 70
	scorePart     = 62
	scoreWeak     = 64 // cap for a wording taken from a parenthesis
	minScore      = 60
	tieMargin     = 10
)

type key struct {
	f    form
	weak bool
}

type clarification struct {
	f       form
	answers []int
}

type index struct {
	keys    [][]key
	clarify []clarification
	reject  []form
}

var (
	parens  = regexp.MustCompile(`\(([^)]*)\)`)
	splitOr = regexp.MustCompile(`(?i)\s*/\s*|\s+or\s+`)
)

// wordings splits a survey answer such as "Soccer/Football" or
// "Remote (TV)" into the wordings a player might say.
func wordings(text string) (strong, weak []string) {
	add := func(list *[]string, s string) {
		if s = strings.TrimSpace(s); s != "" {
			*list = append(*list, s)
		}
	}
	add(&strong, text)
	bare := parens.ReplaceAllString(text, " ")
	if bare != text {
		add(&strong, bare)
		for _, m := range parens.FindAllStringSubmatch(text, -1) {
			add(&strong, m[1]+" "+bare)
			add(&weak, m[1])
		}
	}
	for _, part := range splitOr.Split(bare, -1) {
		add(&strong, part)
	}
	return strong, weak
}

func (j *Judge) index(q *questions.Question) *index {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ix, ok := j.cache[q.ID]; ok && len(ix.keys) == len(q.Answers) {
		return ix
	}
	var meta *questions.QuestionAliases
	if j.src != nil {
		meta = j.src.Aliases(q.ID)
	}
	ix := &index{keys: make([][]key, len(q.Answers))}
	pos := map[string]int{}
	for i, a := range q.Answers {
		pos[a.ID] = i
		strong, weak := wordings(a.Text)
		strong = append(strong, meta.Accepted(a.ID)...)
		for _, w := range strong {
			if f := normalize(w); f.joined != "" {
				ix.keys[i] = append(ix.keys[i], key{f: f})
			}
		}
		for _, w := range weak {
			if f := normalize(w); f.joined != "" {
				ix.keys[i] = append(ix.keys[i], key{f: f, weak: true})
			}
		}
	}
	if meta != nil {
		for _, c := range meta.Clarify {
			cl := clarification{f: normalize(c.Guess)}
			for _, id := range c.AnswerIDs {
				if i, ok := pos[id]; ok {
					cl.answers = append(cl.answers, i)
				}
			}
			if cl.f.joined != "" && len(cl.answers) > 0 {
				ix.clarify = append(ix.clarify, cl)
			}
		}
		for _, r := range meta.Reject {
			if f := normalize(r); f.joined != "" {
				ix.reject = append(ix.reject, f)
			}
		}
	}
	j.cache[q.ID] = ix
	return ix
}

// Judge rules on a guess; revealed marks the answers already on the board.
func (j *Judge) Judge(q *questions.Question, guess string, revealed []bool) Result {
	g := normalize(guess)
	if g.joined == "" {
		return Result{Outcome: Incorrect, Answer: -1}
	}
	ix := j.index(q)
	scores := make([]int, len(q.Answers))
	top := 0
	for i, keys := range ix.keys {
		for _, k := range keys {
			s := score(g, k.f)
			if k.weak {
				s = min(s, scoreWeak)
			}
			scores[i] = max(scores[i], s)
		}
		top = max(top, scores[i])
	}
	if top < scoreCompact {
		for _, c := range ix.clarify {
			if c.f.compact == g.compact || near(c.f.compact, g.compact) {
				return settle(c.answers, revealed)
			}
		}
		for _, r := range ix.reject {
			if r.compact == g.compact {
				return Result{Outcome: Incorrect, Answer: -1}
			}
		}
	}
	if top < minScore {
		return Result{Outcome: Incorrect, Answer: -1}
	}
	var cands []int
	for i, s := range scores {
		if s >= minScore && s > top-tieMargin {
			cands = append(cands, i)
		}
	}
	return settle(cands, revealed)
}

// settle turns the answers a guess could mean into a ruling.
func settle(cands []int, revealed []bool) Result {
	isRevealed := func(i int) bool { return i < len(revealed) && revealed[i] }
	if len(cands) == 1 {
		if isRevealed(cands[0]) {
			return Result{Outcome: Revealed, Answer: cands[0]}
		}
		return Result{Outcome: Correct, Answer: cands[0]}
	}
	for _, i := range cands {
		if !isRevealed(i) {
			return Result{Outcome: Clarify, Answer: -1, Candidates: cands}
		}
	}
	return Result{Outcome: Revealed, Answer: cands[0]}
}

// score rates how well a guess matches one wording of an answer.
func score(g, k form) int {
	switch {
	case g.joined == k.joined:
		return scoreExact
	case g.compact == k.compact:
		return scoreCompact
	case near(g.compact, k.compact):
		return scoreSpelling
	case covers(g.content, k.content) && len(g.content) <= len(k.content)+2:
		return scoreContains
	case covers(k.content, g.content) && 2*len(g.content) >= len(k.content) && longest(g.content) >= 4:
		return scorePart
	}
	return 0
}

// covers reports whether every needle has a matching word in hay.
func covers(hay, needles []string) bool {
	if len(needles) == 0 {
		return false
	}
	for _, n := range needles {
		found := false
		for _, h := range hay {
			if h == n || near(h, n) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func longest(words []string) int {
	n := 0
	for _, w := range words {
		n = max(n, len([]rune(w)))
	}
	return n
}

// Same reports whether two guesses on a question amount to the same answer,
// for spotting a duplicate in Fast Money.
func (j *Judge) Same(q *questions.Question, a, b string) bool {
	fa, fb := normalize(a), normalize(b)
	if fa.joined == "" || fb.joined == "" {
		return false
	}
	if fa.compact == fb.compact || near(fa.compact, fb.compact) {
		return true
	}
	ra, rb := j.Judge(q, a, nil), j.Judge(q, b, nil)
	return ra.Outcome == Correct && rb.Outcome == Correct && ra.Answer == rb.Answer
}
