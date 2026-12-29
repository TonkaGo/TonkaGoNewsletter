package tonkagonewsletter

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"

	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/site"

	"github.com/TonkaGo/TonkaGoNewsletter/migrations"
)

// BundleManifest is the immutable public description of the newsletter
// bundle (compiled bundle, no dynamic loading).
var BundleManifest = tonkago.BundleManifest{
	Key:             "newsletter",
	Name:            "TonkaGoNewsletter",
	Version:         "1.0.0-rc.2",
	MinCore:         "1.0.0-rc.9",
	MinStudio:       "1.0.0-rc.2",
	Description:     "Newsletter: subscriptions, recipients, scheduled campaigns and throttled sending",
	StudioModule:    "/studio-module.js",
	Permissions:     []string{permissionManage},
	PermissionGroup: "Newsletter",
	PermissionCatalog: []tonkago.BundlePermission{
		{Key: permissionManage, Label: "Manage newsletters"},
	},
	Navigation: []tonkago.BundleNavigationItem{
		{Key: "newsletter", Label: "Newsletter", Icon: "mail", Route: "/admin/plugins/newsletter", Sidebar: true, Group: "communication"},
		{Key: "newsletter-recipients", Label: "Recipients", Parent: "newsletter", Route: "/admin/plugins/newsletter/recipients"},
		{Key: "newsletter-campaigns", Label: "Campaigns", Parent: "newsletter", Route: "/admin/plugins/newsletter/campaigns"},
		{Key: "newsletter-queue", Label: "Queue", Parent: "newsletter", Route: "/admin/plugins/newsletter/queue"},
		{Key: "newsletter-settings", Label: "Delivery", Parent: "newsletter", Route: "/admin/plugins/newsletter/settings"},
	},
	Routes: []tonkago.BundleRoute{
		{Method: "GET", Path: "/admin/plugins/newsletter"},
		{Method: "GET", Path: "/admin/plugins/newsletter/recipients"},
		{Method: "GET", Path: "/admin/plugins/newsletter/campaigns"},
		{Method: "GET", Path: "/admin/plugins/newsletter/queue"},
		{Method: "GET", Path: "/admin/plugins/newsletter/settings"},
		{Method: "GET", Path: apiPrefix + "/documents"},
		{Method: "POST", Path: apiPrefix + "/profiles"},
		{Method: "POST", Path: apiPrefix + "/preview"},
		{Method: "GET", Path: apiPrefix + "/campaigns"},
		{Method: "POST", Path: apiPrefix + "/campaigns"},
		{Method: "GET", Path: apiPrefix + "/campaigns/{id}"},
		{Method: "POST", Path: apiPrefix + "/campaigns/{id}/{action}"},
		{Method: "POST", Path: apiPrefix + "/campaigns/{id}/deliveries/{delivery}/retry"},
		{Method: "GET", Path: apiPrefix + "/settings"},
		{Method: "PUT", Path: apiPrefix + "/settings"},
	},
	ClassKeys: []string{"newsletter_subscriber", mirrorClass},
	BrickKeys: []string{"newsletter-signup"},
}

var (
	_ tonkago.Bundle                 = (*newsletterBundle)(nil)
	_ bundle.HostAware               = (*newsletterBundle)(nil)
	_ bundle.MigrationProvider       = (*newsletterBundle)(nil)
	_ bundle.PublicRouteProvider     = (*newsletterBundle)(nil)
	_ bundle.CronJobProvider         = (*newsletterBundle)(nil)
	_ bundle.NewsletterProvider      = (*newsletterBundle)(nil)
	_ bundle.BrickProvider           = (*newsletterBundle)(nil)
	_ bundle.BrickControllerProvider = (*newsletterBundle)(nil)
)

type newsletterBundle struct {
	mu      sync.Mutex
	host    bundle.Host
	current *service
	api     http.Handler
}

// Bundle returns the TonkaGoNewsletter bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	b := &newsletterBundle{}
	b.api = b.newAPI()
	return b
}

func (*newsletterBundle) Manifest() tonkago.BundleManifest { return BundleManifest }

func (b *newsletterBundle) AdminHandler() http.Handler { return http.HandlerFunc(b.serveAdmin) }

// Migrations exposes the bundle migrations (goose_bundle_newsletter).
func (*newsletterBundle) Migrations() fs.FS { return migrations.FS }

// BindHost receives the core host.
func (b *newsletterBundle) BindHost(host bundle.Host) {
	current, err := newService(host)
	if err != nil {
		slog.Error("newsletter bundle is off", "error", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.host, b.current = host, current
}

func (b *newsletterBundle) boundHost() bundle.Host {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.host
}

func (b *newsletterBundle) service() (*service, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.current == nil {
		return nil, errNoHost
	}
	return b.current, nil
}

// NewsletterSubscriber implements bundle.NewsletterProvider: c.Newsletter
// of page and brick forms.
func (b *newsletterBundle) NewsletterSubscriber(siteID int64) site.NewsletterSubscriber {
	current, err := b.service()
	if err != nil || siteID < 1 {
		return nil
	}
	return subscriber{service: current, siteID: siteID}
}

// CronJobs implements bundle.CronJobProvider: the dispatcher. The
// operator turns it off with TONKAGO_NEWSLETTER_HOURLY_LIMIT=0.
func (b *newsletterBundle) CronJobs() []bundle.CronJob {
	if envHourlyLimit() == 0 {
		return nil
	}
	return []bundle.CronJob{{Name: "dispatch", Every: dispatchInterval, Run: func(ctx context.Context) error {
		current, err := b.service()
		if err != nil {
			return nil // reported once by BindHost
		}
		return current.dispatch(ctx)
	}}}
}
