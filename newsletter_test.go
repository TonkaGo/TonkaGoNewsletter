package tonkagonewsletter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
	"github.com/TonkaGo/TonkaGoCore/site"

	"github.com/TonkaGo/TonkaGoNewsletter/migrations"
)

// testHost is a core host on a real database; mails are recorded.
type testHost struct {
	sendMail func() error // result of SendMail, nil = success
	bundle.Host
	t        *testing.T
	pool     *pgxpool.Pool
	document bundle.MailDocument
	template string
	status   bundle.MailStatus
	sendErr  func(to string) error
	sent     []bundle.RenderedMail
	messages []site.EmailMessage
	events   []string
	data     []map[string]any
	denied   map[string]bool // object paths the caller may not see
	wait     time.Duration
}

func (h *testHost) DB() bundle.DB { return h.pool }
func (h *testHost) Can(_ context.Context, access bundle.Access, kind, path, _ string) (bool, error) {
	return access.IsAdmin() || !h.denied[path], nil
}
func (h *testHost) SystemAccess(reason string) bundle.Access {
	return bundletest.SystemAccess(h.t, reason)
}
func (h *testHost) GetObject(_ context.Context, _ bundle.Access, id int64) (*bundle.Object, error) {
	object := &bundle.Object{ID: id}
	err := h.pool.QueryRow(context.Background(), `SELECT data FROM objects WHERE id = $1`, id).Scan(&object.Data)
	return object, err
}
func (h *testHost) EnsureFolder(ctx context.Context, _ bundle.Access, path string) (int64, error) {
	var id int64
	err := h.pool.QueryRow(ctx, `INSERT INTO objects (key, path, type, data) VALUES ($1, $2, 'folder', '{}')
		ON CONFLICT (path) DO UPDATE SET key = EXCLUDED.key RETURNING id`, strings.TrimPrefix(path, "/"), path).Scan(&id)
	return id, err
}
func (h *testHost) CreateObject(ctx context.Context, _ bundle.Access, object bundle.NewObject) (bundle.CreatedObject, error) {
	var id int64
	err := h.pool.QueryRow(ctx, `INSERT INTO objects (key, path, type, class_id, data)
		SELECT $1, '/' || $1, 'object', id, $3 FROM object_classes WHERE key = $2 RETURNING id`, object.Key, object.ClassKey, object.Data).Scan(&id)
	return bundle.CreatedObject{ID: id}, err
}
func (h *testHost) UpdateObject(ctx context.Context, _ bundle.Access, id int64, data map[string]any) error {
	_, err := h.pool.Exec(ctx, `UPDATE objects SET data = $2 WHERE id = $1`, id, data)
	return err
}
func (h *testHost) SendMail(_ context.Context, message site.EmailMessage) (site.EmailReceipt, error) {
	var err error
	if h.sendMail != nil {
		err = h.sendMail()
	}
	h.messages = append(h.messages, message)
	return site.EmailReceipt{}, err
}
func (h *testHost) MailStatus(context.Context) (bundle.MailStatus, error) { return h.status, nil }
func (h *testHost) MailDocument(_ context.Context, _ bundle.Access, id int64) (*bundle.MailDocument, error) {
	if id != h.document.ID {
		return nil, nil
	}
	document := h.document
	document.Render = func(_ context.Context, data map[string]any) (string, string, error) {
		var output bytes.Buffer
		err := template.Must(template.New("mail").Parse(h.template)).Execute(&output, data)
		return document.Subject, output.String(), err
	}
	return &document, nil
}
func (h *testHost) SendRenderedMail(_ context.Context, message bundle.RenderedMail) (site.EmailReceipt, error) {
	if h.sendErr != nil {
		if err := h.sendErr(message.To); err != nil {
			return site.EmailReceipt{}, err
		}
	}
	h.sent = append(h.sent, message)
	return site.EmailReceipt{}, nil
}
func (h *testHost) Site(context.Context, int64) (*bundle.SiteInfo, error) {
	return &bundle.SiteInfo{ID: 1, BaseURL: "https://example.test"}, nil
}
func (h *testHost) ClassDetail(_ context.Context, _ bundle.Access, id int64) (*bundle.ClassDetail, error) {
	return &bundle.ClassDetail{ID: id, Fields: []bundle.ClassField{{Name: "email", Type: "email"}, {Name: "name", Type: "input"}}}, nil
}
func (h *testHost) EachObject(ctx context.Context, access bundle.Access, query bundle.ObjectQuery, visit func(bundle.Object) bool) error {
	rows, err := h.pool.Query(ctx, `SELECT id, path, data FROM objects WHERE ($1 = 0 OR class_id = $1) AND ($2::bigint[] IS NULL OR id = ANY($2)) ORDER BY id`, query.ClassID, query.IDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var object bundle.Object
		if err := rows.Scan(&object.ID, &object.Path, &object.Data); err != nil {
			return err
		}
		if !access.IsAdmin() && h.denied[object.Path] {
			continue
		}
		if !visit(object) {
			break
		}
	}
	return rows.Err()
}
func (h *testHost) AllowClient(*http.Request) (time.Duration, error) { return h.wait, nil }
func (h *testHost) EmitEvent(_ context.Context, name string, data map[string]any) error {
	h.events = append(h.events, name)
	h.data = append(h.data, data)
	return nil
}

