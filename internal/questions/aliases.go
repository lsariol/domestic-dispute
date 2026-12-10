package questions

import (
	"fmt"
	"strings"
)

// AnswerMetadata is answer-metadata.json: other wordings that count as a
// survey answer, and guesses too broad to rule on.
type AnswerMetadata struct {
	Questions []QuestionAliases `json:"questions"`
}

// QuestionAliases is the answer metadata of one question.
type QuestionAliases struct {
	QuestionID     string          `json:"question_id"`
	Answers        []AnswerAliases `json:"answers"`
	Clarifications []Clarification `json:"clarifications"`
}

// AnswerAliases lists the other wordings accepted for one answer.
type AnswerAliases struct {
	AnswerID string   `json:"answer_id"`
	Aliases  []string `json:"aliases"`
}

// Clarification is a guess the contestant must make more specific: it could
// mean any of its answers, or is too broad for even one.
type Clarification struct {
	Guess     string   `json:"guess"`
	AnswerIDs []string `json:"answer_ids"`
}

// Accepted returns the alias wordings of an answer.
func (qa *QuestionAliases) Accepted(answerID string) []string {
	if qa == nil {
		return nil
	}
	var out []string
	for _, aa := range qa.Answers {
		if aa.AnswerID == answerID {
			out = append(out, aa.Aliases...)
		}
	}
	return out
}

// attachAliases validates the metadata against the bank and indexes it.
func (b *Bank) attachAliases(am *AnswerMetadata, rep *Report) {
	seen := map[string]bool{}
	for i := range am.Questions {
		qa := &am.Questions[i]
		q, ok := b.questions[qa.QuestionID]
		if !ok {
			continue // metadata for an excluded question is harmless
		}
		if seen[qa.QuestionID] {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: question %q appears twice; the first entry is used", AnswerMetadataFile, qa.QuestionID))
			continue
		}
		seen[qa.QuestionID] = true
		answerIDs := map[string]bool{}
		for _, a := range q.Answers {
			answerIDs[a.ID] = true
		}
		covered := map[string]bool{}
		kept := []AnswerAliases{}
		for _, aa := range qa.Answers {
			if !answerIDs[aa.AnswerID] {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: answer %q isn't on question %q", AnswerMetadataFile, aa.AnswerID, qa.QuestionID))
				continue
			}
			words := []string{}
			for _, w := range aa.Aliases {
				if strings.TrimSpace(w) != "" {
					words = append(words, w)
				}
			}
			covered[aa.AnswerID] = true
			kept = append(kept, AnswerAliases{AnswerID: aa.AnswerID, Aliases: words})
			rep.AliasWordings += len(words)
		}
		qa.Answers = kept
		rep.AliasAnswers += len(covered)
		clar := []Clarification{}
		for _, c := range qa.Clarifications {
			ok := len(c.AnswerIDs) > 0 && strings.TrimSpace(c.Guess) != ""
			for _, id := range c.AnswerIDs {
				if !answerIDs[id] {
					ok = false
				}
			}
			if !ok {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: a clarification on question %q names an unknown answer or has no guess", AnswerMetadataFile, qa.QuestionID))
				continue
			}
			clar = append(clar, c)
		}
		qa.Clarifications = clar
		rep.AliasClarify += len(clar)
		b.aliases[qa.QuestionID] = qa
		rep.AliasQuestion++
	}
	for _, q := range b.questions {
		if !seen[q.ID] {
			rep.NoMetadata += len(q.Answers)
			continue
		}
		qa := b.aliases[q.ID]
		for _, a := range q.Answers {
			found := false
			for _, aa := range qa.Answers {
				found = found || aa.AnswerID == a.ID
			}
			if !found {
				rep.NoMetadata++
			}
		}
	}
	if rep.NoMetadata > 0 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %d playable answers have no record; they're judged on the survey wording only", AnswerMetadataFile, rep.NoMetadata))
	}
}
