package tonkagonewsletter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/site"
)

const permissionManage = "newsletters.manage"

var errNoHost = errors.New("newsletter: the TonkaGo host is not available or too old for this bundle")

// coreHost lists the host functions the newsletter needs. Transport,
// mail log, documents and objects stay in the core.
type coreHost interface {
	DB() bundle.DB
	Can(ctx context.Context, access bundle.Access, kind, path, right string) (bool, error)
	SystemAccess(reason string) bundle.Access
	GetObject(ctx context.Context, access bundle.Access, id int64) (*bundle.Object, error)
	EnsureFolder(ctx context.Context, access bundle.Access, path string) (int64, error)
	CreateObject(ctx context.Context, access bundle.Access, newObject bundle.NewObject) (bundle.CreatedObject, error)
	UpdateObject(ctx context.Context, access bundle.Access, id int64, data map[string]any) error
	SendMail(ctx context.Context, message site.EmailMessage) (site.EmailReceipt, error)
	bundle.MailHost
	bundle.SiteHost
	bundle.ObjectQueryHost
	bundle.RateLimitHost
	bundle.EventHost
}

// service is the newsletter logic: consents, recipient selection,
// campaigns, queue and dispatcher.
type service struct {
	host  coreHost
	store store
	// defaultLimit is the operator's hourly limit (0 = sending is off).
	defaultLimit int
	// confirmations are the double opt-in mails that are being sent;
	// confirmationSlots bounds how many go out at once.
	confirmations     sync.WaitGroup
	confirmationSlots chan struct{}
}

func newService(host bundle.Host) (*service, error) {
	full, ok := host.(coreHost)
	if !ok || full.DB() == nil {
		return nil, errNoHost
	}
	return &service{host: full, store: store{db: full.DB()}, defaultLimit: envHourlyLimit(), confirmationSlots: make(chan struct{}, 4)}, nil
}

// mayDocument checks rights on a document path; a missing right is ErrForbidden.
func (s *service) mayDocument(ctx context.Context, access bundle.Access, path string, rights ...string) error {
	for _, right := range rights {
		allowed, err := s.host.Can(ctx, access, bundle.KindDocument, path, right)
		if err != nil {
			return err
		}
		if !allowed {
			return bundle.ErrForbidden
		}
	}
	return nil
}

// campaignChanged publishes newsletter.campaign.<event> and updates the
// mirror object. Both are best effort: they never stop a send.
func (s *service) campaignChanged(ctx context.Context, id int64, event string) {
	item, err := s.store.Campaign(ctx, id)
	if err != nil || item == nil {
		slog.WarnContext(ctx, "newsletter campaign event skipped", "campaign", id, "event", event, "error", err)
		return
	}
	data := map[string]any{
		"campaign_id": item.ID, "site_id": item.SiteID, "status": item.Status, "subject": item.Subject,
		"recipients": item.recipients(), "sent": item.Counts["sent"], "failed": item.Counts["failed"] + item.Counts["unknown"],
	}
	if item.DocumentID != nil {
		data["document_id"] = *item.DocumentID
	}
	if item.PauseReason != "" {
		data["reason"] = item.PauseReason
	}
	if item.Status == statusScheduled && item.ScheduledAt != nil {
		data["scheduled_at"] = item.ScheduledAt.UTC().Format(time.RFC3339)
	}
	if err := s.host.EmitEvent(ctx, "newsletter.campaign."+event, data); err != nil {
		slog.WarnContext(ctx, "newsletter campaign event failed", "campaign", id, "event", event, "error", err)
	}
	s.syncMirror(ctx, *item)
}

// mirrorClass is the class of the campaign objects: every campaign is
// mirrored as one object with state, e-mail document and counts, so it
// can be inspected with the normal object tools. Recipients and sender
// stay in the newsletter tables (the source of truth): object rights
// know nothing about newsletter rights. The folder lets roles exclude
// the campaigns by path.
const (
	mirrorClass  = "newsletter_campaign"
	mirrorFolder = "/newsletter-campaigns"
)

func (s *service) createMirror(ctx context.Context, id int64, status string, document *bundle.MailDocument, count int) {
	access := s.host.SystemAccess("campaign object")
	folder, err := s.host.EnsureFolder(ctx, access, mirrorFolder)
	if err != nil {
		slog.WarnContext(ctx, "newsletter campaign object not created", "campaign", id, "error", err)
		return
	}
	created, err := s.host.CreateObject(ctx, access, bundle.NewObject{
		ParentID: &folder, Key: fmt.Sprintf("newsletter-campaign-%d", id), ClassKey: mirrorClass,
		Data: map[string]any{
			"campaign_id": id, "status": status, "subject": document.Subject,
			"email_document":  map[string]any{"type": bundle.KindDocument, "id": document.ID},
			"recipient_count": count, "sent_count": 0, "failed_count": 0,
		},
	})
	if err == nil {
		err = s.store.SetMirror(ctx, id, created.ID)
	}
	if err != nil {
		slog.WarnContext(ctx, "newsletter campaign object not created", "campaign", id, "error", err)
	}
}

func (s *service) syncMirror(ctx context.Context, item campaign) {
	if item.MirrorObjectID == nil {
		return
	}
	access := s.host.SystemAccess("campaign state")
	object, err := s.host.GetObject(ctx, access, *item.MirrorObjectID)
	if err == nil && object != nil {
		object.Data["status"] = item.Status
		object.Data["sent_count"] = item.Counts["sent"]
		object.Data["failed_count"] = item.Counts["failed"] + item.Counts["unknown"]
		err = s.host.UpdateObject(ctx, access, object.ID, object.Data)
	}
	if err != nil {
		slog.WarnContext(ctx, "newsletter campaign object not updated", "campaign", item.ID, "error", err)
	}
}
