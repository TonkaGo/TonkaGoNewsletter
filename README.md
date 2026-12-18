# TonkaGoNewsletter

Newsletter-Bundle für TonkaGo — eigenständiges Git-Repo wie TonkaGoShop.
Das Bundle wird als kompiliertes Go-Modul in das Projekt-Binary (Skeleton,
`cmd/tonkago`) eingebaut und über `tonkago.WithBundle(...)` registriert
(kompiliertes Bundle, kein dynamisches Laden).

## Dokumentation

- [E-Mail-Templates](docs/email-templates.md): Aufbau einer Newsletter-Vorlage
  mit Beispiel, Platzhaltern und den Regeln des Versands (Abmeldelink,
  absolute Links).

## Stand

- **Studio:** Ein Newsletter-Arbeitsbereich enthält die Untertabs
  Übersicht, Empfänger, Kampagnen und Warteschlange. Das Bundle liefert
  das native Studio-Modul; die bestehenden Statusseiten bleiben im Iframe
  und über ihre bisherigen Routen erreichbar. Die Untertabs nutzen dieselbe
  Symbolnavigation wie Dokumente, mit Text beim aktiven Tab. Falls das Modul nicht lädt,
  bleibt die bisherige Iframe-Navigation verfügbar. Ein eigener
  Sidebar-Button öffnet den Newsletter direkt, auch beim Iframe-Rückfall.
- **Signup-Brick** (`bricks/newsletter-signup`): Das Formular
  (E-Mail + Einwilligung) wird im Bundle-Binary mitgeliefert und
  verarbeitet sein Formular selbst über einen Brick-Controller
  (`brick_controller.go`, `bundle.BrickControllerProvider`): CSRF,
  Rate-Limit und Body-Limits übernimmt der Core, der Controller prüft
  E-Mail und Einwilligung und startet die Double-Opt-in-Anmeldung mit
  der in den Brick-Einstellungen gewählten Bestätigungs-E-Mail
  (veröffentlichtes E-Mail-Dokument derselben Site). Ein Seiten-
  Formular-Controller ist nicht nötig; mehrere Signup-Bricks auf einer
  Seite melden Fehler und Erfolg nur im abgeschickten Brick. Ein
  Projekt-Ordner `bricks/newsletter-signup` überschreibt das Template.
- **Manifest** (`manifest.go`): Navigation im Studio unter
  `/admin/plugins/newsletter`, Route- und Klassenangaben.
- **Admin-Handler** (`admin_handler.go`): Arbeitsbereich unter
  `/admin/plugins/newsletter` mit vier funktionsfähigen Iframe-Seiten:
  Übersicht (Ablauf und Voraussetzungen), Empfänger (Klassen-/Feldauswahl
  mit Vorschau inklusive Dubletten- und Einwilligungsbericht, Kampagnenstart
  an den Vorschau-Fingerabdruck gebunden), Kampagnen (Liste je E-Mail-
  Dokument mit Pause/Fortsetzen) und Warteschlange (Versandhistorie je
  Kampagne, Retry nur mit bestätigtem Duplikatrisiko). Die Seiten rufen
  die Core-Admin-API same-origin auf (`admin/static/admin.js`, CSRF aus
  `/auth/me`).
- **Klassen** (werden mit `scripts/e2e-newsletter.sh` bzw. im
  Studio angelegt): Empfänger-/Einwilligungsklassen für
  projektspezifische Felddefinitionen.

## Roadmap (Übergabe)

Die Newsletter-Mechanik liegt derzeit im Core (Consent-Service mit
Double-Opt-in, Empfängerauswahl, Kampagnenservice, Warteschlange mit
eingefrorenen Snapshots + Drosselung, Admin-API). Das Bundle übernimmt sie
schrittweise, sobald das Bundle-SDK im Core die dafür nötigen
Erweiterungspunkte liefert (Host-Injection für Datenbank/Mail-Dienste,
Worker-Lebenszyklus, eigene Migrationen, öffentliche Routen für
Bestätigung/Abmeldung):

