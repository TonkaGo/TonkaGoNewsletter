package tonkagonewsletter

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Campaign states.
const (
	statusScheduled = "scheduled"
	statusRunning   = "running"
	statusPaused    = "paused"
	statusCompleted = "completed"
	statusCancelled = "cancelled"
)

// Pause reasons stored with a campaign.
const (
	reasonManual      = "manual"
	reasonUnscheduled = "unscheduled"
	reasonFailures    = "failures"
	reasonInterrupted = "send interrupted"
	reasonRetry       = "explicit retry"
)

// snapshot is the frozen mail of one recipient.
type snapshot struct {
	ConsentID   int64
	ObjectID    int64
	Recipient   string
	Sender      string
	ReplyTo     []string
	Subject     string
	HTML        string
	Placeholder string
}

// campaign is the state of one campaign; Counts holds the deliveries per
// status.
type campaign struct {
	ID             int64          `json:"id"`
	SiteID         int64          `json:"site_id"`
	DocumentID     *int64         `json:"document_id"`
	Status         string         `json:"status"`
	PauseReason    string         `json:"pause_reason"`
	ScheduledAt    *time.Time     `json:"scheduled_at"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	MirrorObjectID *int64         `json:"mirror_object_id"`
	Subject        string         `json:"subject"`
	Counts         map[string]int `json:"counts"`
}

func (c campaign) recipients() int {
	total := 0
	for _, count := range c.Counts {
		total += count
	}
	return total
}

const campaignSelect = `SELECT campaign.id, campaign.site_id, campaign.document_id, campaign.status, campaign.pause_reason,
	campaign.scheduled_at, campaign.created_at, campaign.updated_at, campaign.mirror_object_id,
	COALESCE((SELECT subject FROM newsletter_deliveries WHERE campaign_id = campaign.id ORDER BY id LIMIT 1), ''),
	COALESCE((SELECT jsonb_object_agg(status, total) FROM (
		SELECT status, count(*) AS total FROM newsletter_deliveries WHERE campaign_id = campaign.id GROUP BY status) AS counts), '{}')
	FROM newsletter_campaigns AS campaign `

func scanCampaign(row pgx.Row) (campaign, error) {
	var item campaign
	err := row.Scan(&item.ID, &item.SiteID, &item.DocumentID, &item.Status, &item.PauseReason, &item.ScheduledAt,
		&item.CreatedAt, &item.UpdatedAt, &item.MirrorObjectID, &item.Subject, &item.Counts)
	return item, err
}

// Create stores the campaign with every frozen mail in one transaction:
// running without sendAt, otherwise scheduled.
func (s store) Create(ctx context.Context, siteID, documentID, userID int64, sendAt *time.Time, snapshots []snapshot, profile string) (int64, error) {
	if len(snapshots) == 0 {
		return 0, invalid("No recipients selected.")
	}
	var id int64
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		status := statusRunning
		if sendAt != nil {
			status = statusScheduled
		}
		if err := tx.QueryRow(ctx, `INSERT INTO newsletter_campaigns (site_id, document_id, created_by, status, scheduled_at,smtp_profile)
			VALUES ($1, $2, $3, $4, $5,$6) RETURNING id`, siteID, documentID, userID, status, sendAt, profile).Scan(&id); err != nil {
			return fmt.Errorf("create newsletter campaign: %w", err)
		}
		for _, item := range snapshots {
			if _, ok := unsubscribeLink(item.HTML, item.Placeholder); !ok {
				return invalid("The email needs exactly one unsubscribe link.")
			}
			replyTo := item.ReplyTo
			if replyTo == nil {
				replyTo = []string{}
			}
			tag, err := tx.Exec(ctx, `INSERT INTO newsletter_deliveries
					(campaign_id, consent_id, object_id, recipient, sender, reply_to, subject, html_body, unsubscribe_placeholder, status)
				SELECT $1, id, $3, email, $5, $6, $7, $8, $9, 'pending' FROM newsletter_consents
				WHERE id = $2 AND site_id = $10 AND email = $4 AND status = 'confirmed'`,
				id, item.ConsentID, item.ObjectID, item.Recipient, item.Sender, replyTo, item.Subject, item.HTML, item.Placeholder, siteID)
			if err != nil {
				return fmt.Errorf("add newsletter delivery: %w", err)
			}
			if tag.RowsAffected() != 1 {
				return conflict("Consent changed. Reload the preview.")
			}
		}
		return nil
	})
	return id, err
}

func (s store) SetMirror(ctx context.Context, id, objectID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE newsletter_campaigns SET mirror_object_id = $2 WHERE id = $1`, id, objectID)
	return err
}

