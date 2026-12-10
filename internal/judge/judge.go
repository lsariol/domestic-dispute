// Package judge decides whether a spoken guess matches a survey answer.
package judge

import (
	"regexp"
	"slices"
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
	Clarify   Outcome = "clarify"   // too broad or could mean several answers
)

// Result is the ruling on one guess. Answer indexes the question's answers.
// Candidates stays on the server: it would hint at hidden answers.
type Result struct {
	Outcome    Outcome
	Answer     int
	Candidates []int
}

// Aliases supplies the answer metadata of a question.
type Aliases interface {
	Aliases(questionID string) *questions.QuestionAliases
}

// Judge rules on guesses. It's safe for concurrent use.
type Judge struct {
	src   Aliases
	mu    sync.Mutex
	cache map[string]*index
}

// New returns a judge that also reads answer metadata from src, which may be nil.
func New(src Aliases) *Judge {
	return &Judge{src: src, cache: map[string]*index{}}
}

// Scores of a guess against one wording of an answer, for the fuzzy
// fallback; a guess needs minScore to count.
const (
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
	full    [][]form // each answer's complete survey wording
	keys    [][]key  // every wording that counts: full, parts of compounds, aliases
	clarify []clarification
}

var (
	parens = regexp.MustCompile(`\(([^)]*)\)`)
	spaced = regexp.MustCompile(`\s+/\s+`)
)

// pronouns are slash pairs that only make sense inside their phrase:
// "his/her phone" is "his phone" or "her phone", never "his".
var pronouns = map[string]bool{
	"he": true, "she": true, "him": true, "her": true, "his": true, "hers": true,
	"they": true, "them": true, "their": true,
}

