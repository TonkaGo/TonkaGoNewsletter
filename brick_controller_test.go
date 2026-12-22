package tonkagonewsletter

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/site"
	"github.com/TonkaGo/TonkaGoCore/site/form"
)

type fakeSubscriber struct {
	got []site.NewsletterSubscription
	err error
}

func (f *fakeSubscriber) Subscribe(_ context.Context, input site.NewsletterSubscription) error {
	f.got = append(f.got, input)
	return f.err
}

func runSignup(t *testing.T, values url.Values, data map[string]any, subscriber site.NewsletterSubscriber) site.FormResult {
	t.Helper()
	provider, ok := Bundle().(bundle.BrickControllerProvider)
	if !ok {
		t.Fatal("newsletter bundle does not implement bundle.BrickControllerProvider")
	}
	controller := provider.BrickControllers()["newsletter-signup"]
	request := site.DocumentFormRequest{DocumentID: 4, Language: "de", Values: values}
	if subscriber != nil {
		request.Newsletter = subscriber
	}
	result, err := site.RunBrickSubmit(context.Background(), request,
		site.BrickInstance{ID: "b1", Type: "newsletter-signup", Data: data}, controller.Submit)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSignupBrickSubscribes(t *testing.T) {
	subscriber := &fakeSubscriber{}
	data := map[string]any{
		"consent_text":       "Ja, ich will den Newsletter.",
		"confirmation_email": map[string]any{"type": "document", "id": float64(12)},
	}
	result := runSignup(t, url.Values{"email": {" anna@example.test "}, "consent": {"yes"}}, data, subscriber)
	if len(result.Errors) != 0 || result.Flash == "" || len(subscriber.got) != 1 {
		t.Fatalf("result = %+v, calls %v", result, subscriber.got)
	}
	got := subscriber.got[0]
	if got.Email != "anna@example.test" || got.ConsentText != "Ja, ich will den Newsletter." || got.ConfirmationDocumentID != 12 {
		t.Fatalf("subscription = %+v", got)
	}
	// Without a consent text the stored consent is the default the
	// template shows.
	subscriber.got = nil
	data["consent_text"] = ""
	runSignup(t, url.Values{"email": {"anna@example.test"}, "consent": {"yes"}}, data, subscriber)
	if len(subscriber.got) != 1 || subscriber.got[0].ConsentText != DefaultConsentText {
		t.Fatalf("default consent = %v", subscriber.got)
	}
}

func TestSignupBrickRejects(t *testing.T) {
	configured := map[string]any{"confirmation_email": map[string]any{"type": "document", "id": float64(12)}}
	for name, tt := range map[string]struct {
		values     url.Values
		data       map[string]any
		subscriber *fakeSubscriber
		field      string
	}{
		"bad email":     {url.Values{"email": {"not-an-address"}, "consent": {"yes"}}, configured, &fakeSubscriber{}, "email"},
		"named address": {url.Values{"email": {"Anna <anna@example.test>"}, "consent": {"yes"}}, configured, &fakeSubscriber{}, "email"},
		"no consent":    {url.Values{"email": {"anna@example.test"}}, configured, &fakeSubscriber{}, "consent"},
		"no email doc":  {url.Values{"email": {"anna@example.test"}, "consent": {"yes"}}, map[string]any{}, &fakeSubscriber{}, form.FormError},
		"asset not doc": {url.Values{"email": {"anna@example.test"}, "consent": {"yes"}}, map[string]any{"confirmation_email": map[string]any{"type": "asset", "id": float64(3)}}, &fakeSubscriber{}, form.FormError},
		"subscribe err": {url.Values{"email": {"anna@example.test"}, "consent": {"yes"}}, configured, &fakeSubscriber{err: errors.New("smtp")}, form.FormError},
	} {
		t.Run(name, func(t *testing.T) {
			result := runSignup(t, tt.values, tt.data, tt.subscriber)
			if result.Errors[tt.field] == "" || result.Flash != "" {
				t.Fatalf("result = %+v", result)
			}
			if tt.field != form.FormError && len(tt.subscriber.got) != 0 {
				t.Fatalf("subscribed despite invalid input: %v", tt.subscriber.got)
			}
		})
	}
	if result := runSignup(t, url.Values{"email": {"anna@example.test"}, "consent": {"yes"}}, configured, nil); result.Errors[form.FormError] == "" {
		t.Fatalf("missing subscriber = %+v", result)
	}
}

func TestSignupMessagesFallBackToEnglish(t *testing.T) {
	if signupMessage("de-CH", "consent") != signupMessages["de"]["consent"] || signupMessage("pt", "consent") != signupMessages["en"]["consent"] {
		t.Fatal("language fallback")
	}
}
