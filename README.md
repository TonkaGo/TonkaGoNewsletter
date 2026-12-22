# TonkaGoNewsletter

Newsletters for TonkaGo: signup with double opt-in, recipient selection, scheduled
campaigns, and throttled sending that stays off spam lists.

The bundle is compiled into the project binary as a Go module. The core only sends
single mails; everything about newsletters lives here.

The pages of the bundle in the studio are in German. This readme names the labels as
they appear there, with the English meaning in brackets.

## Features

- **Signup:** the brick `newsletter-signup` contains the form and its logic. Whoever
  signs up confirms through a link that works for 48 hours; only then does the consent
  count. One mailbox gets at most one confirmation mail in 15 minutes, whatever the
  spelling of the address. The form answers the same way for every address and does not
  wait for the mail, so it does not reveal who is subscribed. Mail errors are in the
  log. Your own forms use `c.Newsletter.Subscribe`.
- **Recipients:** objects of a class with an e-mail field, filtered if needed. The
  preview shows recipients, duplicates and excluded objects. Nobody gets a mail without
  a confirmed consent.
- **Campaigns:** start now or schedule for a time, pause, resume, reschedule,
  unschedule, cancel.
- **Sending:** one by one at an even pace, with an hourly limit, a daily limit, a
  sending window, and a pause after errors.
- **Unsubscribing:** a link in every mail and the unsubscribe button of mail programs
  (List-Unsubscribe, one-click as in RFC 8058).

## Installation

```go
import newsletter "github.com/TonkaGo/TonkaGoNewsletter"

tonkago.Run(os.Args[1:], os.Stdout,
	tonkago.WithBundle(newsletter.Bundle()),
)
```

Install with `go get github.com/TonkaGo/TonkaGoNewsletter@v0.2.0-beta.1`.

The migrations run at startup. After that **Newsletter** appears in the studio under
**Communication**. It needs the right "Newsletter verwalten" (manage newsletters,
`newsletters.manage`).

