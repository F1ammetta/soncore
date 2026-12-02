package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ScrobbleItem is one outbound scrobble waiting for delivery.
type ScrobbleItem struct {
	ID          string
	UserID      string
	Service     string
	Artist      string
	Title       string
	Album       string
	DurationSec int
	StartedAt   int64
	Attempts    int
}

// SaveScrobblerAccount stores (or replaces) a linked external account. The
// session key is sealed by the caller; this layer never sees the plaintext.
func (d *DB) SaveScrobblerAccount(ctx context.Context, userID, service, username string, sealedKey []byte) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO scrobbler_accounts (user_id, service, username, session_key, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(user_id, service) DO UPDATE SET
			username = excluded.username,
			session_key = excluded.session_key,
			created_at = excluded.created_at`,
		userID, service, username, sealedKey, time.Now().Unix())
	return err
}

// ScrobblerAccount returns the linked username and sealed session key.
func (d *DB) ScrobblerAccount(ctx context.Context, userID, service string) (username string, sealedKey []byte, err error) {
	err = d.QueryRowContext(ctx, `
		SELECT username, session_key FROM scrobbler_accounts
		WHERE user_id = ? AND service = ?`, userID, service).Scan(&username, &sealedKey)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return username, sealedKey, err
}

// DeleteScrobblerAccount unlinks an external account.
func (d *DB) DeleteScrobblerAccount(ctx context.Context, userID, service string) error {
	_, err := d.ExecContext(ctx, `
		DELETE FROM scrobbler_accounts WHERE user_id = ? AND service = ?`, userID, service)
	return err
}

// CreateScrobblerAuthToken records a pending callback. Tokens live for an hour.
func (d *DB) CreateScrobblerAuthToken(ctx context.Context, token, userID string) error {
	now := time.Now().Unix()
	if _, err := d.ExecContext(ctx,
		`DELETE FROM scrobbler_auth_tokens WHERE created_at < ?`, now-3600); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO scrobbler_auth_tokens (token, user_id, created_at) VALUES (?, ?, ?)`,
		token, userID, now)
	return err
}

// ConsumeScrobblerAuthToken resolves and burns a callback token.
func (d *DB) ConsumeScrobblerAuthToken(ctx context.Context, token string) (string, error) {
	now := time.Now().Unix()
	var userID string
	err := d.InTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT user_id FROM scrobbler_auth_tokens
			WHERE token = ? AND used_at IS NULL AND created_at > ?`, token, now-3600).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE scrobbler_auth_tokens SET used_at = ? WHERE token = ?`, now, token)
		return err
	})
	return userID, err
}

// EnqueueScrobble appends a play for delivery.
func (d *DB) EnqueueScrobble(ctx context.Context, item ScrobbleItem) error {
	now := time.Now().Unix()
	_, err := d.ExecContext(ctx, `
		INSERT INTO scrobble_queue (id, user_id, service, artist, title, album,
			duration_sec, started_at, attempts, next_try_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		item.ID, item.UserID, item.Service, item.Artist, item.Title, item.Album,
		item.DurationSec, item.StartedAt, now, now)
	return err
}

// DueScrobbles returns items whose retry time has arrived, oldest first.
func (d *DB) DueScrobbles(ctx context.Context, now int64, limit int) ([]ScrobbleItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.QueryContext(ctx, `
		SELECT id, user_id, service, artist, title, COALESCE(album, ''),
		       duration_sec, started_at, attempts
		FROM scrobble_queue
		WHERE next_try_at <= ?
		ORDER BY created_at
		LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScrobbleItem
	for rows.Next() {
		var it ScrobbleItem
		if err := rows.Scan(&it.ID, &it.UserID, &it.Service, &it.Artist,
			&it.Title, &it.Album, &it.DurationSec, &it.StartedAt, &it.Attempts); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// DeleteScrobble removes a delivered (or abandoned) item.
func (d *DB) DeleteScrobble(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM scrobble_queue WHERE id = ?`, id)
	return err
}

// RetryScrobble schedules another attempt.
func (d *DB) RetryScrobble(ctx context.Context, id string, attempts int, nextTry int64) error {
	_, err := d.ExecContext(ctx, `
		UPDATE scrobble_queue SET attempts = ?, next_try_at = ? WHERE id = ?`,
		attempts, nextTry, id)
	return err
}
