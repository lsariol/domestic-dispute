package game

import (
	"encoding/json"
	"testing"
	"time"
)

// milestones drains the session's milestones, as the server does after every change.
func (h *harness) milestones() []Milestone {
	h.t.Helper()
	return h.s.Milestones()
}

func onlyMilestone(t *testing.T, got []Milestone, action string) Milestone {
	t.Helper()
	if len(got) != 1 || got[0].Action != action {
		t.Fatalf("want one %s milestone, got %+v", action, got)
	}
	return got[0]
}

func noMilestones(t *testing.T, got []Milestone) {
	t.Helper()
	if len(got) != 0 {
		t.Fatalf("want no milestones, got %+v", got)
	}
}

// finishPlayedGame takes a game won by team 0 through a skipped Fast Money to the lobby.
func (h *harness) finishPlayedGame() {
	h.playToFastMoney()
	h.do(Command{Name: "skipFastMoney"})
	h.do(Command{Name: "next"})
	h.phase(PhaseHighlights)
	h.do(Command{Name: "next"})
	h.phase(PhaseLobby)
}

func TestMilestonesInTheLobby(t *testing.T) {
	h := newHarness(t)
	noMilestones(t, h.milestones())
	h.do(Command{Name: "shuffleTeams"})
	noMilestones(t, h.milestones())
}

func TestMilestoneStartedOnce(t *testing.T) {
	h := newHarness(t)
	h.do(Command{Name: "startGame"})
	m := onlyMilestone(t, h.milestones(), MilestoneStarted)
	if m.Game != 1 || m.Players != 5 || m.Rounds != 0 || m.Timed {
		t.Fatalf("started: %+v", m)
	}
	noMilestones(t, h.milestones())
	h.fail(Command{Name: "startGame"}) // a repeated tap is refused
	h.do(Command{Name: "next"})
	h.do(Command{Name: "pause"})
	h.do(Command{Name: "resume"})
	noMilestones(t, h.milestones())
}

func TestMilestoneUndoneStartIsTheSameGame(t *testing.T) {
	h := newHarness(t)
	h.do(Command{Name: "startGame"})
	onlyMilestone(t, h.milestones(), MilestoneStarted)
	h.do(Command{Name: "undo"})
	h.phase(PhaseLobby)
	noMilestones(t, h.milestones())
	h.do(Command{Name: "startGame"})
	noMilestones(t, h.milestones())
	if h.s.Game.Number != 1 {
		t.Fatalf("the restarted game is number %d, want 1", h.s.Game.Number)
	}
}

func TestMilestoneCompletedWithAWinner(t *testing.T) {
	h := newHarness(t)
	h.playToFastMoney()
	onlyMilestone(t, h.milestones(), MilestoneStarted)
	h.now = h.now.Add(42 * time.Minute)
	h.do(Command{Name: "skipFastMoney"})
	h.do(Command{Name: "next"})
	noMilestones(t, h.milestones()) // the highlights are still part of the game
	h.do(Command{Name: "next"})
	h.phase(PhaseLobby)
	m := onlyMilestone(t, h.milestones(), MilestoneCompleted)
	if m.Game != 1 || !m.Decided || m.Rounds != 2 || m.Players != 5 || !m.Timed || m.Duration != 42*time.Minute ||
		m.Start != h.now.Add(-42*time.Minute).UnixMilli() {
		t.Fatalf("completed: %+v", m)
	}
	h.fail(Command{Name: "next"})
	h.fail(Command{Name: "endGame"})
	h.fail(Command{Name: "undo"})
	noMilestones(t, h.milestones())
}

func TestMilestoneEndedEarly(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.winFaceoff(0)
	h.clearBoard()
	h.do(Command{Name: "next"}) // round 2
	h.milestones()
	h.do(Command{Name: "endGame"})
	m := onlyMilestone(t, h.milestones(), MilestoneCompleted)
	if m.Decided || m.Rounds != 1 || m.Game != 1 {
		t.Fatalf("ended early: %+v", m)
	}
}

func TestMilestoneResetDuringAGame(t *testing.T) {
	h := newHarness(t)
	h.start()
	h.milestones()
	h.s.Reset(h.now.Add(time.Minute))
	m := onlyMilestone(t, h.milestones(), MilestoneCompleted)
	if m.Decided || m.Rounds != 0 || !m.Timed || m.Duration != time.Minute {
		t.Fatalf("reset: %+v", m)
	}

	// The next night in the same session numbers its games on from the last one.
	h.s.Pair()
	h.do(Command{Name: "addPlayer", Team: 0, Text: "Cat"})
	h.do(Command{Name: "addPlayer", Team: 1, Text: "Dan"})
	h.do(Command{Name: "startGame"})
	m = onlyMilestone(t, h.milestones(), MilestoneStarted)
	if m.Game != 2 || m.Players != 2 {
		t.Fatalf("after reset: %+v", m)
	}
	h.s.Reset(time.Time{})
	if m := onlyMilestone(t, h.milestones(), MilestoneCompleted); m.Timed || m.Duration != 0 {
		t.Fatalf("an unknown end time has no duration: %+v", m)
	}
	h.s.Reset(h.now)
	noMilestones(t, h.milestones())
}

func TestMilestonesSurviveARestart(t *testing.T) {
	h := newHarness(t)
	h.do(Command{Name: "startGame"})
	h.milestones()
	h.s = reload(t, h.s)
	noMilestones(t, h.milestones())
	h.do(Command{Name: "endGame"})
	h.milestones()       // handed out and saved, as the server does before logging
	h.s = reload(t, h.s) // a crash before the log line loses the event; it's never repeated
	noMilestones(t, h.milestones())
	h.do(Command{Name: "startGame"})
	if m := onlyMilestone(t, h.milestones(), MilestoneStarted); m.Game != 2 {
		t.Fatalf("after restart: %+v", m)
	}
}

func TestMilestoneGameFromBeforeNumbering(t *testing.T) {
	h := newHarness(t)
	h.do(Command{Name: "startGame"})
	h.s.Game.Number, h.s.Started = 0, 0 // as saved by a version without game numbers
	noMilestones(t, h.milestones())
	h.do(Command{Name: "endGame"})
	noMilestones(t, h.milestones())
	h.do(Command{Name: "startGame"})
	if m := onlyMilestone(t, h.milestones(), MilestoneStarted); m.Game != 1 {
		t.Fatalf("first numbered game: %+v", m)
	}
}

func TestMilestoneKeptThroughARefusedCommand(t *testing.T) {
	h := newHarness(t)
	h.do(Command{Name: "startGame"})
	h.milestones()
	h.do(Command{Name: "endGame"})
	h.fail(Command{Name: "next"})
	onlyMilestone(t, h.milestones(), MilestoneCompleted)
}

func TestMilestoneGameNumbersAcrossGames(t *testing.T) {
	h := newHarness(t)
	h.finishPlayedGame()
	got := h.milestones()
	if len(got) != 1 || got[0].Action != MilestoneCompleted || got[0].Game != 1 {
		t.Fatalf("first game: %+v", got) // started and finished between two drains
	}
	h.do(Command{Name: "startGame"})
	if m := onlyMilestone(t, h.milestones(), MilestoneStarted); m.Game != 2 {
		t.Fatalf("second game: %+v", m)
	}
}

func reload(t *testing.T, s *Session) *Session {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	back := NewSession()
	if err := json.Unmarshal(data, back); err != nil {
		t.Fatal(err)
	}
	return back
}
