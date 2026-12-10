package questions

import (
	"fmt"
	"strings"
)

// AnswerMetadata is the optional answer-metadata.json: extra wordings that
// count as a survey answer, and guesses that need a more specific answer.
type AnswerMetadata struct {
	SchemaVersion string              `json:"schema_version"`
	Groups        map[string][]string `json:"groups,omitempty"`
	Questions     []QuestionAliases   `json:"questions"`
}

// QuestionAliases is the metadata of one question.
type QuestionAliases struct {
	QuestionID string          `json:"question_id"`
	Answers    []AnswerAliases `json:"answers,omitempty"`
	Clarify    []Clarification `json:"clarify,omitempty"`
	Reject     []string        `json:"reject,omitempty"`

	byAnswer map[string][]string
}

// AnswerAliases lists the wordings accepted for one answer. An entry "@NAME"
// stands for every wording in the file's group NAME.
type AnswerAliases struct {
	AnswerID string   `json:"answer_id"`
	Accept   []string `json:"accept"`
}

// Clarification is a guess that could mean any of several answers.
type Clarification struct {
	Guess     string   `json:"guess"`
	AnswerIDs []string `json:"answer_ids"`
}

// Accepted returns the alias wordings of an answer, with groups expanded.
func (qa *QuestionAliases) Accepted(answerID string) []string {
	if qa == nil {
		return nil
	}
	if qa.byAnswer != nil {
		return qa.byAnswer[answerID]
	}
	var out []string // not loaded through a Bank: no groups to expand
	for _, aa := range qa.Answers {
		if aa.AnswerID == answerID {
			out = append(out, aa.Accept...)
		}
	}
	return out
}

// attachAliases validates the metadata against the bank and indexes it.
func (b *Bank) attachAliases(am *AnswerMetadata, rep *Report) error {
	if am.SchemaVersion != "" && !strings.HasPrefix(am.SchemaVersion, "1.") {
		return fmt.Errorf("questions: %s has schema_version %q; this version reads 1.x", AnswerMetadataFile, am.SchemaVersion)
	}
	for i := range am.Questions {
		qa := &am.Questions[i]
		q, ok := b.questions[qa.QuestionID]
		if !ok {
			continue // metadata for an excluded question is harmless
		}
		answerIDs := map[string]bool{}
		for _, a := range q.Answers {
			answerIDs[a.ID] = true
		}
		qa.byAnswer = map[string][]string{}
		for _, aa := range qa.Answers {
			if !answerIDs[aa.AnswerID] {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: answer %q isn't on question %q", AnswerMetadataFile, aa.AnswerID, qa.QuestionID))
				continue
			}
			for _, w := range aa.Accept {
				if name, ok := strings.CutPrefix(w, "@"); ok {
					group, found := am.Groups[name]
					if !found {
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: group %q is used but not defined", AnswerMetadataFile, name))
						continue
					}
					qa.byAnswer[aa.AnswerID] = append(qa.byAnswer[aa.AnswerID], group...)
					continue
				}
				qa.byAnswer[aa.AnswerID] = append(qa.byAnswer[aa.AnswerID], w)
			}
			rep.AliasAnswers++
		}
		kept := qa.Clarify[:0]
		for _, c := range qa.Clarify {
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
			kept = append(kept, c)
		}
		qa.Clarify = kept
		rep.AliasClarify += len(kept)
		b.aliases[qa.QuestionID] = qa
		rep.AliasQuestion++
	}
	return nil
}
