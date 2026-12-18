package tonkagonewsletter

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tonkago/tonkago/bundle"
)

// querier is the common surface of the pool and a transaction.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// store persists consents, campaigns, queue and settings in the
// bundle's newsletter_* tables (campaigns and queue: store_queue.go).
type store struct{ db bundle.DB }

// inTx runs work in one transaction.
func (s store) inTx(ctx context.Context, work func(pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin newsletter transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := work(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit newsletter transaction: %w", err)
	}
	return nil
}

// Settings loads the sending speed; an unset hourly limit is the
// operator default.
func (s store) Settings(ctx context.Context, defaultLimit int) (Settings, error) {
	var settings Settings
	var hourly *int
	err := s.db.QueryRow(ctx, `SELECT hourly_limit, daily_limit, window_from, window_to, weekdays_only, timezone, failure_limit
		FROM newsletter_settings WHERE singleton`).Scan(&hourly, &settings.DailyLimit, &settings.WindowFrom, &settings.WindowTo,
		&settings.WeekdaysOnly, &settings.Timezone, &settings.FailureLimit)
	if err != nil {
		return settings, fmt.Errorf("load newsletter settings: %w", err)
	}
	settings.HourlyLimit = max(defaultLimit, 1)
	if hourly != nil {
		settings.HourlyLimit = *hourly
	}
	return settings, nil
}

func (s store) SaveSettings(ctx context.Context, settings Settings) error {
	_, err := s.db.Exec(ctx, `UPDATE newsletter_settings SET hourly_limit = $1, daily_limit = $2, window_from = $3,
		window_to = $4, weekdays_only = $5, timezone = $6, failure_limit = $7, updated_at = now() WHERE singleton`,
		settings.HourlyLimit, settings.DailyLimit, settings.WindowFrom, settings.WindowTo, settings.WeekdaysOnly,
		settings.Timezone, settings.FailureLimit)
	if err != nil {
		return fmt.Errorf("save newsletter settings: %w", err)
	}
	return nil
}

// sendStats is the state of the shared queue for the settings page.
type sendStats struct {
	Pending    int       `json:"pending"`
	SentDay    int       `json:"sent_day"`
	NextSendAt time.Time `json:"next_send_at"`
}

// sentLastDay counts real send attempts of the last 24 hours.
const sentLastDay = `SELECT count(*) FROM newsletter_delivery_attempts WHERE started_at > now() - interval '24 hours' AND status <> 'skipped'`

func (s store) Stats(ctx context.Context) (sendStats, error) {
	var stats sendStats
	err := s.db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM newsletter_deliveries AS delivery JOIN newsletter_campaigns AS campaign ON campaign.id = delivery.campaign_id
			WHERE delivery.status = 'pending' AND campaign.status = 'running'),
		(`+sentLastDay+`),
		GREATEST((SELECT next_send_at FROM newsletter_throttle WHERE singleton), now())`).
		Scan(&stats.Pending, &stats.SentDay, &stats.NextSendAt)
	if err != nil {
		return stats, fmt.Errorf("load newsletter queue state: %w", err)
	}
	return stats, nil
}

// RequestConsent stores a pending consent; false when the address is
// already confirmed or was asked within the last 15 minutes.
func (s store) RequestConsent(ctx context.Context, siteID int64, email, consentText string, digest []byte, lifetime time.Duration) (bool, error) {
	// The cooldown limits confirmation mails per address and site,
	// whatever the client address is.
	return s.consentChange(ctx, `WITH consent AS (
			INSERT INTO newsletter_consents (site_id, email, status, consent_text, confirmation_digest, confirmation_expires_at)
			VALUES ($1, $2, 'pending', $3, $4, now() + make_interval(secs => $5::int))
			ON CONFLICT (site_id, email) DO UPDATE SET
				status = 'pending', consent_text = EXCLUDED.consent_text,
				confirmation_digest = EXCLUDED.confirmation_digest,
				confirmation_expires_at = EXCLUDED.confirmation_expires_at,
				confirmed_at = NULL, updated_at = now()
			WHERE newsletter_consents.status <> 'confirmed'
				AND newsletter_consents.updated_at < now() - interval '15 minutes'
			RETURNING id, consent_text
		)`, "requested", siteID, email, consentText, digest, int(lifetime.Seconds()))
}

// Confirm redeems a confirmation token.
func (s store) Confirm(ctx context.Context, digest []byte) (bool, error) {
	return s.consentChange(ctx, `WITH consent AS (
			UPDATE newsletter_consents SET status = 'confirmed', confirmation_digest = NULL,
				confirmation_expires_at = NULL, confirmed_at = now(), updated_at = now()
			WHERE confirmation_digest = $1 AND status = 'pending' AND confirmation_expires_at > now()
			RETURNING id, consent_text
		)`, "confirmed", digest)
}

// Unsubscribe redeems an unsubscribe token.
func (s store) Unsubscribe(ctx context.Context, digest []byte) (bool, error) {
	return s.consentChange(ctx, `WITH consent AS (
			UPDATE newsletter_consents SET status = 'unsubscribed', confirmation_digest = NULL,
				confirmation_expires_at = NULL, updated_at = now()
			WHERE id = (SELECT consent_id FROM newsletter_unsubscribe_tokens WHERE digest = $1) AND status <> 'unsubscribed'
			RETURNING id, consent_text
		)`, "unsubscribed", digest)
}

// consentChange runs one consent update, records it in the history and
// drops the unsubscribe tokens of the former state.
func (s store) consentChange(ctx context.Context, update, event string, args ...any) (bool, error) {
	var id int64
	err := s.db.QueryRow(ctx, update+`, cleanup AS (
			DELETE FROM newsletter_unsubscribe_tokens WHERE consent_id IN (SELECT id FROM consent)
		), history AS (
			INSERT INTO newsletter_consent_events (consent_id, event, consent_text)
			SELECT id, '`+event+`', consent_text FROM consent RETURNING consent_id
		) SELECT consent_id FROM history`, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("newsletter consent %s: %w", event, err)
	}
	return true, nil
}

// ConfirmedConsents maps the confirmed addresses of a site to their
// consent ids.
func (s store) ConfirmedConsents(ctx context.Context, siteID int64) (map[string]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT email, id FROM newsletter_consents WHERE site_id = $1 AND status = 'confirmed'`, siteID)
	if err != nil {
		return nil, fmt.Errorf("list newsletter consents: %w", err)
	}
	defer rows.Close()
	confirmed := map[string]int64{}
	for rows.Next() {
		var email string
		var id int64
		if err := rows.Scan(&email, &id); err != nil {
			return nil, fmt.Errorf("list newsletter consents: %w", err)
		}
		confirmed[email] = id
	}
	return confirmed, rows.Err()
}