1. Kampagnenverwaltung + Empfängerauswahl in den Admin-Handler des Bundles
   verschieben (Rechte: `newsletters.manage`, Dokument-/Klassen-/Objektzugriff).
2. Versand-Worker (Dispatcher, ENV-Drosselung Standard 60/h, Pause bei
   SMTP-Fehlern, expliziter Retry mit Duplikatwarnung) in den
   Bundle-Lebenszyklus.
3. Öffentliche Bestätigungs-/Abmeldungs-Routen in das Bundle.
4. Core behält danach die generische Infrastruktur: SMTP-Sender, E-Mail-
   Dokumente, Mail-Log, Einwilligungs-Speicher.

Tests ausschließlich mit isoliertem PostgreSQL und Mailpit (synthetische
Daten), wie im Skeleton-Workflow.

## Lokale Tests

`scripts/e2e-newsletter.sh` läuft gegen eine lokale Instanz mit Mailpit
(docker-compose.mailpit.yml) und legt synthetische Testdaten an
(`e2e-*`-Präfix; die Einwilligungen werden für den lokalen Lauf direkt
in der Testdatenbank bestätigt, Produktionsdaten bleiben unberührt):

```bash
TONKAGO_E2E_USER=e2e-admin2 TONKAGO_E2E_PASS=... \\
  bash scripts/e2e-newsletter.sh
```

Der Lauf prüft: Anmeldung, Klasse mit E-Mail-Feld, Empfängerobjekte mit
bestätigten Einwilligungen, E-Mail-Dokument, Vorschau (Dubletten- und
Ausschluss-Report), Start mit veraltetem Fingerabdruck (409), Start und
sofortiges Pausieren, Fortsetzen, Versand durch den Dispatcher über
Mailpit inklusive Abmelde-Link im gerenderten Mail und den Endstatus
`completed`. Der Dispatcher läuft im Core-Binary und hängt ab von
`TONKAGO_NEWSLETTER_HOURLY_LIMIT` (Standard 60/h; 0 = aus).

## Umbau auf versionierte Bundles (nach der Beta, wenn die Repos öffentlich sind)

Voraussetzung: TonkaGoNewsletter und TonkaGoShop sind öffentlich und
getaggt (v0.1.0 existiert bereits).

1. Im Skeleton die zwei Bundle-`replace`-Zeilen entfernen:
   `replace github.com/TonkaGo/TonkaGoNewsletter => ../TonkaGoNewsletter`
   `replace github.com/TonkaGo/TonkaGoShop => ../TonkaGoShop`
2. Versionen pinnen und auflösen:
   `go get github.com/TonkaGo/TonkaGoNewsletter@v0.1.0 github.com/TonkaGo/TonkaGoShop@v0.1.0`
   `go mod tidy`
3. Bauen: `go build -o /var/www/tonkago/bin/tonkago ./cmd/tonkago`
4. Update-Ablauf danach:
   `go get -u github.com/TonkaGo/TonkaGoNewsletter && go mod tidy`
   (der Core bleibt vorerst über `replace ../tonkago` lokal verbunden;
   für Releases analog taggen.)

## Verwendung (Skeleton)

```go
import newsletter "github.com/TonkaGo/TonkaGoNewsletter"

tonkago.Run(os.Args[1:], os.Stdout,
    tonkago.WithBundle(newsletter.Bundle()),
)
```

`go.mod` des Projekts: `replace github.com/TonkaGo/TonkaGoNewsletter => ../TonkaGoNewsletter`
(lokal; für Releases ersetzt durch die Version).

## Lizenz

PolyForm Shield 1.0.0 – siehe [LICENSE](LICENSE). Der Name "TonkaGo" ist Marke, siehe [TRADEMARK.md](TRADEMARK.md).