| Requirement | Why |
|---|---|
| [Named SMTP profiles](https://tonkago.github.io/TonkaGoDocs/Core/emails/#named-transports) or a single shared `TONKAGO_SMTP_HOST` | Configure delivery before starting a campaign. Named profiles replace the single-server connection. |
| Main domain of the site | used in the confirmation and unsubscribe links |
| `TONKAGO_PUBLIC_SCHEME` | protocol of the links, default `https`, locally `http` |
| `TONKAGO_NEWSLETTER_HOURLY_LIMIT` | default of the hourly limit (60); `0` turns sending off |

## Sending a campaign

1. Create an e-mail document, set subject and sender, publish it
   ([e-mail templates](docs/email-templates.md)).
2. In the tab **Empfänger** (recipients), choose document, class and e-mail field, and
   load the preview.
3. Choose **Sofort** (now) or **Zu einem Zeitpunkt** (at a given time) and start.
4. Follow the progress in the tab **Kampagnen** (campaigns), and every single mail in
   the **Warteschlange** (queue).

Content and recipients are fixed when the campaign is created. Later changes to the
document have no effect, and new subscribers are not added. The consent is checked
again before every mail.

| Status | Meaning |
|---|---|
| geplant (scheduled) | starts by itself at the chosen time |
| läuft (running) | the mails go out one after the other |
| pausiert (paused) | by hand, after unscheduling, or after errors |
| abgeschlossen (completed) | no mail is left |
| abgebrochen (cancelled) | open mails are discarded, final |

A mail that was interrupted or has an unclear result is never repeated automatically,
because it may have arrived already. "Erneut senden" (send again) therefore asks for a
confirmation.

## Staying out of the spam folder

The tab **Versand** (sending) controls the pace of all campaigns together:

| Setting | Default | Effect |
|---|---|---|
| Mails per hour | 60 | one mail per minute, never a burst |
| Mails in 24 hours | no limit | stops until there is room again |
| Sending window, weekdays, time zone | always | outside of it the mails wait |
| Errors in a row | 3 | after that the campaign pauses |

Also necessary, but outside of TonkaGo:

- Set up **SPF, DKIM and DMARC** for the sender domain.
- Start slowly with a new sender address, for example 50 mails per hour and 500 per
  day, and increase over weeks.
- Stay below the limits of your mail provider.

With several server instances the pace still applies only once: they share a lock in
the database.

## Events

The bundle reports every status change on the event bus, for example for automations
in the AI studio: `newsletter.confirmed`, `newsletter.unsubscribed`, and
`newsletter.campaign.scheduled`, `.started`, `.paused`, `.resumed`, `.completed`,
`.cancelled`, `.failed`.

Data of the campaign events: `campaign_id`, `site_id`, `document_id`, `status`,
`subject`, `recipients`, `sent`, `failed`, for pauses `reason`, for scheduled campaigns
`scheduled_at`. E-mail addresses are never included.

## Admin API

Under `/admin/plugins/newsletter/api`, with a studio session and a CSRF token. Whoever
opens a campaign must be allowed to see all of its recipient objects.

| Call | Purpose |
|---|---|
| `GET /documents` | e-mail documents |
| `POST /preview` | check the recipients, returns the `fingerprint` |
| `GET /campaigns`, `POST /campaigns` | list, create (`fingerprint`, optional `send_at`) |
| `GET /campaigns/{id}` | campaign with all mails |
| `POST /campaigns/{id}/{action}` | `pause`, `resume`, `schedule` (`send_at`), `unschedule`, `cancel` |
| `POST /campaigns/{id}/deliveries/{delivery}/retry` | send again (`acknowledge_duplicate`) |
| `GET /settings`, `PUT /settings` | sending pace and state of the queue |

## Structure

| File | Content |
|---|---|
| `manifest.go` | bundle, navigation, rights, cron job |
| `campaigns.go` | preview, start, status changes |
| `dispatcher.go` | sending run `newsletter:dispatch`, every 10 seconds |
| `consent.go`, `links.go` | signup, confirmation, unsubscribing (`/b/newsletter/…`) |
| `settings.go` | limits and sending window |
| `store.go`, `store_queue.go`, `migrations/` | database |
| `admin_api.go`, `admin/`, `studio-module.js` | API and user interface |

Every campaign also has an object of the class `newsletter_campaign` in the folder
`/newsletter-campaigns`, with status, subject and counters. Recipients and sender are
only in the tables, which are authoritative.

## Verify delivery locally

1. Configure the primary site domain in an isolated test installation. For the single-server Mailpit override, make sure no named profile file is active.
2. Publish an [email document](docs/email-templates.md) and send a preview to a test address.
3. Use a list with one confirmed test subscriber. Check the campaign schedule, sending window and hourly limit before starting the campaign.
4. Inspect the message in Mailpit, including the rendered links. Compare the campaign counters with the Studio email log.

If the queue does not advance, check whether the campaign is paused and whether the next sending window has opened. A zero hourly limit disables delivery. The recipient preview checks eligibility and consent without sending mail. A Studio document test uses the website profile, which can differ from the campaign profile.

## Tests

```bash
go test ./...                                  # without a database
TEST_DATABASE_URL=postgres://… go test ./...   # with throwaway databases
bash scripts/e2e-newsletter.sh                 # against a local instance with Mailpit
```

The E2E script writes test data (`e2e-*`) into the instance, so use it only locally.
Its variables are listed at the top of the script.

## License

PolyForm Shield 1.0.0, see [LICENSE](LICENSE). The name "TonkaGo" is a trademark, see [TRADEMARK.md](TRADEMARK.md).

## Bundle translations

Run `tonkago translations install` after installing or updating bundles. This adds missing entries and keeps saved edits. In Studio, open **Translations**, select `studio`, then choose **Bundle · newsletter**. Edit a cell, save and reload the affected view. The explicit `--overwrite` option resets existing catalog entries across bundles and Core.

The bundle embeds `translations/studio.json`. Each English key maps to German, French, Italian and Spanish, in that order. Rebuild the application after changing the files. Studio labels follow the user profile language across sites. Site content and access rights are managed independently.

## Website roles

Scoped `newsletters.manage` requires access to the campaign site and the email document. Existing recipient object checks and publication rights still apply. Confirm that the email document belongs to the intended site. Saving shared delivery settings requires an unrestricted management grant.

## Shared Studio controls

The campaign queue uses the Studio campaign selector. Recipient, exclusion and duplicate previews use sortable grids. Preview and settings forms use Studio submit buttons with native browser validation. Sorting a preview leaves the recipient fingerprint, consent checks and send order unchanged.

The [Studio iframe controls](https://github.com/TonkaGo/TonkaGoStudio/blob/main/docs/sdk-ui.md#controls-in-bundle-pages) load from the installed Studio build. Update Studio alongside this bundle to enable them. Older installations keep the HTML controls. No new permission or database migration is required.

## Studio error messages

The bundle ships Studio messages in `translations/studio.json`. Each English
label maps to German, French, Italian and Spanish, in that order. Rebuild the
host and run `tonkago translations install` to add missing entries. Existing
Studio edits survive this command. Edit the bundle’s entries in Studio under
Translations. Keep any named placeholders unchanged. The signed-in user’s
language determines the message language. Technical diagnostics and external
service responses can retain their original language.

## Error handling

Studio delivery history hides raw mail server errors, including previously stored failures. A delivery with unknown status may already have reached its recipient. Check the mail log before retrying. Validation and conflict responses expose only catalog messages.

## Integration

[Lifecycle events and payloads](docs/events.md)

## Database ownership

Migration 930000 installs the campaign class and delivery tables before
the schedule and consent migrations. Core beta.3 requires this version
for new installations. Existing tables and IDs are retained. Run the bundle
migration explicitly when automatic migrations are disabled. Keep the
email content in Email documents and audience records in CMS objects.
Use the campaign object for inspection. Editing its counters cannot trigger a
send. The delivery queue, consent history and tokens require transactional
storage. Removing a bundle does not delete that history.

## SMTP selection and permissions

With Core beta.4 configure named transports and grant the relevant
`smtp.send.<name>` permission plus `newsletters.manage` on the website.
Select a published Email document in the recipients view. When at least two
profiles are available, choose a profile or inherit the newsletter default.
Administrators can save a default for this website. Select **Use website
setting** and save to clear it. Confirmation emails use the newsletter
preference and otherwise the website setting.

Preview and confirm after changing a profile. Each campaign stores the
resolved name. Scheduled sends and retries use that name and recheck the
creator's current permissions. Missing permissions, an inactive account,
a missing document or a revoked profile prevent delivery. Review the queue
and restore permissions before retrying. Finish legacy campaigns before
enabling named transports. They have no pinned name. The regular Studio
document test send uses the website profile.

## Recipient preview language

The recipient picker, consent summary and campaign status labels use
the Studio profile language. Edit the bundle entries in Studio translations
to change their wording. Reload the page after changing a translation.
A preview checks the selected website and never sends mail.