// wordings splits a survey answer into what a player might say: "Remote
// (TV)" gives "Remote" and "TV remote"; "Beer/Wine" gives each side;
// "Cheat on wife/husband" gives "Cheat on wife" and "Cheat on husband".
// The complete wording comes first.
func wordings(text string) (strong, weak []string) {
	add := func(list *[]string, s string) {
		if s = strings.Join(strings.Fields(s), " "); s != "" && !slices.Contains(*list, s) {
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
	for _, alt := range spaced.Split(bare, -1) {
		for _, w := range compounds(alt) {
			add(&strong, w)
		}
	}
	return strong, weak
}

// compounds expands the slashes inside one phrase. A slash between two
// words is read both ways, since "Beer/Hard liquor" means "Beer" or "Hard
// liquor" while "Hot/Cold water" means "Hot water" or "Cold water": both
// readings are kept. Slashes in abbreviations ("24/7", "w/", "and/or",
// "s/he") are left alone.
func compounds(phrase string) []string {
	words := strings.Fields(phrase)
	out := []string{phrase}
	var at []int
	for i, w := range words {
		if splittable(w) {
			at = append(at, i)
		}
	}
	if len(at) == 0 {
		return out
	}
	// In place: every combination of one side per slashed word.
	variants := [][]string{nil}
	for i, w := range words {
		sides := []string{w}
		if slices.Contains(at, i) {
			sides = strings.Split(w, "/")
		}
		var next [][]string
		for _, v := range variants {
			for _, s := range sides {
				next = append(next, append(slices.Clone(v), s))
			}
		}
		variants = next
		if len(variants) > 16 {
			return out // a pathological answer: keep it whole
		}
	}
	for _, v := range variants {
		out = append(out, strings.Join(v, " "))
	}
	// Whole sides: only for one slashed word, and not for pronoun pairs.
	if len(at) == 1 {
		i := at[0]
		sides := strings.Split(words[i], "/")
		if !pronounPair(sides) {
			first := append(slices.Clone(words[:i]), sides[0])
			out = append(out, strings.Join(first, " "))
			for _, s := range sides[1 : len(sides)-1] {
				out = append(out, s)
			}
			last := append([]string{sides[len(sides)-1]}, words[i+1:]...)
			out = append(out, strings.Join(last, " "))
		}
	}
	return out
}

// splittable reports whether a word's slashes separate real alternatives.
func splittable(w string) bool {
	if !strings.Contains(w, "/") {
		return false
	}
	sides := strings.Split(w, "/")
	digits := 0
	for _, s := range sides {
		letters := 0
		for _, r := range s {
			switch {
			case r >= '0' && r <= '9':
				digits++
				letters++
			case r != '.' && r != '\'' && r != '-':
				letters++
			}
		}
		if letters < 2 {
			return false // "w/", "s/he", "a/c"
		}
	}
	if digits > 0 && digits == len(strings.ReplaceAll(w, "/", "")) {
		return false // "24/7", "50/50"
	}
	return !strings.EqualFold(w, "and/or")
}

func pronounPair(sides []string) bool {
	for _, s := range sides {
		if !pronouns[strings.ToLower(s)] {
			return false
		}
	}
	return true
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
	ix := &index{full: make([][]form, len(q.Answers)), keys: make([][]key, len(q.Answers))}
	pos := map[string]int{}
	for i, a := range q.Answers {
		pos[a.ID] = i
		strong, weak := wordings(a.Text)
		for _, w := range []string{a.Text, parens.ReplaceAllString(a.Text, " ")} {
			if f := normalize(w); f.joined != "" {
				ix.full[i] = append(ix.full[i], f)
			}
		}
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
		for _, c := range meta.Clarifications {
			cl := clarification{f: normalize(c.Guess)}
			for _, id := range c.AnswerIDs {
				if i, ok := pos[id]; ok && !slices.Contains(cl.answers, i) {
					cl.answers = append(cl.answers, i)
				}
			}
			if cl.f.joined != "" && len(cl.answers) > 0 {
				ix.clarify = append(ix.clarify, cl)
			}
		}
	}
	j.cache[q.ID] = ix
	return ix
}

// same reports whether two forms are the same words, spacing aside.
func same(a, b form) bool { return a.joined == b.joined || a.compact == b.compact }

// Judge rules on a guess; revealed marks the answers already on the board.
// In order: the complete wording of one answer wins; then a clarification
// asks for more; then an exact alias or part of a compound answer; then a
// careful spelling and word match.
func (j *Judge) Judge(q *questions.Question, guess string, revealed []bool) Result {
	g := normalize(guess)
	if g.joined == "" {
		return Result{Outcome: Incorrect, Answer: -1}
	}
	ix := j.index(q)

	var exact []int
	for i, fs := range ix.full {
		if slices.ContainsFunc(fs, func(f form) bool { return same(f, g) }) {
			exact = append(exact, i)
		}
	}
	if len(exact) > 0 {
		return settle(exact, revealed)
	}

	if cl := ix.clarifyFor(g, false); cl != nil {
		return broad(cl, revealed)
	}

	exact = exact[:0]
	for i, keys := range ix.keys {
		if slices.ContainsFunc(keys, func(k key) bool { return !k.weak && same(k.f, g) }) {
			exact = append(exact, i)
		}
	}
	if len(exact) > 0 {
		return settle(exact, revealed)
	}

	if cl := ix.clarifyFor(g, true); cl != nil {
		return broad(cl, revealed)
	}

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

// clarifyFor finds the answers of the clarifications a guess matches,
// exactly or, when fuzzy is set, within spelling tolerance.
func (ix *index) clarifyFor(g form, fuzzy bool) []int {
	var out []int
	for _, c := range ix.clarify {
		if same(c.f, g) || fuzzy && (near(c.f.compact, g.compact) || near(c.f.spelled, g.spelled)) {
			for _, i := range c.answers {
				if !slices.Contains(out, i) {
					out = append(out, i)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// broad rules on a guess a clarification names: it's never accepted, even
// for a single answer, but it's a repeat when all its answers are up.
func broad(cands []int, revealed []bool) Result {
	for _, i := range cands {
		if i >= len(revealed) || !revealed[i] {
			return Result{Outcome: Clarify, Answer: -1, Candidates: cands}
		}
	}
	return Result{Outcome: Revealed, Answer: cands[0]}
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

// negations turn a guess into its opposite: "not drinking" isn't "drinking".
var negations = map[string]bool{"not": true, "no": true, "never": true, "dont": true, "didnt": true, "without": true, "cant": true, "wont": true}

func negated(f form) bool {
	return slices.ContainsFunc(f.tokens, func(t string) bool { return negations[t] })
}

// score rates how close a guess is to one wording of an answer, as a whole:
// a misspelling of all of it, or the same words give or take a couple.
func score(g, k form) int {
	switch {
	case near(g.compact, k.compact) || near(g.spelled, k.spelled):
		return scoreSpelling
	case negated(g) != negated(k):
		return 0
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
			if h == n || near(h, n) || derived(h, n) || derived(n, h) {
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

// derivedEndings turn a word into another form of it: "pray" and "prayer",
// "cheat" and "cheated". "-er" can shift the meaning ("hook", "hooker"),
// a risk taken so that "prayers" finds "Pray".
var derivedEndings = []string{"ed", "er"}

// derived reports whether long is short plus one of the endings, and short
// is long enough to mean something on its own.
func derived(long, short string) bool {
	if len(short) < 4 || !strings.HasPrefix(long, short) {
		return false
	}
	rest := long[len(short):]
	for _, e := range derivedEndings {
		if rest == e || strings.HasSuffix(short, "e") && rest == e[1:] {
			return true
		}
	}
	return false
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
	if same(fa, fb) || near(fa.compact, fb.compact) {
		return true
	}
	ra, rb := j.Judge(q, a, nil), j.Judge(q, b, nil)
	return ra.Outcome == Correct && rb.Outcome == Correct && ra.Answer == rb.Answer
}
