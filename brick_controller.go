package tonkagonewsletter

import (
	"log/slog"
	"net/mail"
	"strings"

	"github.com/TonkaGo/TonkaGoCore/site"
	"github.com/TonkaGo/TonkaGoCore/site/form"
)

// DefaultConsentText is shown (and stored as consent) when the editor
// leaves the brick's consent text empty. render.html prints the same
// text: the stored consent must be exactly what the visitor saw.
const DefaultConsentText = "I would like to receive the newsletter and can unsubscribe at any time."

// signupMessages are the visitor-facing texts of the signup brick.
var signupMessages = map[string]map[string]string{
	"de": {
		"email":       "Bitte eine gültige E-Mail-Adresse angeben.",
		"consent":     "Bitte die Einwilligung bestätigen.",
		"unavailable": "Die Anmeldung ist im Moment nicht möglich. Bitte später erneut versuchen.",
		"success":     "Fast geschafft: Bitte den Link in der Bestätigungs-E-Mail anklicken.",
	},
	"en": {
		"email":       "Please enter a valid email address.",
		"consent":     "Please confirm your consent.",
		"unavailable": "Signing up is not possible right now. Please try again later.",
		"success":     "Almost done: please click the link in the confirmation email.",
	},
	"fr": {
		"email":       "Veuillez saisir une adresse e-mail valide.",
		"consent":     "Veuillez confirmer votre consentement.",
		"unavailable": "L'inscription n'est pas possible pour le moment. Veuillez réessayer plus tard.",
		"success":     "Presque terminé : veuillez cliquer sur le lien dans l'e-mail de confirmation.",
	},
	"it": {
		"email":       "Inserisci un indirizzo e-mail valido.",
		"consent":     "Conferma il tuo consenso.",
		"unavailable": "Al momento l'iscrizione non è possibile. Riprova più tardi.",
		"success":     "Quasi fatto: clicca sul link nell'e-mail di conferma.",
	},
	"es": {
		"email":       "Introduce una dirección de correo válida.",
		"consent":     "Confirma tu consentimiento.",
		"unavailable": "La suscripción no es posible en este momento. Inténtalo más tarde.",
		"success":     "Casi listo: haz clic en el enlace del correo de confirmación.",
	},
}

func signupMessage(language, key string) string {
	language = strings.ToLower(language)
	if i := strings.IndexAny(language, "-_"); i > 0 {
		language = language[:i]
	}
	if messages, ok := signupMessages[language]; ok {
		return messages[key]
	}
	return signupMessages["en"][key]
}

// BrickControllers implements bundle.BrickControllerProvider: the
// signup brick handles its own form (Double-Opt-in), no page form
// controller is needed.
func (*newsletterBundle) BrickControllers() map[string]site.BrickController {
	return map[string]site.BrickController{
		"newsletter-signup": {Submit: submitSignup},
	}
}

func submitSignup(c *site.BrickFormContext) error {
	email := strings.TrimSpace(c.Field("email"))
	if !validSignupAddress(email) {
		c.Fail("email", signupMessage(c.Language, "email"))
	}
	if c.Field("consent") != "yes" {
		c.Fail("consent", signupMessage(c.Language, "consent"))
	}
	if c.Failed() {
		return nil
	}
	if c.Newsletter == nil {
		slog.WarnContext(c, "newsletter signup brick: no newsletter subscriber on this site", "brick", c.Brick.ID)
		c.Fail(form.FormError, signupMessage(c.Language, "unavailable"))
		return nil
	}
	kind, confirmationID, ok := c.SettingElement("confirmation_email")
	if !ok || kind != "document" {
		slog.WarnContext(c, "newsletter signup brick: confirmation email not set", "brick", c.Brick.ID, "document", c.DocumentID)
		c.Fail(form.FormError, signupMessage(c.Language, "unavailable"))
		return nil
	}
	consent := strings.TrimSpace(c.Setting("consent_text"))
	if consent == "" {
		consent = DefaultConsentText
	}
	err := c.Newsletter.Subscribe(c, site.NewsletterSubscription{
		Email:                  email,
		ConsentText:            consent,
		ConfirmationDocumentID: confirmationID,
		Data:                   map[string]any{"Email": email},
	})
	if err != nil {
		// Configuration problems (SMTP, main domain, unpublished email)
		// are for the site owner's log, not for the visitor.
		slog.WarnContext(c, "newsletter signup brick: subscribe failed", "brick", c.Brick.ID, "document", c.DocumentID, "err", err)
		c.Fail(form.FormError, signupMessage(c.Language, "unavailable"))
		return nil
	}
	c.Flash(signupMessage(c.Language, "success"))
	return nil
}

func validSignupAddress(email string) bool {
	if email == "" || len(email) > 254 || strings.ContainsAny(email, "\r\n") {
		return false
	}
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && address.Name == ""
}
