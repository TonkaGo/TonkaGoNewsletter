package tonkagonewsletter

import (
	"net/http"

	"github.com/tonkago/tonkago"
)

// BundleManifest is the immutable public description of the newsletter
// bundle (TonkaGoShop pattern: compiled bundle, no dynamic loading).
var BundleManifest = tonkago.BundleManifest{
	Key:          "newsletter",
	Name:         "TonkaGoNewsletter",
	Version:      "0.1.0",
	Description:  "Newsletter bundle: campaigns, recipients, queue and dispatch",
	StudioModule: "/studio-module.js",
	Permissions:  []string{"newsletters.manage"},
	Navigation: []tonkago.BundleNavigationItem{
		{Key: "newsletter", Label: "Newsletter", Icon: "mail", Route: "/admin/plugins/newsletter", Sidebar: true, Group: "communication"},
		{Key: "newsletter-recipients", Label: "Empfänger", Parent: "newsletter", Route: "/admin/plugins/newsletter/recipients"},
		{Key: "newsletter-campaigns", Label: "Kampagnen", Parent: "newsletter", Route: "/admin/plugins/newsletter/campaigns"},
		{Key: "newsletter-queue", Label: "Warteschlange", Parent: "newsletter", Route: "/admin/plugins/newsletter/queue"},
	},
	Routes: []tonkago.BundleRoute{
		{Method: "GET", Path: "/admin/plugins/newsletter"},
		{Method: "GET", Path: "/admin/plugins/newsletter/recipients"},
		{Method: "GET", Path: "/admin/plugins/newsletter/campaigns"},
		{Method: "GET", Path: "/admin/plugins/newsletter/queue"},
	},
	ClassKeys: []string{"newsletter_subscriber", "newsletter_campaign"},
	BrickKeys: []string{"newsletter-signup"},
}

// Bundle implements the public TonkaGo bundle contract.
var _ tonkago.Bundle = newsletterBundle{}

type newsletterBundle struct{}

func (newsletterBundle) Manifest() tonkago.BundleManifest {
	return BundleManifest
}

func (newsletterBundle) AdminHandler() http.Handler {
	return http.HandlerFunc(serveAdmin)
}

// Bundle returns the TonkaGoNewsletter bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	return newsletterBundle{}
}
