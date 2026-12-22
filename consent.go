package tonkagonewsletter

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/site"
)

// confirmationLifetime is how long a confirmation link works.
const confirmationLifetime = 48 * time.Hour

// subscriber implements site.NewsletterSubscriber for one site
// (c.Newsletter of page and brick forms).
type subscriber struct {
	service *service
	siteID  int64
}

// Subscribe stores a pending consent and sends the confirmation mail
// (double opt-in). An address that is already confirmed, or was asked
// within the last 15 minutes, gets no mail and no error: the form must
// not reveal who is subscribed. For the same reason the mail goes out
// after the answer: neither its duration nor its errors may differ.
func (s subscriber) Subscribe(ctx context.Context, input site.NewsletterSubscription) error {
	email, err := normalizeAddress(input.Email)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.ConsentText) == "" || len(input.ConsentText) > 4096 {
		return invalid("Consent text missing or too long.")
	}
	host := s.service.host
	siteInfo, err := host.Site(ctx, s.siteID)
	if err != nil {
		return err
	}
	if siteInfo == nil {
		return bundle.ErrNotFound
	}
	status, err := host.MailStatus(ctx)
	if err != nil {
		return err
	}
	if !status.Enabled {
		return invalid("SMTP is not configured.")
	}
	// With a debug redirect the confirmation goes to somebody else, who
	// could then confirm a real address: only the redirect address itself
	// may subscribe.
	if redirect := status.DebugRedirect; len(redirect) > 0 && (len(redirect) != 1 || redirect[0] != email) {
		return invalid("Mail redirection active. Only the debug address can subscribe.")
	}
	document, err := host.MailDocument(ctx, host.SystemAccess("newsletter confirmation"), input.ConfirmationDocumentID)
	if err != nil {
		return err
	}
	if document == nil || document.SiteID != s.siteID || !document.Published {
		return invalid("Publish the confirmation email on this site.")
	}
	token, digest, err := newToken()
	if err != nil {
		return err
	}
	link, err := publicLink(siteInfo.BaseURL, confirmPath, token)
	if err != nil {
		return err
	}
	profile, err := s.service.routeProfile(ctx, host.SystemAccess("newsletter confirmation"), s.siteID, "")
	if err != nil {
		return err
	}
	created, err := s.service.store.RequestConsent(ctx, s.siteID, email, input.ConsentText, digest, confirmationLifetime)
	if err != nil || !created {
		return err
	}
	data := maps.Clone(input.Data)
	if data == nil {
		data = map[string]any{}
	}
	data["ConfirmationURL"] = link
	message := site.EmailMessage{Profile: profile, DocumentID: document.ID, Recipients: []string{email}, Data: data}
	s.service.confirmations.Go(func() {
		s.service.confirmationSlots <- struct{}{}
		defer func() { <-s.service.confirmationSlots }()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
		defer cancel()
		if _, err := host.SendMail(ctx, message); err != nil {
			slog.ErrorContext(ctx, "newsletter confirmation mail failed", "document", message.DocumentID, "err", err)
		}
	})
	return nil
}

// publicTexts are the visitor texts of the confirm and unsubscribe page.
type publicTexts struct {
	ConfirmTitle, ConfirmDone, UnsubscribeTitle, UnsubscribeDone, InvalidLink, TooMany, Unavailable string
}

var publicMessages = map[string]publicTexts{
	"de": {"Newsletter-Anmeldung bestätigen", "Ihre Anmeldung wurde bestätigt.", "Newsletter abbestellen", "Sie wurden abgemeldet.",
		"Link ungültig, abgelaufen oder bereits verwendet.", "Zu viele Anfragen. Bitte später erneut versuchen.", "Das ist im Moment nicht möglich. Bitte später erneut versuchen."},
	"en": {"Confirm newsletter subscription", "Your subscription is confirmed.", "Unsubscribe from newsletter", "You have been unsubscribed.",
		"This link is invalid, expired or already used.", "Too many requests. Please try again later.", "This is not possible right now. Please try again later."},
	"fr": {"Confirmer l'inscription à la newsletter", "Votre inscription est confirmée.", "Se désabonner de la newsletter", "Vous êtes désabonné.",
		"Ce lien est invalide, expiré ou déjà utilisé.", "Trop de requêtes. Veuillez réessayer plus tard.", "Impossible pour le moment. Veuillez réessayer plus tard."},
	"it": {"Conferma l'iscrizione alla newsletter", "La tua iscrizione è confermata.", "Annulla l'iscrizione alla newsletter", "La tua iscrizione è stata annullata.",
		"Link non valido, scaduto o già utilizzato.", "Troppe richieste. Riprova più tardi.", "Al momento non è possibile. Riprova più tardi."},
	"es": {"Confirmar la suscripción al boletín", "Su suscripción está confirmada.", "Cancelar la suscripción al boletín", "Su suscripción se ha cancelado.",
		"El enlace no es válido, ha caducado o ya se ha utilizado.", "Demasiadas solicitudes. Inténtelo más tarde.", "No es posible en este momento. Inténtelo más tarde."},
}

// publicLanguage picks the first known language of Accept-Language.
func publicLanguage(r *http.Request) string {
	for _, entry := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		code, _, _ := strings.Cut(strings.TrimSpace(entry), ";")
		code, _, _ = strings.Cut(strings.ToLower(code), "-")
		if _, ok := publicMessages[code]; ok {
			return code
		}
	}
	return "en"
}

