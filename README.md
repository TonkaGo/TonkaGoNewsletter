# TonkaGoNewsletter

Newsletter für TonkaGo: Anmeldung mit Double-Opt-in, Empfängerauswahl,
geplante Kampagnen und ein gedrosselter Versand, der Spam-Listen vermeidet.

Das Bundle wird als Go-Modul in das Projekt-Binary eingebaut. Der Core
verschickt nur einzelne Mails, alles rund um Newsletter liegt hier.

## Funktionen

- **Anmeldung:** Der Brick `newsletter-signup` enthält Formular und Logik.
  Wer sich anmeldet, bestätigt über einen Link, erst danach gilt die
  Einwilligung. Eigene Formulare nutzen `c.Newsletter.Subscribe`.
- **Empfänger:** Objekte einer Klasse mit E-Mail-Feld, bei Bedarf gefiltert.
  Die Vorschau zeigt Empfänger, Dubletten und Ausgeschlossene. Ohne bestätigte
  Einwilligung bekommt niemand eine Mail.
- **Kampagnen:** sofort starten oder auf einen Zeitpunkt planen, pausieren,
  fortsetzen, neu planen, Planung aufheben, abbrechen.
- **Versand:** einzeln und in gleichmässigem Abstand, mit Stundenlimit,
  Tageslimit, Versandfenster und Pause bei Fehlern.
- **Abmeldung:** Link in jeder Mail und Abmeldeknopf der Mailprogramme
  (List-Unsubscribe, One-Click nach RFC 8058).

## Installation

```go
import newsletter "github.com/TonkaGo/TonkaGoNewsletter"

tonkago.Run(os.Args[1:], os.Stdout,
	tonkago.WithBundle(newsletter.Bundle()),
)
```

Lokal neben dem Projekt in `go.mod`:
`replace github.com/TonkaGo/TonkaGoNewsletter => ../TonkaGoNewsletter`

Die Migrationen laufen beim Start. Danach steht **Newsletter** im Studio unter
**Kommunikation**. Nötig ist das Recht „Newsletter verwalten“
(`newsletters.manage`).

| Voraussetzung | Warum |
|---|---|
| `TONKAGO_SMTP_*` | Versand |
| Hauptdomain der Website | steht in Bestätigungs- und Abmeldelinks |
| `TONKAGO_PUBLIC_SCHEME` | Protokoll der Links, Standard `https`, lokal `http` |
| `TONKAGO_NEWSLETTER_HOURLY_LIMIT` | Standard für das Stundenlimit (60); `0` schaltet den Versand ab |

## Eine Kampagne verschicken

1. E-Mail-Dokument anlegen, Betreff und Absender setzen, veröffentlichen
   ([E-Mail-Templates](docs/email-templates.md)).
2. Im Tab **Empfänger** Dokument, Klasse und E-Mail-Feld wählen, Vorschau laden.
3. **Sofort** oder **Zu einem Zeitpunkt** wählen und starten.
4. Im Tab **Kampagnen** den Fortschritt verfolgen, in der **Warteschlange**
   jede einzelne Mail.

Inhalt und Empfänger werden beim Anlegen festgehalten. Spätere Änderungen am
Dokument wirken nicht mehr, neue Abonnenten kommen nicht dazu. Die Einwilligung
wird vor jeder Mail noch einmal geprüft.

| Status | Bedeutung |
|---|---|
| geplant | startet zum gewählten Zeitpunkt von selbst |
| läuft | die Mails gehen nacheinander hinaus |
| pausiert | von Hand, nach aufgehobener Planung oder nach Fehlern |
| abgeschlossen | keine Mail mehr offen |
| abgebrochen | offene Mails verworfen, endgültig |

Eine unterbrochene oder unklare Mail wird nie von selbst wiederholt, sie könnte
schon angekommen sein. „Erneut senden“ verlangt deshalb eine Bestätigung.

## Nicht im Spam landen

Der Tab **Versand** steuert das Tempo für alle Kampagnen zusammen:

| Einstellung | Standard | Wirkung |
|---|---|---|
| Mails pro Stunde | 60 | eine Mail pro Minute, nie ein Stoss |
| Mails in 24 Stunden | kein Limit | hält an, bis wieder Platz ist |
| Versandfenster, Wochentage, Zeitzone | immer | ausserhalb warten die Mails |
| Fehler in Folge | 3 | danach pausiert die Kampagne |

Ausserdem nötig, aber ausserhalb von TonkaGo:

- **SPF, DKIM und DMARC** für die Absenderdomain einrichten.
- Mit einer neuen Absenderadresse langsam beginnen, zum Beispiel 50 Mails pro
  Stunde und 500 pro Tag, und über Wochen steigern.
- Unter den Limits des Mailanbieters bleiben.

Das Tempo gilt auch bei mehreren Server-Instanzen nur einmal, sie teilen sich
die Sperre in der Datenbank.

## Ereignisse

Das Bundle meldet jeden Statuswechsel auf dem Event-Bus, zum Beispiel für
Automationen im KI-Studio: `newsletter.confirmed`, `newsletter.unsubscribed`
und `newsletter.campaign.scheduled`, `.started`, `.paused`, `.resumed`,
`.completed`, `.cancelled`, `.failed`.

Daten der Kampagnen-Events: `campaign_id`, `site_id`, `document_id`, `status`,
`subject`, `recipients`, `sent`, `failed`, bei Pausen `reason`, bei geplanten
`scheduled_at`. E-Mail-Adressen sind nie enthalten.

## Admin-API

Unter `/admin/plugins/newsletter/api`, mit Studio-Session und CSRF-Token. Wer
eine Kampagne öffnet, muss alle ihre Empfängerobjekte sehen dürfen.

| Aufruf | Zweck |
|---|---|
| `GET /documents` | E-Mail-Dokumente |
| `POST /preview` | Empfänger prüfen, liefert den `fingerprint` |
| `GET /campaigns`, `POST /campaigns` | auflisten, anlegen (`fingerprint`, optional `send_at`) |
| `GET /campaigns/{id}` | Kampagne mit allen Mails |
| `POST /campaigns/{id}/{action}` | `pause`, `resume`, `schedule` (`send_at`), `unschedule`, `cancel` |
| `POST /campaigns/{id}/deliveries/{delivery}/retry` | erneut senden (`acknowledge_duplicate`) |
| `GET /settings`, `PUT /settings` | Versandtempo und Zustand der Warteschlange |

## Aufbau

| Datei | Inhalt |
|---|---|
| `manifest.go` | Bundle, Navigation, Rechte, Cron-Job |
| `campaigns.go` | Vorschau, Start, Statuswechsel |
| `dispatcher.go` | Versandlauf `newsletter:dispatch`, alle 10 Sekunden |
| `consent.go`, `links.go` | Anmeldung, Bestätigung, Abmeldung (`/b/newsletter/…`) |
| `settings.go` | Limits und Versandfenster |
| `store.go`, `store_queue.go`, `migrations/` | Datenbank |
| `admin_api.go`, `admin/`, `studio-module.js` | API und Oberfläche |

Jede Kampagne hat zusätzlich ein Objekt der Klasse `newsletter_campaign` im
Ordner `/newsletter-campaigns` mit Status, Betreff und Zählern. Empfänger und
Absender stehen nur in den Tabellen, sie sind massgebend.

## Tests

```bash
go test ./...                                  # ohne Datenbank
TEST_DATABASE_URL=postgres://… go test ./...   # mit Wegwerf-Datenbanken
bash scripts/e2e-newsletter.sh                 # gegen eine lokale Instanz mit Mailpit
```

Das E2E-Skript schreibt Testdaten (`e2e-*`) in die Instanz, also nur lokal
verwenden. Variablen stehen am Anfang des Skripts.

## Lizenz

PolyForm Shield 1.0.0 – siehe [LICENSE](LICENSE). Der Name "TonkaGo" ist Marke, siehe [TRADEMARK.md](TRADEMARK.md).
