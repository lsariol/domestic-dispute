package judge

import (
	"strings"
	"unicode"
)

// form is a normalized piece of text, in the shapes the matcher compares.
type form struct {
	joined  string   // tokens joined by single spaces
	compact string   // tokens joined with no space
	spelled string   // tokens before stemming joined with no space, for typos
	tokens  []string // every token
	content []string // tokens that aren't stop words
}

var accents = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
	"ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ñ", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y",
	"’", "'", "‘", "'",
)

// leading words dropped from the start of a guess: "the remote" is "remote".
var fillers = map[string]bool{
	"a": true, "an": true, "the": true, "some": true, "my": true, "your": true,
	"his": true, "her": true, "their": true, "our": true, "its": true, "to": true,
}

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "of": true, "to": true, "in": true, "on": true,
	"at": true, "for": true, "and": true, "or": true, "with": true, "my": true,
	"your": true, "his": true, "her": true, "their": true, "our": true, "it": true,
	"its": true, "is": true, "be": true, "some": true, "from": true, "by": true, "up": true,
}

var numbers = map[string]string{
	"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5",
	"six": "6", "seven": "7", "eight": "8", "nine": "9", "ten": "10",
	"eleven": "11", "twelve": "12", "thirteen": "13", "fourteen": "14", "fifteen": "15",
	"sixteen": "16", "seventeen": "17", "eighteen": "18", "nineteen": "19", "twenty": "20",
	"thirty": "30", "forty": "40", "fifty": "50", "hundred": "100",
}

// irregular maps plurals that don't end in a plain "s" to their singular:
// "knives" is "knife". "Leaves" and "lives" are left out: they're verbs too.
var irregular = map[string]string{
	"knives": "knife", "wives": "wife", "wolves": "wolf", "shelves": "shelf",
	"thieves": "thief", "halves": "half", "calves": "calf", "loaves": "loaf",
	"scarves": "scarf", "hooves": "hoof", "elves": "elf", "selves": "self",
	"men": "man", "women": "woman", "children": "child", "teeth": "tooth",
	"feet": "foot", "mice": "mouse", "geese": "goose",
}

// Normalize returns the comparable form of a text: lower case, no accents
// or punctuation, number words as digits, plurals and -ing folded.
func Normalize(s string) string { return normalize(s).joined }

func normalize(s string) form {
	s = accents.Replace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "&", " and ")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\'' || r == '.':
			// "didn't" is "didnt" and "t.v." is "tv"
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	raw := strings.Fields(b.String())
	for len(raw) > 1 && fillers[raw[0]] {
		raw = raw[1:]
	}
	f := form{}
	var b2 strings.Builder
	for _, t := range raw {
		if n, ok := numbers[t]; ok {
			t = n
		}
		if one, ok := irregular[t]; ok {
			t = one
		}
		b2.WriteString(t)
		f.tokens = append(f.tokens, stem(t))
	}
	f.spelled = b2.String()
	for i, t := range f.tokens {
		if !stopWords[raw[i]] {
			f.content = append(f.content, t)
		}
	}
	if len(f.content) == 0 {
		f.content = f.tokens
	}
	f.joined = strings.Join(f.tokens, " ")
	f.compact = strings.Join(f.tokens, "")
	return f
}

// stem folds the common English endings so "keys" meets "key" and
// "sleeping" meets "sleep". It only needs to be consistent, not correct.
func stem(t string) string {
	if len(t) <= 3 {
		return t
	}
	switch {
	case strings.HasSuffix(t, "ies") && len(t) > 4:
		return t[:len(t)-3] + "y"
	case strings.HasSuffix(t, "sses"):
		return t[:len(t)-2]
	case strings.HasSuffix(t, "ches"), strings.HasSuffix(t, "shes"), strings.HasSuffix(t, "xes"), strings.HasSuffix(t, "zes"):
		return t[:len(t)-2]
	case strings.HasSuffix(t, "ss"), strings.HasSuffix(t, "us"), strings.HasSuffix(t, "is"):
		return t
	case strings.HasSuffix(t, "s"):
		return t[:len(t)-1]
	case strings.HasSuffix(t, "ing") && len(t) >= 6:
		base := t[:len(t)-3]
		if n := len(base); n >= 3 && base[n-1] == base[n-2] && !strings.ContainsRune("lsz", rune(base[n-1])) {
			base = base[:n-1]
		}
		return base
	}
	return t
}

// tolerance is how many edits a word of n letters may be off by. Short
// words get none: "beer" and "deer", "horse" and "house" are different.
func tolerance(n int) int {
	switch {
	case n <= 5:
		return 0
	case n <= 8:
		return 1
	case n <= 12:
		return 2
	default:
		return 3
	}
}

// near reports whether two normalized strings are within spelling
// tolerance. The first letter must agree: typos rarely change it, and
// "mother" and "bother" are different words.
func near(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	tol := tolerance(min(len(ra), len(rb)))
	if tol == 0 || ra[0] != rb[0] {
		return false
	}
	if abs(len(ra)-len(rb)) <= tol && distance(ra, rb) <= tol {
		return true
	}
	// Doubled letters are the commonest slip ("brocolli"): in longer words,
	// compare with every double made single. Short words keep them apart,
	// since "diner" and "dinner" are different words.
	if min(len(ra), len(rb)) < 8 {
		return false
	}
	ca, cb := undouble(ra), undouble(rb)
	return abs(len(ca)-len(cb)) <= tol && distance(ca, cb) <= tol
}

// undouble collapses each run of a repeated letter to one.
func undouble(r []rune) []rune {
	out := make([]rune, 0, len(r))
	for i, c := range r {
		if i == 0 || c != r[i-1] {
			out = append(out, c)
		}
	}
	return out
}

// distance is the optimal string alignment distance: insertions, deletions,
// substitutions and swaps of neighbours each cost one.
func distance(a, b []rune) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