var publicPage = template.Must(template.New("public").Parse(`<!doctype html>
<html lang="{{ .Language }}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>{{ .Title }}</title>
<style>body{font:1rem/1.6 system-ui,sans-serif;max-width:32rem;margin:15vh auto;padding:0 1.5rem;color:#222;background:#fff}
h1{font-size:1.5rem;line-height:1.3}button{font:inherit;padding:.6rem 1.2rem;border:0;border-radius:.4rem;background:#1f4fd8;color:#fff;cursor:pointer}
@media (prefers-color-scheme:dark){body{color:#eee;background:#161616}}</style></head>
<body><h1>{{ .Title }}</h1>{{ if .Message }}<p>{{ .Message }}</p>{{ end }}
{{ if .Token }}<form method="post" action="{{ .Action }}"><input type="hidden" name="token" value="{{ .Token }}"><button type="submit">{{ .Title }}</button></form>{{ end }}
</body></html>`))

type publicView struct {
	Language, Title, Message, Token, Action string
}

// PublicRoutes implements bundle.PublicRouteProvider: confirm and
// unsubscribe, also under their former core paths (links in mails that
// were already sent).
func (b *newsletterBundle) PublicRoutes() []bundle.PublicRoute {
	return []bundle.PublicRoute{
		{Path: "/confirm", Handler: b.publicAction(false), Aliases: []string{legacyConfirmPath}},
		{Path: "/unsubscribe", Handler: b.publicAction(true), Aliases: []string{legacyUnsubscribePath}},
	}
}

// publicAction shows a button on GET and changes the consent on POST
// only: mail scanners open every link of a mail.
func (b *newsletterBundle) publicAction(unsubscribe bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Cache-Control", "no-store")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		header.Set("X-Content-Type-Options", "nosniff")
		language := publicLanguage(r)
		texts := publicMessages[language]
		view := publicView{Language: language, Title: texts.ConfirmTitle, Action: confirmPath}
		done, event := texts.ConfirmDone, "newsletter.confirmed"
		if unsubscribe {
			view.Title, view.Action = texts.UnsubscribeTitle, unsubscribePath
			done, event = texts.UnsubscribeDone, "newsletter.unsubscribed"
		}
		respond := func(status int, message string) {
			view.Message = message
			header.Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(status)
			_ = publicPage.Execute(w, view)
		}
		service, err := b.service()
		if err != nil {
			respond(http.StatusServiceUnavailable, texts.Unavailable)
			return
		}
		queryTokens := r.URL.Query()["token"]
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			if len(queryTokens) != 1 || len(queryTokens[0]) != tokenLength {
				respond(http.StatusBadRequest, texts.InvalidLink)
				return
			}
			view.Token = queryTokens[0]
			respond(http.StatusOK, "")
			return
		case http.MethodPost:
		default:
			header.Set("Allow", "GET, HEAD, POST")
			respond(http.StatusMethodNotAllowed, "")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/x-www-form-urlencoded" && mediaType != "multipart/form-data" {
			respond(http.StatusUnsupportedMediaType, "")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if mediaType == "multipart/form-data" {
			err = r.ParseMultipartForm(4096)
		} else {
			err = r.ParseForm()
		}
		if err != nil {
			respond(http.StatusBadRequest, texts.InvalidLink)
			return
		}
		tokens := r.PostForm["token"]
		// One-click unsubscribe (RFC 8058): the mail provider posts to the
		// link of the header, the token is in the address.
		oneClick := unsubscribe && len(tokens) == 0 && r.PostForm.Get("List-Unsubscribe") == "One-Click"
		if oneClick {
			tokens = queryTokens
		}
		if len(tokens) != 1 {
			respond(http.StatusBadRequest, texts.InvalidLink)
			return
		}
		digest, err := tokenDigest(tokens[0])
		if err != nil {
			respond(http.StatusBadRequest, texts.InvalidLink)
			return
		}
		// Mail providers send the one-click requests of all their users from
		// a few addresses, so these are not limited per client; the token
		// has 256 random bits.
		if !oneClick {
			wait, err := service.host.AllowClient(r)
			if err != nil {
				slog.ErrorContext(r.Context(), "newsletter rate limit failed", "error", err)
				respond(http.StatusServiceUnavailable, texts.Unavailable)
				return
			}
			if wait > 0 {
				header.Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
				respond(http.StatusTooManyRequests, texts.TooMany)
				return
			}
		}
		redeem := service.store.Confirm
		if unsubscribe {
			redeem = service.store.Unsubscribe
		}
		applied, err := redeem(r.Context(), digest)
		if err != nil {
			slog.ErrorContext(r.Context(), "newsletter action failed", "error", err)
			respond(http.StatusServiceUnavailable, texts.Unavailable)
			return
		}
		if !applied {
			respond(http.StatusBadRequest, texts.InvalidLink)
			return
		}
		if err := service.host.EmitEvent(r.Context(), event, nil); err != nil && !errors.Is(err, r.Context().Err()) {
			slog.WarnContext(r.Context(), "newsletter event failed", "event", event, "error", err)
		}
		respond(http.StatusOK, done)
	})
}
