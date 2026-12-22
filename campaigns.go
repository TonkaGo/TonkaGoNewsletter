package tonkagonewsletter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// selection is the audience of a campaign: the objects of one class with
// an e-mail field, optionally filtered.
type selection struct {
	Profile    string          `json:"smtp_profile"`
	DocumentID int64           `json:"document_id"`
	ClassID    int64           `json:"class_id"`
	EmailField string          `json:"email_field"`
	Published  *bool           `json:"published"`
	Data       json.RawMessage `json:"data"`
}

type recipient struct {
	Object    bundle.Object
	ConsentID int64
	Email     string
}

type objectRef struct {
	ID     int64  `json:"object_id"`
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

type duplicate struct {
	Email   string      `json:"email"`
	Objects []objectRef `json:"objects"`
}

// preview is the checked audience; nothing is sent.
type preview struct {
	Profile    string
	SiteID     int64
	Recipients []recipient
	Excluded   []objectRef
	Duplicates []duplicate
}

// fingerprint binds a later start to exactly this audience.
func (p preview) fingerprint() (string, error) {
	payload, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode newsletter preview: %w", err)
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:]), nil
}

// preview lists the recipients the user may see. Addresses without a
// confirmed consent of the site and duplicates are left out.
func (s *service) preview(ctx context.Context, access bundle.Access, chosen selection) (preview, *bundle.MailDocument, error) {
	var result preview
	if chosen.DocumentID < 1 || chosen.ClassID < 1 {
		return result, nil, invalid("Select an email document and object class.")
	}
	if !access.Has(permissionManage) {
		return result, nil, bundle.ErrForbidden
	}
	document, err := s.host.MailDocument(ctx, access, chosen.DocumentID)
	if err != nil {
		return result, nil, err
	}
	if document == nil {
		return result, nil, bundle.ErrNotFound
	}
	if err := s.may(ctx, access, bundle.KindDocument, document.Path, bundle.RightView, bundle.RightPublish); err != nil {
		return result, nil, err
	}
	if !access.HasSite(permissionManage, document.SiteID) {
		return result, nil, bundle.ErrForbidden
	}
	if !document.Published || document.SiteID < 1 {
		return result, nil, invalid("The email document is unpublished.")
	}
	result.SiteID = document.SiteID
	result.Profile, err = s.routeProfile(ctx, access, result.SiteID, chosen.Profile)
	if err != nil {
		return result, nil, err
	}
	class, err := s.host.ClassDetail(ctx, access, chosen.ClassID)
	if err != nil {
		return result, nil, err
	}
	if class == nil {
		return result, nil, bundle.ErrNotFound
	}
	if !slices.ContainsFunc(class.Fields, func(field bundle.ClassField) bool {
		return field.Name == chosen.EmailField && field.Type == "email" && !field.Localized
	}) {
		return result, nil, invalid("Select a non-localized email field.")
	}
	confirmed, err := s.store.ConfirmedConsents(ctx, document.SiteID)
	if err != nil {
		return result, nil, err
	}
	grouped := map[string][]bundle.Object{}
	err = s.host.EachObject(ctx, access, bundle.ObjectQuery{ClassID: class.ID, Published: chosen.Published, Data: chosen.Data}, func(object bundle.Object) bool {
		raw, _ := object.Data[chosen.EmailField].(string)
		email, err := normalizeAddress(raw)
		if err != nil {
			result.Excluded = append(result.Excluded, objectRef{ID: object.ID, Path: object.Path, Reason: "invalid_email"})
			return true
		}
		grouped[email] = append(grouped[email], object)
		return true
	})
	if err != nil {
		return result, nil, err
	}
	addresses := make([]string, 0, len(grouped))
	for email := range grouped {
		addresses = append(addresses, email)
	}
	slices.Sort(addresses)
	for _, email := range addresses {
		matches := grouped[email]
		if len(matches) > 1 {
			double := duplicate{Email: email}
			for _, object := range matches {
				double.Objects = append(double.Objects, objectRef{ID: object.ID, Path: object.Path})
			}
			result.Duplicates = append(result.Duplicates, double)
			continue
		}
		if confirmed[email] == 0 {
			result.Excluded = append(result.Excluded, objectRef{ID: matches[0].ID, Path: matches[0].Path, Reason: "unconfirmed_consent"})
			continue
		}
		result.Recipients = append(result.Recipients, recipient{Object: matches[0], ConsentID: confirmed[email], Email: email})
	}
	return result, document, nil
}

// maxScheduleAhead bounds the send time of a scheduled campaign.
const maxScheduleAhead = 366 * 24 * time.Hour

