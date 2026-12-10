package game

import (
	"slices"

	"github.com/lsariol/feud/internal/judge"
)

// retryLastGuess takes back the last guess and rules on it again, either
// judging new wording or applying a forced ruling.
func (s *Session) retryLastGuess(env Env, text string, forced *judge.Result) error {
	if s.Event.Kind != "guess" || len(s.history) == 0 {
		return Error("The last thing that happened wasn't an answer.")
	}
	last := s.Event
	hist := s.history
	prev := hist[len(hist)-1]
	s.history = hist[:len(hist)-1]
	s.restore(prev)
	s.Event.Seq = last.Seq
	if err := s.answerWith(env, text, forced); err != nil {
		s.history = hist
		return err
	}
	s.history = append(s.history, prev) // undo now takes back the corrected guess
	return nil
}

// rejudge rules on the last answer again with corrected wording.
func (s *Session) rejudge(env Env, c Command) error {
	return s.retryLastGuess(env, c.Text, nil)
}

// ruleWrong turns the last accepted answer into a wrong one.
func (s *Session) ruleWrong(env Env, _ Command) error {
	if s.Event.Kind == "guess" && s.Event.Outcome == string(judge.Incorrect) {
		return Error("The last answer was already ruled wrong.")
	}
	return s.retryLastGuess(env, s.Event.Text, &judge.Result{Outcome: judge.Incorrect, Answer: -1})
}

// forgiveStrike takes back the last strike without revealing anything.
func (s *Session) forgiveStrike(_ Env, _ Command) error {
	if s.Phase != PhasePlay && s.Phase != PhaseSteal {
		return Error("Strikes can only be taken back while a team is playing the board.")
	}
	r := s.Game.round()
	if r.Strikes == 0 {
		return Error("There's no strike to take back.")
	}
	for i := len(r.Log) - 1; i >= 0; i-- {
		if r.Log[i].Strike && r.Log[i].Team == r.Control {
			r.Log = slices.Delete(r.Log, i, i+1)
			break
		}
	}
	r.Strikes--
	s.Phase = PhasePlay
	s.emit(Event{Kind: "forgive", Team: r.Control, Strikes: r.Strikes})
	return nil
}

// setContestant corrects who is answering for a team.
func (s *Session) setContestant(_ Env, c Command) error {
	g := s.Game
	if g == nil || g.round() == nil {
		return ErrPhase
	}
	r := g.round()
	t := g.teamOf(c.Player)
	if t < 0 {
		return Error("That player isn't in this game.")
	}
	idx := slices.Index(g.Order[t], c.Player)
	switch s.Phase {
	case PhaseRoundIntro, PhaseFaceoff:
		if r.Faceoff.Answer[t] != noAnswer {
			return Error("That team's contestant has already answered.")
		}
		r.Faceoff.Players[t] = c.Player
		g.FaceoffNext[t] = idx + 1
	case PhasePlay:
		if t != r.Control {
			return Error("Pick a player on the team playing the board.")
		}
		g.PlayNext[t] = idx
	case PhaseSteal:
		if t == r.Control {
			return Error("Pick a player on the team trying to steal.")
		}
		g.PlayNext[t] = idx
	default:
		return Error("Nobody is answering right now.")
	}
	s.emit(Event{Kind: "contestant", Team: t, Player: c.Player})
	return nil
}

// adjustScore adds to or takes from a team's score.
func (s *Session) adjustScore(_ Env, c Command) error {
	if s.Game == nil {
		return Error("There's no game in progress.")
	}
	if err := validTeam(c.Team); err != nil {
		return err
	}
	if c.Delta == 0 || c.Delta > 1000 || c.Delta < -1000 {
		return Error("Adjust by between 1 and 1000 points.")
	}
	s.Game.Scores[c.Team] = max(0, s.Game.Scores[c.Team]+c.Delta)
	s.emit(Event{Kind: "score", Team: c.Team, Points: c.Delta})
	return nil
}

// skipQuestion swaps the current board, or the Fast Money questions, for new ones.
func (s *Session) skipQuestion(env Env, _ Command) error {
	if s.Game == nil {
		return ErrPhase
	}
	switch s.Phase {
	case PhaseRoundIntro, PhaseFaceoff, PhasePlayOrPass, PhasePlay, PhaseSteal:
		r := s.Game.round()
		q, err := s.drawQuestion(env, r.Sudden)
		if err != nil {
			return err
		}
		r.setQuestion(q)
		r.ShowAll = false
		r.Faceoff = newFaceoff(r.Faceoff.Players)
		if s.Phase != PhaseRoundIntro {
			s.Phase = PhaseFaceoff
		}
	case PhaseFMReady:
		fm := s.Game.FM
		if fm.Turn > 0 {
			return Error("Fast Money has already started.")
		}
		if err := s.drawFastMoney(env, fm); err != nil {
			return err
		}
	default:
		return Error("There's no question to skip right now.")
	}
	s.emit(Event{Kind: "skip"})
	return nil
}
