package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strconv"

	"github.com/lsariol/blackboxlog"

	"github.com/lsariol/domestic-dispute/internal/game"
)

// reportGames logs each game start and end as a canonical game event, with counts only.
func (s *Server) reportGames(session string, milestones []game.Milestone) {
	for _, m := range milestones {
		attrs := []slog.Attr{slog.String("component", "game"), slog.Int("player_count", m.Players)}
		if m.Action == game.MilestoneCompleted {
			outcome := "aborted"
			if m.Decided {
				outcome = "ok"
			}
			attrs = append(attrs, slog.Int("round_count", m.Rounds), slog.String("outcome", outcome))
			if m.Timed {
				attrs = append(attrs, slog.Int64("duration_ms", m.Duration.Milliseconds()))
			}
		}
		// No request context, so no request_id: a game belongs to the room, not one visitor. Emit logs its own refusals.
		_ = blackboxlog.Emit(context.Background(), s.log, blackboxlog.Event{
			Name:   "game",
			Action: m.Action,
			ID:     gameEventID(session, m, m.Action),
			Attrs:  attrs,
		})
	}
}

// gameEventID is the same for one game's start, or its end, however often it's logged; it reveals neither the session nor the game.
func gameEventID(session string, m game.Milestone, action string) string {
	key := "domestic-dispute game event v1\x00" + session + "\x00" + strconv.Itoa(m.Game) + "\x00" + strconv.FormatInt(m.Start, 10) + "\x00" + action
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}