func checkSendAt(sendAt time.Time) error {
	if now := time.Now(); !sendAt.After(now) || sendAt.After(now.Add(maxScheduleAhead)) {
		return invalid("Schedule delivery within the next year.")
	}
	return nil
}

// start renders every recipient's mail and stores the campaign: sending
// starts now, or at sendAt. The stored mails are final, later changes of
// the document or the objects do not change them; the consent is checked
// again before each send. expected is the fingerprint of the preview the
// user reviewed.
func (s *service) start(ctx context.Context, access bundle.Access, chosen selection, expected string, sendAt *time.Time) (int64, error) {
	if access.UserID() < 1 {
		return 0, bundle.ErrForbidden
	}
	if sendAt != nil {
		if err := checkSendAt(*sendAt); err != nil {
			return 0, err
		}
	}
	audience, document, err := s.preview(ctx, access, chosen)
	if err != nil {
		return 0, err
	}
	current, err := audience.fingerprint()
	if err != nil {
		return 0, err
	}
	if expected == "" || expected != current {
		return 0, conflict("Recipients changed. Reload the preview.")
	}
	if len(audience.Recipients) == 0 {
		return 0, invalid("No recipients with confirmed consent.")
	}
	status, err := s.host.MailStatus(ctx)
	if err != nil {
		return 0, err
	}
	if !status.Enabled {
		return 0, invalid("SMTP is not configured.")
	}
	siteInfo, err := s.host.Site(ctx, audience.SiteID)
	if err != nil {
		return 0, err
	}
	if siteInfo == nil {
		return 0, bundle.ErrNotFound
	}
	snapshots := make([]snapshot, 0, len(audience.Recipients))
	for _, person := range audience.Recipients {
		token, _, err := newToken()
		if err != nil {
			return 0, err
		}
		link, err := publicLink(siteInfo.BaseURL, unsubscribePath, token)
		if err != nil {
			return 0, err
		}
		subject, html, err := document.Render(ctx, map[string]any{
			"Object": person.Object.Data, "Email": person.Email, "UnsubscribeURL": link,
		})
		if err != nil {
			return 0, fmt.Errorf("render newsletter for object %d: %w", person.Object.ID, err)
		}
		if !hasExactLink(html, token, link) {
			return 0, invalid("The template needs exactly one unsubscribe link ({{ .Data.UnsubscribeURL }}).")
		}
		snapshots = append(snapshots, snapshot{
			ConsentID: person.ConsentID, ObjectID: person.Object.ID, Recipient: person.Email,
			Sender: document.From, ReplyTo: document.ReplyTo, Subject: subject, HTML: html, Placeholder: token,
		})
	}
	id, err := s.store.Create(ctx, audience.SiteID, document.ID, access.UserID(), sendAt, snapshots, audience.Profile)
	if err != nil {
		return 0, err
	}
	state, event := statusRunning, "started"
	if sendAt != nil {
		state, event = statusScheduled, "scheduled"
	}
	s.createMirror(ctx, id, state, document, len(snapshots))
	s.campaignChanged(ctx, id, event)
	return id, nil
}

// hasExactLink requires one unsubscribe link, on the domain of the site.
func hasExactLink(html, token, expected string) bool {
	target, ok := unsubscribeLink(html, token)
	want, err := url.Parse(expected)
	return ok && err == nil && strings.Count(html, token) == 1 &&
		target.Scheme == want.Scheme && target.Host == want.Host && target.Path == want.Path
}

// campaign loads a campaign the user may see: view right on the e-mail
// document (modify: publish too) and on every recipient object. Campaigns
// with deleted documents or objects are visible to administrators only.
func (s *service) campaign(ctx context.Context, access bundle.Access, id int64, modify bool) (*campaign, error) {
	if !access.Has(permissionManage) {
		return nil, bundle.ErrForbidden
	}
	item, err := s.store.Campaign(ctx, id)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, bundle.ErrNotFound
	}
	return item, s.authorize(ctx, access, item, modify)
}

func (s *service) authorize(ctx context.Context, access bundle.Access, item *campaign, modify bool) error {
	if access.IsAdmin() {
		return nil
	}
	if !access.HasSite(permissionManage, item.SiteID) || item.DocumentID == nil {
		return bundle.ErrForbidden
	}
	document, err := s.host.MailDocument(ctx, access, *item.DocumentID)
	if err != nil {
		return err
	}
	if document == nil {
		return bundle.ErrForbidden
	}
	rights := []string{bundle.RightView}
	if modify {
		rights = append(rights, bundle.RightPublish)
	}
	if err := s.may(ctx, access, bundle.KindDocument, document.Path, rights...); err != nil {
		return err
	}
	ids, complete, err := s.store.RecipientObjects(ctx, item.ID)
	if err != nil {
		return err
	}
	if !complete {
		return bundle.ErrForbidden
	}
	visible := 0
	err = s.host.EachObject(ctx, access, bundle.ObjectQuery{IDs: ids, WithoutData: true}, func(bundle.Object) bool {
		visible++
		return true
	})
	if err != nil {
		return err
	}
	if visible != len(ids) {
		return bundle.ErrForbidden
	}
	return nil
}

