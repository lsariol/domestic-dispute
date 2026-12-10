// Package store keeps game sessions and question use in SQLite, so a
// restart or a refreshed browser doesn't lose a game.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// ErrNotFound means there's no such session.
var ErrNotFound = errors.New("store: session not found")

// Store is the SQLite database.
type Store struct {
	db *sql.DB
}

// Record is one stored session. Tokens are kept as hashes.
type Record struct {
	ID             string
	TVHash         string
	ControllerHash string
	PairCode       string
	State          []byte
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// migrations run in order; PRAGMA user_version counts the ones applied.
var migrations = []string{
	`CREATE TABLE sessions (
		id              TEXT PRIMARY KEY,
		tv_hash         TEXT NOT NULL,
		controller_hash TEXT NOT NULL DEFAULT '',
		pair_code       TEXT,
		state           TEXT NOT NULL,
		created_at      TEXT NOT NULL,
		updated_at      TEXT NOT NULL
	);
	CREATE UNIQUE INDEX sessions_pair_code ON sessions (pair_code) WHERE pair_code IS NOT NULL;
	CREATE TABLE question_uses (
		question_id TEXT PRIMARY KEY,
		uses        INTEGER NOT NULL,
		last_used   TEXT NOT NULL
	);`,
}

// Open opens or creates the database at path and brings its schema up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("database: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1) // one writer; the game is tiny
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("database: close: %w", err)
	}
	return nil
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("database: read schema version: %w; check the data folder is writable", err)
	}
	if version > len(migrations) {
		return nil // a newer release ran here; its schema is a superset
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("database: migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("database: migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return fmt.Errorf("database: migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("database: migration %d: %w", i+1, err)
		}
	}
	return nil
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Save writes a session, creating it if it's new.
func (s *Store) Save(ctx context.Context, r Record) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (id, tv_hash, controller_hash, pair_code, state, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			tv_hash = excluded.tv_hash, controller_hash = excluded.controller_hash,
			pair_code = excluded.pair_code, state = excluded.state, updated_at = excluded.updated_at`,
		r.ID, r.TVHash, r.ControllerHash, nullable(r.PairCode), string(r.State), ts(r.CreatedAt), ts(r.UpdatedAt))
	if err != nil {
		return fmt.Errorf("database: save session: %w", err)
	}
	return nil
}

// Load reads a session.
func (s *Store) Load(ctx context.Context, id string) (Record, error) {
	var r Record
	var code sql.NullString
	var state, created, updated string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, tv_hash, controller_hash, pair_code, state, created_at, updated_at
		FROM sessions WHERE id = ?`, id).Scan(&r.ID, &r.TVHash, &r.ControllerHash, &code, &state, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("database: load session: %w", err)
	}
	r.PairCode, r.State = code.String, []byte(state)
	r.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return r, nil
}

// SessionByPairCode finds the session showing a pairing code.
func (s *Store) SessionByPairCode(ctx context.Context, code string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM sessions WHERE pair_code = ?`, code).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("database: find pairing code: %w", err)
	}
	return id, nil
}

// Prune deletes sessions idle since before, and never-paired ones idle
// since unpairedBefore. It returns how many it deleted.
func (s *Store) Prune(ctx context.Context, before, unpairedBefore time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM sessions
		WHERE updated_at < ? OR (controller_hash = '' AND updated_at < ?)`, ts(before), ts(unpairedBefore))
	if err != nil {
		return 0, fmt.Errorf("database: prune sessions: %w", err)
	}
	return res.RowsAffected()
}

// MarkUsed counts a question as played.
func (s *Store) MarkUsed(ctx context.Context, questionID string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO question_uses (question_id, uses, last_used) VALUES (?, 1, ?)
		ON CONFLICT (question_id) DO UPDATE SET uses = uses + 1, last_used = excluded.last_used`,
		questionID, ts(now))
	if err != nil {
		return fmt.Errorf("database: mark question used: %w", err)
	}
	return nil
}

// Uses returns how many times each question has been played.
func (s *Store) Uses(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT question_id, uses FROM question_uses`)
	if err != nil {
		return nil, fmt.Errorf("database: read question use: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("database: read question use: %w", err)
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("database: read question use: %w", err)
	}
	return out, nil
}

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}