// Campaign loads one campaign (nil when unknown).
func (s store) Campaign(ctx context.Context, id int64) (*campaign, error) {
	item, err := scanCampaign(s.db.QueryRow(ctx, campaignSelect+`WHERE campaign.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load newsletter campaign: %w", err)
	}
	return &item, nil
}

// Campaigns lists the newest campaigns, of one document or of all (0).
func (s store) Campaigns(ctx context.Context, documentID int64) ([]campaign, error) {
	rows, err := s.db.Query(ctx, campaignSelect+`WHERE $1::bigint = 0 OR campaign.document_id = $1 ORDER BY campaign.id DESC LIMIT 200`, documentID)
	if err != nil {
		return nil, fmt.Errorf("list newsletter campaigns: %w", err)
	}
	defer rows.Close()
	list := []campaign{}
	for rows.Next() {
		item, err := scanCampaign(rows)
		if err != nil {
			return nil, fmt.Errorf("list newsletter campaigns: %w", err)
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// delivery is one recipient of a campaign with its send attempts.
type delivery struct {
	ID        int64     `json:"id"`
	ObjectID  *int64    `json:"object_id"`
	Recipient string    `json:"recipient"`
	Status    string    `json:"status"`
	Path      string    `json:"path"`
	ClassKey  string    `json:"class_name"`
	Attempts  []attempt `json:"attempts"`
}

type attempt struct {
	Status      string     `json:"status"`
	Error       string     `json:"error"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
}

func (s store) Deliveries(ctx context.Context, campaignID int64) ([]delivery, error) {
	rows, err := s.db.Query(ctx, `SELECT delivery.id, delivery.object_id, delivery.recipient, delivery.status,
			COALESCE((SELECT jsonb_agg(jsonb_build_object('status', status, 'error', error, 'started_at', started_at, 'completed_at', completed_at) ORDER BY id)
				FROM newsletter_delivery_attempts WHERE delivery_id = delivery.id), '[]')
		FROM newsletter_deliveries AS delivery WHERE delivery.campaign_id = $1 ORDER BY delivery.id`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("list newsletter deliveries: %w", err)
	}
	defer rows.Close()
	list := []delivery{}
	for rows.Next() {
		var item delivery
		if err := rows.Scan(&item.ID, &item.ObjectID, &item.Recipient, &item.Status, &item.Attempts); err != nil {
			return nil, fmt.Errorf("list newsletter deliveries: %w", err)
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

// RecipientObjects returns the object ids of a campaign; complete is
// false when a recipient object was deleted.
func (s store) RecipientObjects(ctx context.Context, campaignID int64) (ids []int64, complete bool, err error) {
	var missing int
	err = s.db.QueryRow(ctx, `SELECT COALESCE(array_agg(DISTINCT object_id) FILTER (WHERE object_id IS NOT NULL), '{}'),
		count(*) FILTER (WHERE object_id IS NULL) FROM newsletter_deliveries WHERE campaign_id = $1`, campaignID).Scan(&ids, &missing)
	if err != nil {
		return nil, false, fmt.Errorf("list newsletter recipients: %w", err)
	}
	return ids, missing == 0 && len(ids) > 0, nil
}

// transition is the state of a campaign before a change.
type transition struct {
	From       string
	FromReason string
}

// Transition changes the state when the campaign is in one of the from
// states; ok is false otherwise. Cancelling discards the unsent mails.
func (s store) Transition(ctx context.Context, id int64, from []string, to, reason string, sendAt *time.Time) (transition, bool, error) {
	var change transition
	ok := false
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		change, ok, err = setStatus(ctx, tx, id, from, to, reason, sendAt)
		if err != nil || !ok {
			return err
		}
		switch to {
		case statusCancelled:
			if _, err := tx.Exec(ctx, `UPDATE newsletter_deliveries SET status = 'cancelled', updated_at = now()
				WHERE campaign_id = $1 AND status = 'pending'`, id); err != nil {
				return fmt.Errorf("discard newsletter deliveries: %w", err)
			}
		case statusRunning:
			// Nothing left to send (all remaining mails failed).
			_, err := completeCampaign(ctx, tx, id)
			return err
		}
		return nil
	})
	return change, ok && err == nil, err
}

func setStatus(ctx context.Context, db querier, id int64, from []string, to, reason string, sendAt *time.Time) (transition, bool, error) {
	var change transition
	err := db.QueryRow(ctx, `UPDATE newsletter_campaigns AS campaign
		SET status = $3, pause_reason = $4, scheduled_at = COALESCE($5, campaign.scheduled_at), updated_at = now()
		FROM (SELECT id, status, pause_reason FROM newsletter_campaigns WHERE id = $1 FOR UPDATE) AS before
		WHERE campaign.id = before.id AND before.status = ANY($2)
		RETURNING before.status, before.pause_reason`, id, from, to, reason, sendAt).Scan(&change.From, &change.FromReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return change, false, nil
	}
	if err != nil {
		return change, false, fmt.Errorf("change newsletter campaign to %s: %w", to, err)
	}
	return change, true, nil
}

// completeCampaign ends a running campaign without open deliveries.
func completeCampaign(ctx context.Context, db querier, id int64) (bool, error) {
	tag, err := db.Exec(ctx, `UPDATE newsletter_campaigns AS campaign SET status = 'completed', updated_at = now()
		WHERE campaign.id = $1 AND campaign.status = 'running' AND NOT EXISTS (
			SELECT 1 FROM newsletter_deliveries WHERE campaign_id = campaign.id AND status IN ('pending', 'sending'))`, id)
	if err != nil {
		return false, fmt.Errorf("complete newsletter campaign: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// StartDue starts every scheduled campaign whose time has come.
func (s store) StartDue(ctx context.Context) ([]int64, error) {
	return s.idList(ctx, `UPDATE newsletter_campaigns SET status = 'running', updated_at = now()
		WHERE status = 'scheduled' AND scheduled_at <= now() RETURNING id`)
}

// CompleteEmpty ends running campaigns without open mails. Normally the
// last mail ends its campaign; this catches mails that disappeared with
// a deleted consent.
func (s store) CompleteEmpty(ctx context.Context) ([]int64, error) {
	return s.idList(ctx, `UPDATE newsletter_campaigns AS campaign SET status = 'completed', updated_at = now()
		WHERE status = 'running' AND NOT EXISTS (
			SELECT 1 FROM newsletter_deliveries WHERE campaign_id = campaign.id AND status IN ('pending', 'sending')) RETURNING id`)
}

// Expire marks interrupted attempts as unknown (they may have arrived)
// and pauses their campaigns; it returns the paused campaigns.
func (s store) Expire(ctx context.Context) ([]int64, error) {
	return s.idList(ctx, `WITH expired AS (
			UPDATE newsletter_deliveries SET status = 'unknown', attempt_token = NULL, lease_expires_at = NULL, updated_at = now()
			WHERE status = 'sending' AND lease_expires_at <= now() RETURNING id, campaign_id
		), attempts AS (
			UPDATE newsletter_delivery_attempts SET status = 'unknown', error = 'send interrupted', completed_at = now()
			WHERE status = 'sending' AND delivery_id IN (SELECT id FROM expired)
		)
		UPDATE newsletter_campaigns SET status = 'paused', pause_reason = '`+reasonInterrupted+`', updated_at = now()
		WHERE status = 'running' AND id IN (SELECT campaign_id FROM expired) RETURNING id`)
}

func (s store) idList(ctx context.Context, sql string) ([]int64, error) {
	rows, err := s.db.Query(ctx, sql)
	if err != nil {
		return nil, fmt.Errorf("update newsletter campaigns: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("update newsletter campaigns: %w", err)
	}
	return ids, nil
}

// claimed is one delivery reserved for sending.
type claimed struct {
	SiteID, OwnerID int64
	Profile         string
	snapshot
	ID         int64
	CampaignID int64
	DocumentID *int64
	Token      []byte
}

// Claim reserves the next delivery. Without one, wait is the time until
// the next send slot (0 = nothing to send or the daily limit is
// reached). The throttle row serializes all server instances, so the
// limits hold across them; an unfinished attempt is never sent again
// automatically.
func (s store) Claim(ctx context.Context, settings Settings, lease time.Duration) (*claimed, time.Duration, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, 0, fmt.Errorf("create newsletter attempt token: %w", err)
	}
	var item *claimed
	var wait time.Duration
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var seconds float64
		if err := tx.QueryRow(ctx, `SELECT extract(epoch FROM GREATEST(next_send_at, now()) - now())::float8
			FROM newsletter_throttle WHERE singleton FOR UPDATE`).Scan(&seconds); err != nil {
			return fmt.Errorf("lock newsletter throttle: %w", err)
		}
		next := claimed{Token: token}
		err := tx.QueryRow(ctx, `SELECT delivery.id, delivery.campaign_id, campaign.document_id,campaign.site_id,COALESCE(campaign.created_by,0),campaign.smtp_profile FROM newsletter_deliveries AS delivery
			JOIN newsletter_campaigns AS campaign ON campaign.id = delivery.campaign_id
			WHERE campaign.status = 'running' AND delivery.status = 'pending' AND NOT EXISTS (
				SELECT 1 FROM newsletter_deliveries WHERE campaign_id = campaign.id AND status = 'sending')
			ORDER BY delivery.id LIMIT 1 FOR UPDATE OF delivery, campaign SKIP LOCKED`).Scan(&next.ID, &next.CampaignID, &next.DocumentID, &next.SiteID, &next.OwnerID, &next.Profile)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("select newsletter delivery: %w", err)
		}
		if seconds > 0 {
			wait = time.Duration(seconds * float64(time.Second))
			return nil
		}
		if settings.DailyLimit > 0 {
			var sent int
			if err := tx.QueryRow(ctx, sentLastDay).Scan(&sent); err != nil {
				return fmt.Errorf("count newsletter sends: %w", err)
			}
			if sent >= settings.DailyLimit {
				return nil
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE newsletter_throttle SET next_send_at = now() + make_interval(secs => 3600.0 / $1::float8)
			WHERE singleton`, float64(settings.HourlyLimit)); err != nil {
			return fmt.Errorf("reserve newsletter send slot: %w", err)
		}
		if err := tx.QueryRow(ctx, `WITH claimed AS (
				UPDATE newsletter_deliveries SET status = 'sending', attempt_token = $2,
					lease_expires_at = now() + make_interval(secs => $3::int), updated_at = now()
				WHERE id = $1 RETURNING *
			), attempt AS (
				INSERT INTO newsletter_delivery_attempts (delivery_id, token, status) SELECT id, $2, 'sending' FROM claimed
			) SELECT recipient, sender, reply_to, subject, html_body, unsubscribe_placeholder FROM claimed`,
			next.ID, token, int(lease.Seconds())).Scan(&next.Recipient, &next.Sender, &next.ReplyTo, &next.Subject, &next.HTML, &next.Placeholder); err != nil {
			return fmt.Errorf("claim newsletter delivery: %w", err)
		}
		item = &next
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return item, wait, nil
}

// PrepareUnsubscribe stores the unsubscribe token of a claimed delivery;
// false when consent or recipient are gone since the campaign was made.
func (s store) PrepareUnsubscribe(ctx context.Context, item claimed, digest []byte) (bool, error) {
	tag, err := s.db.Exec(ctx, `INSERT INTO newsletter_unsubscribe_tokens (digest, consent_id)
		SELECT $3, consent.id FROM newsletter_deliveries AS delivery
		JOIN newsletter_consents AS consent ON consent.id = delivery.consent_id
		WHERE delivery.id = $1 AND delivery.status = 'sending' AND delivery.attempt_token = $2
			AND delivery.object_id IS NOT NULL AND consent.status = 'confirmed' AND consent.email = delivery.recipient`,
		item.ID, item.Token, digest)
	if err != nil {
		return false, fmt.Errorf("check newsletter consent: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// Finish records the result of an attempt. It returns the new state when
// the campaign ended or was paused after failureLimit failures in a row
// ("" when it goes on).
func (s store) Finish(ctx context.Context, item claimed, status string, logID int64, message string, failureLimit int) (string, error) {
	var emailLog *int64
	if logID > 0 {
		emailLog = &logID
	}
	state := ""
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE newsletter_deliveries SET status = $3, attempt_token = NULL, lease_expires_at = NULL, updated_at = now()
			WHERE id = $1 AND status = 'sending' AND attempt_token = $2`, item.ID, item.Token, status)
		if err != nil {
			return fmt.Errorf("finish newsletter delivery: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("finish newsletter delivery %d: attempt is no longer open", item.ID)
		}
		if _, err := tx.Exec(ctx, `UPDATE newsletter_delivery_attempts SET status = $3, email_log_id = $4, error = $5, completed_at = now()
			WHERE delivery_id = $1 AND token = $2 AND status = 'sending'`, item.ID, item.Token, status, emailLog, message); err != nil {
			return fmt.Errorf("finish newsletter attempt: %w", err)
		}
		if status == "failed" || status == "unknown" {
			// Failures since the last success, or since the campaign was
			// last started or resumed (its updated_at).
			var failures int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM newsletter_deliveries AS delivery
				JOIN newsletter_campaigns AS campaign ON campaign.id = delivery.campaign_id
				WHERE campaign.id = $1 AND delivery.status IN ('failed', 'unknown') AND delivery.updated_at > GREATEST(campaign.updated_at,
					(SELECT max(updated_at) FROM newsletter_deliveries WHERE campaign_id = $1 AND status = 'sent'))`, item.CampaignID).Scan(&failures); err != nil {
				return fmt.Errorf("count newsletter failures: %w", err)
			}
			if failures >= failureLimit {
				_, changed, err := setStatus(ctx, tx, item.CampaignID, []string{statusRunning}, statusPaused, reasonFailures, nil)
				if changed {
					state = statusPaused
				}
				return err
			}
		}
		completed, err := completeCampaign(ctx, tx, item.CampaignID)
		if completed {
			state = statusCompleted
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return state, nil
}

// Retry queues a failed or unknown delivery again. A completed campaign
// reopens paused, so nothing is sent before it is resumed.
func (s store) Retry(ctx context.Context, campaignID, deliveryID int64) (bool, error) {
	changed := false
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE newsletter_deliveries AS delivery SET status = 'pending', updated_at = now()
			FROM (SELECT id FROM newsletter_campaigns WHERE id = $1 AND status IN ('paused', 'completed') FOR UPDATE) AS campaign
			WHERE delivery.id = $2 AND delivery.campaign_id = campaign.id AND delivery.status IN ('failed', 'unknown')`, campaignID, deliveryID)
		if err != nil || tag.RowsAffected() != 1 {
			return err
		}
		changed = true
		_, _, err = setStatus(ctx, tx, campaignID, []string{statusCompleted}, statusPaused, reasonRetry, nil)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("retry newsletter delivery: %w", err)
	}
	return changed, nil
}