type fixture struct {
	*testHost
	bundle  *newsletterBundle
	service *service
	admin   bundle.Access
	chosen  selection
}

// newFixture has one published e-mail document and one confirmed
// recipient per address.
func newFixture(t *testing.T, addresses ...string) *fixture {
	t.Helper()
	pool := bundletest.DB(t, "newsletter", migrations.FS)
	ctx := t.Context()
	var userID, documentID, classID int64
	one := func(target *int64, sql string, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	one(&userID, `INSERT INTO users (username, email, password_hash, display_name) VALUES ('editor', 'editor@example.test', 'x', 'Editor') RETURNING id`)
	one(&documentID, `INSERT INTO documents (site_id, key, path, type, published) VALUES (1, 'news', '/news', 'email', true) RETURNING id`)
	one(&classID, `INSERT INTO object_classes (key, name, definition) VALUES ('contact', 'Contact', '{"fields":[{"name":"email","type":"email"}]}') RETURNING id`)
	for i, address := range addresses {
		key := string(rune('a' + i))
		if _, err := pool.Exec(ctx, `INSERT INTO objects (key, path, type, class_id, data) VALUES ($1, '/' || $1, 'object', $2, jsonb_build_object('email', $3::text, 'name', $1::text))`, key, classID, address); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO newsletter_consents (site_id, email, status, consent_text, confirmed_at) VALUES (1, $1, 'confirmed', 'Ja', now())`, address); err != nil {
			t.Fatal(err)
		}
	}
	host := &testHost{
		t: t, pool: pool, denied: map[string]bool{}, status: bundle.MailStatus{Enabled: true, From: "news@example.test"},
		document: bundle.MailDocument{ID: documentID, SiteID: 1, Path: "/news", Published: true, Subject: "Neues", From: "news@example.test"},
		template: `<p>Hallo {{ .Object.name }}</p><a href="{{ .UnsubscribeURL }}">Abmelden</a>`,
	}
	b := Bundle().(*newsletterBundle)
	b.BindHost(host)
	service, err := b.service()
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{testHost: host, bundle: b, service: service, admin: bundletest.UserAccess(t, userID, true),
		chosen: selection{DocumentID: documentID, ClassID: classID, EmailField: "email"}}
}

func (f *fixture) fast() {
	f.t.Helper()
	if err := f.service.store.SaveSettings(f.t.Context(), Settings{HourlyLimit: maxHourlyLimit, Timezone: "UTC", FailureLimit: 2}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) start(sendAt *time.Time) int64 {
	f.t.Helper()
	audience, _, err := f.service.preview(f.t.Context(), f.admin, f.chosen)
	if err != nil {
		f.t.Fatal(err)
	}
	fingerprint, err := audience.fingerprint()
	if err != nil {
		f.t.Fatal(err)
	}
	id, err := f.service.start(f.t.Context(), f.admin, f.chosen, fingerprint, sendAt)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) dispatch() {
	f.t.Helper()
	if err := f.service.dispatch(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) state(id int64) campaign {
	f.t.Helper()
	item, err := f.service.store.Campaign(f.t.Context(), id)
	if err != nil || item == nil {
		f.t.Fatalf("campaign %d: %v %v", id, item, err)
	}
	return *item
}

func (f *fixture) wantEvents(want ...string) {
	f.t.Helper()
	for i := range want {
		want[i] = "newsletter." + want[i]
	}
	if !slices.Equal(f.events, want) {
		f.t.Fatalf("events = %v, want %v", f.events, want)
	}
}

func TestCampaignSendsFrozenMails(t *testing.T) {
	f := newFixture(t, "anna@example.test", "ben@example.test")
	f.fast()
	id := f.start(nil)
	f.template = `<p>changed later</p>`
	f.dispatch()
	if len(f.sent) != 2 || f.sent[0].To != "anna@example.test" || !strings.Contains(f.sent[0].HTML, "Hallo a") {
		t.Fatalf("sent = %+v", f.sent)
	}
	// The link of the header and of the text is the same and works once.
	link, err := url.Parse(f.sent[0].ListUnsubscribe)
	if err != nil || link.Host != "example.test" || link.Path != unsubscribePath {
		t.Fatalf("list unsubscribe = %q", f.sent[0].ListUnsubscribe)
	}
	if !strings.Contains(f.sent[0].HTML, template.HTMLEscapeString(link.String())) {
		t.Fatalf("mail lacks %s: %s", link, f.sent[0].HTML)
	}
	item := f.state(id)
	if item.Status != statusCompleted || item.Counts["sent"] != 2 {
		t.Fatalf("campaign = %+v", item)
	}
	f.wantEvents("campaign.started", "delivery.sent", "delivery.sent", "campaign.completed")
	if f.data[3]["sent"] != 2 || f.data[3]["campaign_id"] != id {
		t.Fatalf("event data = %v", f.data[3])
	}
	// The mirror object follows.
	object, err := f.GetObject(t.Context(), f.admin, *item.MirrorObjectID)
	if err != nil || object.Data["status"] != statusCompleted || object.Data["sent_count"] != float64(2) {
		t.Fatalf("mirror = %+v, %v", object, err)
	}
	// Object rights know nothing about newsletter rights.
	for _, field := range []string{"recipients", "sender"} {
		if _, exists := object.Data[field]; exists {
			t.Fatalf("mirror exposes %s: %v", field, object.Data)
		}
	}
}

func TestThrottleSendsOneByOne(t *testing.T) {
	f := newFixture(t, "anna@example.test", "ben@example.test")
	id := f.start(nil) // default: 60 per hour
	f.dispatch()
	f.dispatch()
	if len(f.sent) != 1 {
		t.Fatalf("sent %d mails at once, want 1", len(f.sent))
	}
	var gap float64
	if err := f.pool.QueryRow(t.Context(), `SELECT extract(epoch FROM next_send_at - now())::float8 FROM newsletter_throttle`).Scan(&gap); err != nil || gap < 50 || gap > 60 {
		t.Fatalf("gap = %v s, %v", gap, err)
	}
	// Daily limit: the free slot is not used.
	if _, err := f.pool.Exec(t.Context(), `UPDATE newsletter_throttle SET next_send_at = now()`); err != nil {
		t.Fatal(err)
	}
	settings := Settings{HourlyLimit: maxHourlyLimit, DailyLimit: 1, Timezone: "UTC", FailureLimit: 3}
	if err := f.service.store.SaveSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	queue, err := f.service.queueState(t.Context(), settings)
	if err != nil || len(f.sent) != 1 || queue.State != "daily_limit" || queue.Pending != 1 {
		t.Fatalf("sent = %d, queue = %+v, %v", len(f.sent), queue, err)
	}
	f.fast()
	f.dispatch()
	if len(f.sent) != 2 || f.state(id).Status != statusCompleted {
		t.Fatalf("sent = %d, campaign = %+v", len(f.sent), f.state(id))
	}
}

func TestScheduledCampaign(t *testing.T) {
	f := newFixture(t, "anna@example.test")
	f.fast()
	later := time.Now().Add(time.Hour)
	id := f.start(&later)
	f.dispatch()
	if len(f.sent) != 0 || f.state(id).Status != statusScheduled {
		t.Fatalf("sent = %d, campaign = %+v", len(f.sent), f.state(id))
	}
	// Unschedule, plan again, then the time comes.
	ctx := t.Context()
	if err := f.service.change(ctx, f.admin, id, "unschedule", nil); err != nil {
		t.Fatal(err)
	}
	if got := f.state(id); got.Status != statusPaused || got.PauseReason != reasonUnscheduled {
		t.Fatalf("unscheduled = %+v", got)
	}
	past := time.Now().Add(-time.Minute)
	if err := f.service.change(ctx, f.admin, id, "schedule", &past); !errors.Is(err, bundle.ErrInvalid) {
		t.Fatalf("past time = %v", err)
	}
	if err := f.service.change(ctx, f.admin, id, "schedule", &later); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE newsletter_campaigns SET scheduled_at = now()`); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	if len(f.sent) != 1 || f.state(id).Status != statusCompleted {
		t.Fatalf("sent = %d, campaign = %+v", len(f.sent), f.state(id))
	}
	f.wantEvents("campaign.scheduled", "campaign.paused", "campaign.scheduled", "campaign.started", "delivery.sent", "campaign.completed")
}

func TestCancelDiscardsUnsentMails(t *testing.T) {
	f := newFixture(t, "anna@example.test", "ben@example.test")
	id := f.start(nil)
	f.dispatch()
	ctx := t.Context()
	if err := f.service.change(ctx, f.admin, id, "cancel", nil); err != nil {
		t.Fatal(err)
	}
	f.fast()
	f.dispatch()
	item := f.state(id)
	if len(f.sent) != 1 || item.Status != statusCancelled || item.Counts["sent"] != 1 || item.Counts["cancelled"] != 1 {
		t.Fatalf("sent = %d, campaign = %+v", len(f.sent), item)
	}
	for _, action := range []string{"cancel", "resume", "pause", "unschedule"} {
		if err := f.service.change(ctx, f.admin, id, action, nil); !errors.Is(err, bundle.ErrConflict) {
			t.Fatalf("%s after cancel = %v", action, err)
		}
	}
	f.wantEvents("campaign.started", "delivery.sent", "campaign.cancelled")
}

func TestFailuresPauseAndRetry(t *testing.T) {
	f := newFixture(t, "a@example.test", "b@example.test", "c@example.test", "d@example.test")
	f.fast() // pauses after 2 failures in a row
	f.sendErr = func(to string) error {
		switch to {
		case "a@example.test", "c@example.test":
			return errors.New("rejected")
		case "d@example.test":
			return &site.DeliveryUnknown{Err: errors.New("no answer")}
		}
		return nil
	}
	id := f.start(nil)
	f.dispatch()
	item := f.state(id)
	if item.Status != statusPaused || item.PauseReason != reasonFailures || item.Counts["sent"] != 1 || item.Counts["failed"] != 2 || item.Counts["unknown"] != 1 {
		t.Fatalf("campaign = %+v", item)
	}
	f.wantEvents("campaign.started", "delivery.failed", "delivery.sent", "delivery.failed", "delivery.unknown", "campaign.failed")
	// Retry needs the acknowledgement and waits for the resume.
	f.sendErr = nil
	ctx := t.Context()
	deliveries, err := f.service.deliveries(ctx, f.admin, id)
	if err != nil || len(deliveries) != 4 || deliveries[0].Path != "/a" || len(deliveries[0].Attempts) != 1 || deliveries[0].Attempts[0].Error != "rejected" {
		t.Fatalf("deliveries = %+v, %v", deliveries, err)
	}
	if err := f.service.retry(ctx, f.admin, id, deliveries[0].ID, false); !errors.Is(err, bundle.ErrInvalid) {
		t.Fatalf("retry without acknowledgement = %v", err)
	}
	if err := f.service.retry(ctx, f.admin, id, deliveries[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := f.service.retry(ctx, f.admin, id, deliveries[1].ID, true); !errors.Is(err, bundle.ErrConflict) {
		t.Fatalf("retry of a sent mail = %v", err)
	}
	f.dispatch()
	if len(f.sent) != 1 {
		t.Fatal("a paused campaign sent a mail")
	}
	if err := f.service.change(ctx, f.admin, id, "resume", nil); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	if len(f.sent) != 2 || f.state(id).Status != statusCompleted {
		t.Fatalf("sent = %d, campaign = %+v", len(f.sent), f.state(id))
	}
}

func TestInterruptedSendIsNotRepeated(t *testing.T) {
	f := newFixture(t, "anna@example.test")
	f.fast()
	id := f.start(nil)
	settings, _ := f.service.store.Settings(t.Context(), 60)
	if item, _, err := f.service.store.Claim(t.Context(), settings, time.Second); err != nil || item == nil {
		t.Fatalf("claim = %v, %v", item, err)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE newsletter_deliveries SET lease_expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	if item := f.state(id); len(f.sent) != 0 || item.Status != statusPaused || item.Counts["unknown"] != 1 {
		t.Fatalf("campaign = %+v", item)
	}
}

func TestWithdrawnConsentIsSkipped(t *testing.T) {
	f := newFixture(t, "anna@example.test")
	f.fast()
	id := f.start(nil)
	if _, err := f.pool.Exec(t.Context(), `UPDATE newsletter_consents SET status = 'unsubscribed'`); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	if item := f.state(id); len(f.sent) != 0 || item.Status != statusCompleted || item.Counts["skipped"] != 1 {
		t.Fatalf("campaign = %+v", item)
	}
}

func TestDeletedConsentEndsCampaign(t *testing.T) {
	f := newFixture(t, "anna@example.test")
	id := f.start(nil)
	if _, err := f.pool.Exec(t.Context(), `DELETE FROM newsletter_consents`); err != nil {
		t.Fatal(err)
	}
	f.dispatch()
	if item := f.state(id); len(f.sent) != 0 || item.Status != statusCompleted {
		t.Fatalf("campaign = %+v", item)
	}
	f.wantEvents("campaign.started", "campaign.completed")
}

func TestPreviewAndStartRules(t *testing.T) {
	f := newFixture(t, "anna@example.test", "ben@example.test")
	ctx := t.Context()
	for _, email := range []string{"ben@EXAMPLE.test", "nobody@example.test", "not an address"} {
		if _, err := f.pool.Exec(ctx, `INSERT INTO objects (key, path, type, class_id, data) VALUES ($1, '/x/' || $1, 'object', $2, jsonb_build_object('email', $1::text))`, email, f.chosen.ClassID); err != nil {
			t.Fatal(err)
		}
	}
	audience, _, err := f.service.preview(ctx, f.admin, f.chosen)
	if err != nil || len(audience.Recipients) != 1 || len(audience.Duplicates) != 1 || len(audience.Excluded) != 2 {
		t.Fatalf("preview = %+v, %v", audience, err)
	}
	if _, err := f.service.start(ctx, f.admin, f.chosen, "stale", nil); !errors.Is(err, bundle.ErrConflict) {
		t.Fatalf("stale fingerprint = %v", err)
	}
	if _, _, err := f.service.preview(ctx, bundletest.UserAccess(t, 5, false), f.chosen); !errors.Is(err, bundle.ErrForbidden) {
		t.Fatalf("without permission = %v", err)
	}
	fingerprint, _ := audience.fingerprint()
	f.template = `<p>no link</p>`
	if _, err := f.service.start(ctx, f.admin, f.chosen, fingerprint, nil); !errors.Is(err, bundle.ErrInvalid) {
		t.Fatalf("without unsubscribe link = %v", err)
	}
	f.status.Enabled = false
	if _, err := f.service.start(ctx, f.admin, f.chosen, fingerprint, nil); !errors.Is(err, bundle.ErrInvalid) {
		t.Fatalf("without smtp = %v", err)
	}
}

func TestCampaignNeedsEveryRecipient(t *testing.T) {
	f := newFixture(t, "anna@example.test", "ben@example.test")
	id := f.start(nil)
	editor := bundletest.UserAccess(t, 5, false, permissionManage)
	if _, err := f.service.campaign(t.Context(), editor, id, true); err != nil {
		t.Fatal(err)
	}
	f.denied["/b"] = true
	if _, err := f.service.campaign(t.Context(), editor, id, false); !errors.Is(err, bundle.ErrForbidden) {
		t.Fatalf("hidden recipient = %v", err)
	}
	if list, err := f.service.campaigns(t.Context(), editor, 0); err != nil || len(list) != 0 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}

func TestDoubleOptInAndUnsubscribe(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	subscribe := func() {
		t.Helper()
		if err := f.bundle.NewsletterSubscriber(1).Subscribe(ctx, site.NewsletterSubscription{Email: " Carla@Example.test ", ConsentText: "Ja", ConfirmationDocumentID: f.document.ID}); err != nil {
			t.Fatal(err)
		}
	}
	subscribe()
	subscribe() // cooldown: no second mail
	// The same mailbox in another spelling.
	for _, variant := range []string{"carla@example.test", "CARLA@example.test"} {
		if err := f.bundle.NewsletterSubscriber(1).Subscribe(ctx, site.NewsletterSubscription{Email: variant, ConsentText: "Ja", ConfirmationDocumentID: f.document.ID}); err != nil {
			t.Fatal(err)
		}
	}
	f.service.confirmations.Wait()
	if len(f.messages) != 1 || f.messages[0].Recipients[0] != "Carla@example.test" {
		t.Fatalf("messages = %+v", f.messages)
	}
	link, _ := url.Parse(f.messages[0].Data["ConfirmationURL"].(string))
	handler := func(path string) http.Handler {
		for _, route := range f.bundle.PublicRoutes() {
			if "/b/newsletter"+route.Path == path || slices.Contains(route.Aliases, path) {
				return route.Handler
			}
		}
		t.Fatalf("no route %s", path)
		return nil
	}
	serve := func(method, target, body string) *httptest.ResponseRecorder {
		parsed, _ := url.Parse(target)
		request := httptest.NewRequest(method, target, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Accept-Language", "en-GB,de;q=0.5")
		response := httptest.NewRecorder()
		handler(parsed.Path).ServeHTTP(response, request)
		return response
	}
	// GET changes nothing (mail scanners), POST confirms once.
	page := serve("GET", link.String(), "")
	if page.Code != 200 || !strings.Contains(page.Body.String(), "Confirm newsletter subscription") || len(f.events) != 0 {
		t.Fatalf("confirm page = %d %s", page.Code, page.Body)
	}
	form := "token=" + link.Query().Get("token")
	if got := serve("POST", legacyConfirmPath, form); got.Code != 200 {
		t.Fatalf("confirm = %d %s", got.Code, got.Body)
	}
	if got := serve("POST", confirmPath, form); got.Code != 400 {
		t.Fatalf("second confirm = %d", got.Code)
	}
	f.wait = time.Minute
	if got := serve("POST", confirmPath, form); got.Code != 429 || got.Header().Get("Retry-After") == "" {
		t.Fatalf("rate limit = %d", got.Code)
	}
	// One-click unsubscribe from the mail header, not rate limited.
	token, digest, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO newsletter_unsubscribe_tokens (digest, consent_id) SELECT $1, id FROM newsletter_consents`, digest); err != nil {
		t.Fatal(err)
	}
	if got := serve("POST", unsubscribePath+"?token="+token, "List-Unsubscribe=One-Click"); got.Code != 200 {
		t.Fatalf("one click = %d %s", got.Code, got.Body)
	}
	confirmed, err := f.service.store.ConfirmedConsents(ctx, 1)
	if err != nil || len(confirmed) != 0 {
		t.Fatalf("still subscribed: %v %v", confirmed, err)
	}
	f.wantEvents("confirmed", "unsubscribed")
	// A redirect to another address must not confirm a real one.
	f.status.DebugRedirect = []string{"debug@example.test"}
	if err := f.bundle.NewsletterSubscriber(1).Subscribe(ctx, site.NewsletterSubscription{Email: "x@example.test", ConsentText: "Ja", ConfirmationDocumentID: f.document.ID}); !errors.Is(err, bundle.ErrInvalid) {
		t.Fatalf("debug redirect = %v", err)
	}
}

// The answer of the signup form is the same whether the mail goes out or
// not: it neither waits for the mail nor reports its errors.
func TestSignupDoesNotWaitForTheMail(t *testing.T) {
	f := newFixture(t)
	release := make(chan struct{})
	f.sendMail = func() error {
		<-release
		return errors.New("smtp down")
	}
	err := f.bundle.NewsletterSubscriber(1).Subscribe(t.Context(), site.NewsletterSubscription{Email: "new@example.test", ConsentText: "Ja", ConfirmationDocumentID: f.document.ID})
	close(release)
	f.service.confirmations.Wait()
	if err != nil || len(f.messages) != 1 {
		t.Fatalf("subscribe = %v, %d mails", err, len(f.messages))
	}
}

func (f *fixture) AccessFromRequest(*http.Request) (bundle.Access, error) { return f.admin, nil }

func TestAdminAPI(t *testing.T) {
	f := newFixture(t, "anna@example.test")
	f.bundle.BindHost(struct {
		*fixture
	}{f})
	call := func(method, path string, body any) (int, map[string]any) {
		t.Helper()
		payload, _ := json.Marshal(body)
		response := httptest.NewRecorder()
		f.bundle.AdminHandler().ServeHTTP(response, httptest.NewRequest(method, apiPrefix+path, bytes.NewReader(payload)))
		var decoded any
		if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, response.Body)
		}
		object, _ := decoded.(map[string]any)
		return response.Code, object
	}
	code, preview := call("POST", "/preview", f.chosen)
	if code != 200 || len(preview["recipients"].([]any)) != 1 || preview["hourly_limit"] != float64(60) {
		t.Fatalf("preview = %d %v", code, preview)
	}
	start := map[string]any{"document_id": f.chosen.DocumentID, "class_id": f.chosen.ClassID, "email_field": "email",
		"fingerprint": preview["fingerprint"], "send_at": time.Now().Add(time.Hour).Format(time.RFC3339)}
	if code, created := call("POST", "/campaigns", start); code != 200 || created["id"] != float64(1) {
		t.Fatalf("start = %d %v", code, created)
	}
	if code, campaign := call("GET", "/campaigns/1", nil); code != 200 || campaign["status"] != statusScheduled || len(campaign["deliveries"].([]any)) != 1 {
		t.Fatalf("campaign = %d %v", code, campaign)
	}
	if code, result := call("POST", "/campaigns/1/cancel", nil); code != 200 {
		t.Fatalf("cancel = %d %v", code, result)
	}
	code, result := call("POST", "/campaigns/1/cancel", nil)
	if code != 409 || result["error"].(map[string]any)["message"] != "Campaign already ended." || adminLabels["Campaign already ended."][0] != "Die Kampagne ist bereits beendet." {
		t.Fatalf("second cancel = %d %v", code, result)
	}
	if code, _ := call("POST", "/campaigns/99/pause", nil); code != 404 {
		t.Fatalf("unknown campaign = %d", code)
	}
	settings := Settings{HourlyLimit: 120, DailyLimit: 500, WindowFrom: "08:00", WindowTo: "18:00", WeekdaysOnly: true, Timezone: "Europe/Zurich", FailureLimit: 5}
	if code, saved := call("PUT", "/settings", settings); code != 200 || saved["settings"].(map[string]any)["hourly_limit"] != float64(120) {
		t.Fatalf("settings = %d %v", code, saved)
	}
	settings.WindowTo = "07:00"
	if code, _ := call("PUT", "/settings", settings); code != 400 {
		t.Fatalf("bad window = %d", code)
	}
}

func TestSendingWindow(t *testing.T) {
	settings := Settings{HourlyLimit: 60, FailureLimit: 3, WindowFrom: "08:00", WindowTo: "18:00", WeekdaysOnly: true, Timezone: "Europe/Zurich"}
	if err := settings.validate(); err != nil {
		t.Fatal(err)
	}
	for now, want := range map[string]string{
		"2026-12-18T10:00:00+01:00": "2026-12-18T10:00:00+01:00", // Friday, open
		"2026-12-18T06:30:00+01:00": "2026-12-18T08:00:00+01:00",
		"2026-12-18T18:00:00+01:00": "2026-12-21T08:00:00+01:00", // Monday
		"2026-12-20T12:00:00+01:00": "2026-12-21T08:00:00+01:00",
		"2026-03-27T20:00:00+01:00": "2026-03-30T08:00:00+02:00", // daylight saving starts
	} {
		at, _ := time.Parse(time.RFC3339, now)
		expected, _ := time.Parse(time.RFC3339, want)
		if got := settings.nextOpening(at); !got.Equal(expected) {
			t.Errorf("nextOpening(%s) = %s, want %s", now, got, want)
		}
	}
	always := Settings{Timezone: "UTC"}
	if now := time.Now(); !always.nextOpening(now).Equal(now) {
		t.Error("no window must always be open")
	}
}

func TestHourlyLimitFromEnvironment(t *testing.T) {
	for raw, want := range map[string]int{"": 60, "120": 120, "0": 0, "seven": 0, "-1": 0, "100001": 0} {
		t.Setenv(hourlyLimitEnv, raw)
		if got := envHourlyLimit(); got != want {
			t.Errorf("%q = %d, want %d", raw, got, want)
		}
	}
	t.Setenv(hourlyLimitEnv, "0")
	if jobs := (&newsletterBundle{}).CronJobs(); len(jobs) != 0 {
		t.Error("limit 0 must turn the dispatcher off")
	}
}

func TestUnsubscribeLink(t *testing.T) {
	token := strings.Repeat("a", tokenLength)
	for body, want := range map[string]bool{
		`<a href="https://example.test/b/newsletter/unsubscribe?token=` + token + `">x</a>`:             true,
		`<a href="https://example.test/_tonkago/newsletter/unsubscribe?token=` + token + `">x</a>`:      true,
		`https://example.test/b/newsletter/unsubscribe?token=` + token:                                  false,
		`<a href="https://example.test/other?token=` + token + `">x</a>`:                                false,
		`<a href="https://u@example.test/b/newsletter/unsubscribe?token=` + token + `">x</a>`:           false,
		`<a href="/b/newsletter/unsubscribe?token=` + token + `">x</a>`:                                 false,
		`<a href="https://example.test/b/newsletter/unsubscribe?token=x&amp;token=` + token + `">x</a>`: false,
	} {
		if _, ok := unsubscribeLink(body, token); ok != want {
			t.Errorf("unsubscribeLink(%s) = %v, want %v", body, ok, want)
		}
	}
	if link, err := publicLink("https://example.test", confirmPath, token); err != nil || !regexp.MustCompile(`^https://example\.test/b/newsletter/confirm\?token=a{43}$`).MatchString(link) {
		t.Errorf("publicLink = %q, %v", link, err)
	}
	if _, err := publicLink("", confirmPath, token); !errors.Is(err, bundle.ErrInvalid) {
		t.Errorf("missing domain = %v", err)
	}
}

type profileHost struct {
	coreHost
	actor      bundle.Access
	defaultKey string
	revoked    bool
}

func (h *profileHost) UserAccess(context.Context, int64) (bundle.Access, error) { return h.actor, nil }
func (h *profileHost) MailProfiles(context.Context, bundle.Access, int64) ([]string, error) {
	return []string{"main", "bulk"}, nil
}
func (h *profileHost) MailProfile(_ context.Context, _ bundle.Access, _ int64, key string) (string, error) {
	if h.revoked {
		return "", bundle.ErrForbidden
	}
	if key == "" {
		return h.defaultKey, nil
	}
	return key, nil
}
func TestCampaignProfilePinAndRevocation(t *testing.T) {
	for _, revoked := range []bool{false, true} {
		f := newFixture(t, "test@example.test")
		f.fast()
		h := &profileHost{coreHost: f.service.host, actor: f.admin, defaultKey: "bulk"}
		f.service.host = h
		f.start(nil)
		h.defaultKey = "main"
		h.revoked = revoked
		f.dispatch()
		if revoked && len(f.sent) != 0 {
			t.Fatal("sent after permission was revoked")
		}
		if !revoked && (len(f.sent) != 1 || f.sent[0].Profile != "bulk") {
			t.Fatal("did not keep the original transport")
		}
	}
}
