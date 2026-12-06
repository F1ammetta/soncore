package scrobble

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"soncore/internal/auth"
	"soncore/internal/db"
)

const (
	serviceLastFM = "lastfm"
	maxAttempts   = 5
	drainInterval = time.Minute
)

// Service links users to Last.fm and delivers their plays from a queue.
type Service struct {
	DB     *db.DB
	Vault  *auth.Vault
	Client *Client
	Log    *slog.Logger
	Now    func() time.Time

	wg sync.WaitGroup
}

// Wait blocks until the delivery loop exits (shutdown ordering).
func (s *Service) Wait() {
	if s != nil {
		s.wg.Wait()
	}
}

// Configured reports whether API credentials are present.
func (s *Service) Configured() bool {
	return s != nil && s.Client != nil && s.Client.APIKey != "" && s.Client.Secret != ""
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Status returns whether the user has linked Last.fm.
func (s *Service) Status(ctx context.Context, userID string) (connected bool, username string, err error) {
	name, _, err := s.DB.ScrobblerAccount(ctx, userID, serviceLastFM)
	if errors.Is(err, db.ErrNotFound) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, name, nil
}

// ConnectURL starts the auth flow: a token is tied to the user, because the
// browser comes back from last.fm without our SameSite=Strict cookie. callback
// is the absolute URL Last.fm should return to; empty uses the API account's
// registered callback.
func (s *Service) ConnectURL(ctx context.Context, userID, callback string) (string, error) {
	token, err := s.Client.GetToken(ctx)
	if err != nil {
		return "", err
	}
	if err := s.DB.CreateScrobblerAuthToken(ctx, token, userID); err != nil {
		return "", err
	}
	return AuthURL(s.Client.APIKey, token, callback), nil
}

// CompleteConnect exchanges the approved token for a session key.
func (s *Service) CompleteConnect(ctx context.Context, token string) (string, error) {
	userID, err := s.DB.ConsumeScrobblerAuthToken(ctx, token)
	if err != nil {
		return "", err
	}
	username, sessionKey, err := s.Client.GetSession(ctx, token)
	if err != nil {
		return "", err
	}
	sealed, err := s.Vault.Seal(sessionKey)
	if err != nil {
		return "", err
	}
	if err := s.DB.SaveScrobblerAccount(ctx, userID, serviceLastFM, username, sealed); err != nil {
		return "", err
	}
	s.Log.Info("last.fm linked", "user", userID, "account", username)
	return username, nil
}

// Disconnect unlinks the account and drops queued plays.
func (s *Service) Disconnect(ctx context.Context, userID string) error {
	return s.DB.DeleteScrobblerAccount(ctx, userID, serviceLastFM)
}

// session returns the user's plaintext session key.
func (s *Service) session(ctx context.Context, userID string) (string, error) {
	_, sealed, err := s.DB.ScrobblerAccount(ctx, userID, serviceLastFM)
	if err != nil {
		return "", err
	}
	return s.Vault.Open(sealed)
}

// NowPlaying is best-effort: a failure must never affect playback.
func (s *Service) NowPlaying(ctx context.Context, userID string, t Track) {
	key, err := s.session(ctx, userID)
	if err != nil {
		return
	}
	if err := s.Client.UpdateNowPlaying(ctx, key, t); err != nil {
		s.Log.Debug("last.fm now playing", "user", userID, "err", err)
	}
}

// Enqueue records a play for delivery. Not connected means no-op.
func (s *Service) Enqueue(ctx context.Context, userID string, t Track) error {
	if _, _, err := s.DB.ScrobblerAccount(ctx, userID, serviceLastFM); err != nil {
		return nil
	}
	return s.DB.EnqueueScrobble(ctx, db.ScrobbleItem{
		ID:          uuid.NewString(),
		UserID:      userID,
		Service:     serviceLastFM,
		Artist:      t.Artist,
		Title:       t.Title,
		Album:       t.Album,
		DurationSec: t.DurationSec,
		StartedAt:   t.StartedAt,
	})
}

// Start runs the delivery loop until the context is cancelled.
func (s *Service) Start(ctx context.Context) {
	if !s.Configured() {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.drain(ctx)
		ticker := time.NewTicker(drainInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.drain(ctx)
			}
		}
	}()
}

// DrainOnce is used by tests and at boot.
func (s *Service) DrainOnce(ctx context.Context) {
	s.drain(ctx)
}

func (s *Service) drain(ctx context.Context) {
	items, err := s.DB.DueScrobbles(ctx, s.now().Unix(), 50)
	if err != nil {
		s.Log.Warn("scrobble queue", "err", err)
		return
	}
	for _, it := range items {
		key, err := s.session(ctx, it.UserID)
		if err != nil {
			// No account any more: the play can never be delivered.
			_ = s.DB.DeleteScrobble(ctx, it.ID)
			continue
		}
		t := Track{
			Artist:      it.Artist,
			Title:       it.Title,
			Album:       it.Album,
			DurationSec: it.DurationSec,
			StartedAt:   it.StartedAt,
		}
		if err := s.Client.Scrobble(ctx, key, t); err != nil {
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.Permanent() {
				s.Log.Warn("last.fm rejected a scrobble", "user", it.UserID, "err", err)
				_ = s.DB.DeleteScrobble(ctx, it.ID)
				continue
			}
			attempts := it.Attempts + 1
			if attempts >= maxAttempts {
				s.Log.Warn("last.fm scrobble dropped", "user", it.UserID, "err", err)
				_ = s.DB.DeleteScrobble(ctx, it.ID)
				continue
			}
			backoff := time.Duration(1<<attempts) * time.Minute
			_ = s.DB.RetryScrobble(ctx, it.ID, attempts, s.now().Add(backoff).Unix())
			s.Log.Debug("last.fm scrobble retry", "user", it.UserID, "attempt", attempts, "err", err)
			continue
		}
		_ = s.DB.DeleteScrobble(ctx, it.ID)
	}
}
