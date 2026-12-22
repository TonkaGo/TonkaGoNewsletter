package tonkagonewsletter

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/site"
)

const (
	dispatchInterval = 10 * time.Second
	// roundLength bounds one dispatcher run. Within it the run waits for
	// the next send slot, so limits above one mail per interval work too.
	roundLength = 50 * time.Second
	sendTimeout = 60 * time.Second
	// attemptLease outlives a send; an attempt that exceeds it counts as
	// interrupted.
	attemptLease = 2 * time.Minute
)

// dispatch is one run of the cron job newsletter:dispatch: start due
// campaigns, then send one mail after the other with the configured gap.
func (s *service) dispatch(ctx context.Context) error {
	due, err := s.store.StartDue(ctx)
	if err != nil {
		return err
	}
	for _, id := range due {
		s.campaignChanged(ctx, id, "started")
	}
	interrupted, err := s.store.Expire(ctx)
	if err != nil {
		return err
	}
	for _, id := range interrupted {
		s.campaignChanged(ctx, id, "failed")
	}
	empty, err := s.store.CompleteEmpty(ctx)
	if err != nil {
		return err
	}
	for _, id := range empty {
		s.campaignChanged(ctx, id, "completed")
	}
	status, err := s.host.MailStatus(ctx)
	if err != nil || !status.Enabled {
		return err
	}
	settings, err := s.store.Settings(ctx, s.defaultLimit)
	if err != nil {
		return err
	}
	sent := 0
	defer func() {
		if sent > 0 {
			slog.Info("newsletter mails sent", "count", sent)
		}
	}()
	for end := time.Now().Add(roundLength); time.Now().Before(end); {
		if settings.nextOpening(time.Now()).After(time.Now()) {
			return nil
		}
		item, wait, err := s.store.Claim(ctx, settings, attemptLease)
		if err != nil {
			return err
		}
		if item == nil {
			if wait <= 0 || wait > dispatchInterval || time.Now().Add(wait).After(end) {
				return nil
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
			continue
		}
		delivered, err := s.send(ctx, *item, settings)
		if err != nil {
			return err
		}
		if delivered {
			sent++
		}
	}
	return nil
}

// send delivers one claimed mail and records the result. Only a failing
// database is an error; a failed send is a result.
func (s *service) send(ctx context.Context, item claimed, settings Settings) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	status, logID, message, err := s.deliver(ctx, item)
	if err != nil {
		return false, err
	}
	// The result must be stored even when the send used up the time or the
	// server is shutting down; otherwise the mail counts as interrupted.
	finishCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	state, err := s.store.Finish(finishCtx, item, status, logID, message, settings.FailureLimit)
	if err != nil {
		return false, err
	}
	if status == "sent" || status == "failed" || status == "unknown" {
		if err := s.host.EmitEvent(finishCtx, "newsletter.delivery."+status, map[string]any{"campaign_id": item.CampaignID, "delivery_id": item.ID}); err != nil {
			slog.WarnContext(finishCtx, "Delivery event unavailable", "delivery", item.ID)
		}
	}
	switch state {
	case statusPaused:
		s.campaignChanged(finishCtx, item.CampaignID, "failed")
	case statusCompleted:
		s.campaignChanged(finishCtx, item.CampaignID, "completed")
	}
	return status == "sent", nil
}

// deliver checks the consent once more, inserts the final unsubscribe
// token and sends the stored mail.
func (s *service) deliver(ctx context.Context, item claimed) (status string, logID int64, message string, err error) {
	actor, allowed := s.dispatchAccess(ctx, item)
	if !allowed {
		return "failed", 0, "Delivery permission or mail profile unavailable.", nil
	}
	token, digest, err := newToken()
	if err != nil {
		return "", 0, "", err
	}
	eligible, err := s.store.PrepareUnsubscribe(ctx, item, digest)
	if err != nil {
		return "", 0, "", err
	}
	if !eligible {
		return "skipped", 0, "consent or object no longer available", nil
	}
	html := strings.ReplaceAll(item.HTML, item.Placeholder, token)
	link, ok := unsubscribeLink(html, token)
	if !ok {
		return "failed", 0, "unsubscribe link missing", nil
	}
	mail := bundle.RenderedMail{SiteID: item.SiteID, Profile: item.Profile, Access: actor,
		From: item.Sender, To: item.Recipient, ReplyTo: item.ReplyTo, Subject: item.Subject,
		HTML: html, ListUnsubscribe: link.String(),
		Data: map[string]any{"campaign": item.CampaignID, "delivery": item.ID},
	}
	if item.DocumentID != nil {
		mail.DocumentID = *item.DocumentID
	}
	receipt, sendErr := s.host.SendRenderedMail(ctx, mail)
	if sendErr == nil {
		return "sent", receipt.LogID, "", nil
	}
	slog.WarnContext(ctx, "newsletter mail not sent", "campaign", item.CampaignID, "delivery", item.ID, "error", sendErr)
	var unknown *site.DeliveryUnknown
	if errors.As(sendErr, &unknown) {
		return "unknown", receipt.LogID, sendErr.Error(), nil
	}
	return "failed", receipt.LogID, sendErr.Error(), nil
}

// queueState explains the sending state for the studio.
type queueState struct {
	sendStats
	// State is "off", "no_smtp", "idle", "window", "daily_limit" or
	// "sending".
	State string `json:"state"`
}

func (s *service) queueState(ctx context.Context, settings Settings) (queueState, error) {
	stats, err := s.store.Stats(ctx)
	if err != nil {
		return queueState{}, err
	}
	mail, err := s.host.MailStatus(ctx)
	if err != nil {
		return queueState{}, err
	}
	result := queueState{sendStats: stats, State: "sending"}
	now := time.Now()
	opening := settings.nextOpening(now)
	switch {
	case s.defaultLimit == 0:
		result.State = "off"
	case !mail.Enabled:
		result.State = "no_smtp"
	case stats.Pending == 0:
		result.State = "idle"
	case opening.After(now):
		result.State = "window"
		if opening.After(result.NextSendAt) {
			result.NextSendAt = opening
		}
	case settings.DailyLimit > 0 && stats.SentDay >= settings.DailyLimit:
		result.State = "daily_limit"
	}
	return result, nil
}
