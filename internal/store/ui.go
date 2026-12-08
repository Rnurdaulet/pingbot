package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Rnurdaulet/pingbot/internal/config"
)

// Tables for the web UI. Times are unix milliseconds (INTEGER/BIGINT):
// compact, unambiguous and easy to bucket for charts in both drivers.
var uiMigrations = map[string][]string{
	"sqlite": {
		`CREATE TABLE IF NOT EXISTS checks (
			target     TEXT    NOT NULL,
			at         INTEGER NOT NULL,
			result     INTEGER NOT NULL,
			latency_ms INTEGER NOT NULL,
			code       INTEGER NOT NULL DEFAULT 0,
			error      TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_checks_target_at ON checks(target, at)`,
		`CREATE TABLE IF NOT EXISTS targets (
			name       TEXT PRIMARY KEY,
			spec       TEXT    NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			username      TEXT    NOT NULL UNIQUE,
			password_hash TEXT    NOT NULL,
			created_at    INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id    INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	},
	"postgres": {
		`CREATE TABLE IF NOT EXISTS checks (
			target     TEXT     NOT NULL,
			at         BIGINT   NOT NULL,
			result     SMALLINT NOT NULL,
			latency_ms INTEGER  NOT NULL,
			code       INTEGER  NOT NULL DEFAULT 0,
			error      TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_checks_target_at ON checks(target, at)`,
		`CREATE TABLE IF NOT EXISTS targets (
			name       TEXT PRIMARY KEY,
			spec       TEXT   NOT NULL,
			created_at BIGINT NOT NULL,
			updated_at BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			username      TEXT   NOT NULL UNIQUE,
			password_hash TEXT   NOT NULL,
			created_at    BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id    BIGINT NOT NULL,
			created_at BIGINT NOT NULL,
			expires_at BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	},
}

// ErrNotFound is returned when a looked-up row does not exist.
var ErrNotFound = errors.New("not found")

func ms(t time.Time) int64 { return t.UnixMilli() }

// --- check history ---

type CheckRow struct {
	At        time.Time `json:"at"`
	Result    int       `json:"result"` // checker.Status: 0 ok, 1 slow, 2 fail
	LatencyMS int64     `json:"latency_ms"`
	Code      int       `json:"code,omitempty"`
	Error     string    `json:"error,omitempty"`
}

func (s *Store) RecordCheck(target string, at time.Time, result int, latency time.Duration, code int, errText string) error {
	_, err := s.db.Exec(s.rebind(`
		INSERT INTO checks (target, at, result, latency_ms, code, error) VALUES (?, ?, ?, ?, ?, ?)
	`), target, ms(at), result, latency.Milliseconds(), code, nullable(errText))
	return err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// RecentChecks returns the newest checks of a target, newest first.
func (s *Store) RecentChecks(target string, limit int) ([]CheckRow, error) {
	rows, err := s.db.Query(s.rebind(`
		SELECT at, result, latency_ms, code, COALESCE(error, '')
		FROM checks WHERE target = ? ORDER BY at DESC LIMIT ?
	`), target, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CheckRow
	for rows.Next() {
		var r CheckRow
		var at int64
		if err := rows.Scan(&at, &r.Result, &r.LatencyMS, &r.Code, &r.Error); err != nil {
			return nil, err
		}
		r.At = time.UnixMilli(at).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}

// Bucket aggregates checks of one time slot.
type Bucket struct {
	Start      time.Time `json:"t"`
	Total      int       `json:"n"`
	Failed     int       `json:"fail"`
	Slow       int       `json:"slow"`
	AvgLatency int64     `json:"avg_ms"`
	MaxLatency int64     `json:"max_ms"`
}

// CheckBuckets groups a target's checks since `since` into slots of width
// `step`, oldest first. Empty slots are omitted.
func (s *Store) CheckBuckets(target string, since time.Time, step time.Duration) ([]Bucket, error) {
	stepMS := step.Milliseconds()
	if stepMS <= 0 {
		return nil, fmt.Errorf("step must be > 0")
	}
	rows, err := s.db.Query(s.rebind(`
		SELECT at / ? AS slot, COUNT(*),
		       SUM(CASE WHEN result = 2 THEN 1 ELSE 0 END),
		       SUM(CASE WHEN result = 1 THEN 1 ELSE 0 END),
		       AVG(CASE WHEN result = 2 THEN NULL ELSE latency_ms END),
		       MAX(CASE WHEN result = 2 THEN NULL ELSE latency_ms END)
		FROM checks WHERE target = ? AND at >= ?
		GROUP BY slot ORDER BY slot
	`), stepMS, target, ms(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Bucket
	for rows.Next() {
		var b Bucket
		var slot int64
		var avg sql.NullFloat64
		var mx sql.NullInt64
		if err := rows.Scan(&slot, &b.Total, &b.Failed, &b.Slow, &avg, &mx); err != nil {
			return nil, err
		}
		b.Start = time.UnixMilli(slot * stepMS).UTC()
		b.AvgLatency = int64(avg.Float64)
		b.MaxLatency = mx.Int64
		out = append(out, b)
	}
	return out, rows.Err()
}

// CheckCounts returns total and failed checks of a target since `since`.
func (s *Store) CheckCounts(target string, since time.Time) (total, failed int, err error) {
	err = s.db.QueryRow(s.rebind(`
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN result = 2 THEN 1 ELSE 0 END), 0)
		FROM checks WHERE target = ? AND at >= ?
	`), target, ms(since)).Scan(&total, &failed)
	return total, failed, err
}

// PruneChecks deletes check history older than before.
func (s *Store) PruneChecks(before time.Time) (int64, error) {
	res, err := s.db.Exec(s.rebind(`DELETE FROM checks WHERE at < ?`), ms(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- targets created in the UI ---

type StoredTarget struct {
	Target    config.Target
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (s *Store) UITargets() ([]StoredTarget, error) {
	rows, err := s.db.Query(`SELECT spec, created_at, updated_at FROM targets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredTarget
	for rows.Next() {
		var spec string
		var created, updated int64
		if err := rows.Scan(&spec, &created, &updated); err != nil {
			return nil, err
		}
		var st StoredTarget
		if err := json.Unmarshal([]byte(spec), &st.Target); err != nil {
			return nil, fmt.Errorf("decode stored target: %w", err)
		}
		st.CreatedAt, st.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
		out = append(out, st)
	}
	return out, rows.Err()
}

// SaveUITarget inserts or replaces a UI target. When oldName differs from
// t.Name the target is renamed and its history follows it.
func (s *Store) SaveUITarget(oldName string, t config.Target) error {
	spec, err := json.Marshal(t)
	if err != nil {
		return err
	}
	now := ms(time.Now())
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if oldName != "" && oldName != t.Name {
		for _, q := range []string{
			`UPDATE targets SET name = ? WHERE name = ?`,
			`UPDATE status SET target = ? WHERE target = ?`,
			`UPDATE incidents SET target = ? WHERE target = ?`,
			`UPDATE checks SET target = ? WHERE target = ?`,
		} {
			if _, err := tx.Exec(s.rebind(q), t.Name, oldName); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(s.rebind(`
		INSERT INTO targets (name, spec, created_at, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET spec = excluded.spec, updated_at = excluded.updated_at
	`), t.Name, string(spec), now, now); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteTargetData removes a target and all of its history.
func (s *Store) DeleteTargetData(name string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DELETE FROM targets WHERE name = ?`,
		`DELETE FROM status WHERE target = ?`,
		`DELETE FROM incidents WHERE target = ?`,
		`DELETE FROM checks WHERE target = ?`,
	} {
		if _, err := tx.Exec(s.rebind(q), name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// --- users and sessions ---

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, passwordHash string) (User, error) {
	now := time.Now()
	var id int64
	err := s.db.QueryRow(s.rebind(`
		INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?) RETURNING id
	`), username, passwordHash, ms(now)).Scan(&id)
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, PasswordHash: passwordHash, CreatedAt: now.UTC()}, nil
}

func (s *Store) UserByName(username string) (User, error) {
	return s.scanUser(s.db.QueryRow(s.rebind(`SELECT id, username, password_hash, created_at FROM users WHERE username = ?`), username))
}

func (s *Store) UserByID(id int64) (User, error) {
	return s.scanUser(s.db.QueryRow(s.rebind(`SELECT id, username, password_hash, created_at FROM users WHERE id = ?`), id))
}

func (s *Store) scanUser(row *sql.Row) (User, error) {
	var u User
	var created int64
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.CreatedAt = time.UnixMilli(created).UTC()
	return u, nil
}

func (s *Store) Users() ([]User, error) {
	rows, err := s.db.Query(`SELECT id, username, created_at FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var created int64
		if err := rows.Scan(&u.ID, &u.Username, &created); err != nil {
			return nil, err
		}
		u.CreatedAt = time.UnixMilli(created).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SetPassword(userID int64, passwordHash string) error {
	_, err := s.db.Exec(s.rebind(`UPDATE users SET password_hash = ? WHERE id = ?`), passwordHash, userID)
	return err
}

// DeleteUser removes a user and their sessions.
func (s *Store) DeleteUser(userID int64) error {
	if _, err := s.db.Exec(s.rebind(`DELETE FROM sessions WHERE user_id = ?`), userID); err != nil {
		return err
	}
	_, err := s.db.Exec(s.rebind(`DELETE FROM users WHERE id = ?`), userID)
	return err
}

func (s *Store) CreateSession(tokenHash string, userID int64, expires time.Time) error {
	_, err := s.db.Exec(s.rebind(`
		INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)
	`), tokenHash, userID, ms(time.Now()), ms(expires))
	return err
}

// SessionUser returns the user of a live session.
func (s *Store) SessionUser(tokenHash string, now time.Time) (User, error) {
	var userID int64
	err := s.db.QueryRow(s.rebind(`
		SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > ?
	`), tokenHash, ms(now)).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return s.UserByID(userID)
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(s.rebind(`DELETE FROM sessions WHERE token_hash = ?`), tokenHash)
	return err
}

// DeleteUserSessions logs a user out everywhere, except keepHash if set.
func (s *Store) DeleteUserSessions(userID int64, keepHash string) error {
	_, err := s.db.Exec(s.rebind(`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`), userID, keepHash)
	return err
}

func (s *Store) PruneSessions(now time.Time) error {
	_, err := s.db.Exec(s.rebind(`DELETE FROM sessions WHERE expires_at <= ?`), ms(now))
	return err
}

// --- settings ---

func (s *Store) Setting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(s.rebind(`SELECT value FROM settings WHERE key = ?`), key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(s.rebind(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`), key, value)
	return err
}

// SetMute implements state.MuteStore. Zero time clears the mute.
func (s *Store) SetMute(until time.Time) error {
	if until.IsZero() {
		return s.SetSetting("mute_until", "")
	}
	return s.SetSetting("mute_until", until.UTC().Format(time.RFC3339Nano))
}

// MuteUntil returns the persisted mute deadline, zero if none.
func (s *Store) MuteUntil() time.Time {
	v, err := s.Setting("mute_until")
	if err != nil || v == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}
	}
	return t
}