// campaigns lists the visible campaigns, newest first (documentID 0 =
// of all documents).
func (s *service) campaigns(ctx context.Context, access bundle.Access, documentID int64) ([]campaign, error) {
	if !access.Has(permissionManage) {
		return nil, bundle.ErrForbidden
	}
	all, err := s.store.Campaigns(ctx, documentID)
	if err != nil {
		return nil, err
	}
	visible := make([]campaign, 0, len(all))
	for _, item := range all {
		err := s.authorize(ctx, access, &item, false)
		if errors.Is(err, bundle.ErrForbidden) || errors.Is(err, bundle.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		visible = append(visible, item)
	}
	return visible, nil
}

// deliveries lists the recipients of a campaign with path and class.
func (s *service) deliveries(ctx context.Context, access bundle.Access, campaignID int64) ([]delivery, error) {
	list, err := s.store.Deliveries(ctx, campaignID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(list))
	for _, item := range list {
		if item.ObjectID != nil {
			ids = append(ids, *item.ObjectID)
		}
	}
	if len(ids) == 0 {
		return list, nil
	}
	objects := make(map[int64]bundle.Object, len(ids))
	if err := s.host.EachObject(ctx, access, bundle.ObjectQuery{IDs: ids, WithoutData: true}, func(object bundle.Object) bool {
		objects[object.ID] = object
		return true
	}); err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ObjectID != nil {
			object := objects[*list[i].ObjectID]
			list[i].Path, list[i].ClassKey = object.Path, object.ClassKey
		}
	}
	return list, nil
}

// campaignAction is one state change the studio offers.
type campaignAction struct {
	from   []string
	to     string
	reason string
	event  string
	denied string
}

var campaignActions = map[string]campaignAction{
	"pause":      {[]string{statusRunning}, statusPaused, reasonManual, "paused", "Only running campaigns can be paused."},
	"resume":     {[]string{statusPaused, statusScheduled}, statusRunning, "", "resumed", "Cannot resume campaign."},
	"schedule":   {[]string{statusPaused, statusScheduled}, statusScheduled, "", "scheduled", "Cannot schedule campaign."},
	"unschedule": {[]string{statusScheduled}, statusPaused, reasonUnscheduled, "paused", "Campaign not scheduled."},
	"cancel":     {[]string{"draft", statusScheduled, statusRunning, statusPaused}, statusCancelled, "", "cancelled", "Campaign already ended."},
}

// change runs a campaign action; sendAt is the new time of "schedule".
func (s *service) change(ctx context.Context, access bundle.Access, id int64, name string, sendAt *time.Time) error {
	action, ok := campaignActions[name]
	if !ok {
		return bundle.ErrNotFound
	}
	if _, err := s.campaign(ctx, access, id, true); err != nil {
		return err
	}
	if name == "schedule" {
		if sendAt == nil {
			return invalid("Specify a delivery time.")
		}
		if err := checkSendAt(*sendAt); err != nil {
			return err
		}
	} else {
		sendAt = nil
	}
	before, changed, err := s.store.Transition(ctx, id, action.from, action.to, action.reason, sendAt)
	if err != nil {
		return err
	}
	if !changed {
		return conflict(action.denied)
	}
	event := action.event
	if name == "resume" && (before.From == statusScheduled || before.FromReason == reasonUnscheduled) {
		event = "started"
	}
	s.campaignChanged(ctx, id, event)
	if name == "resume" {
		if item, err := s.store.Campaign(ctx, id); err == nil && item != nil && item.Status == statusCompleted {
			s.campaignChanged(ctx, id, "completed")
		}
	}
	return nil
}

// retry queues one failed delivery again. An unknown attempt may have
// arrived, so the user confirms the risk of a duplicate.
func (s *service) retry(ctx context.Context, access bundle.Access, campaignID, deliveryID int64, acknowledged bool) error {
	if _, err := s.campaign(ctx, access, campaignID, true); err != nil {
		return err
	}
	if !acknowledged {
		return invalid("Confirm the risk of duplicates.")
	}
	changed, err := s.store.Retry(ctx, campaignID, deliveryID)
	if err != nil {
		return err
	}
	if !changed {
		return conflict("Only failed emails from paused or completed campaigns can be retried.")
	}
	return nil
}
