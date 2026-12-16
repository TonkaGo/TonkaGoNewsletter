# Newsletter-E-Mail-Templates

Ein Newsletter ist ein E-Mail-Dokument mit einer Vorlage unter
`site/emails/<name>.html`. Die Vorlage bestimmt das Aussehen, der Inhalt
kommt aus den Editables des Dokuments. Dieses Dokument zeigt den Aufbau an
einem Beispiel, erklärt alle Platzhalter und die Regeln, die der Versand
prüft.

## Aufbau in einem Satz

Das Dokument liefert die Editables (z. B. Text, Bild, Button), die Vorlage
ordnet sie an, und der Versand setzt pro Empfänger die Platzhalter ein.

## Die Vorlage (Beispiel)

Die Datei liegt unter `templates/site/emails/newsletter-monatlich.html`.
Sie ist ein vollständiges HTML-Dokument mit Go-Template-Syntax und darf die
Inky-Tags (`<container>`, `<row>`, `<columns>`) verwenden; sie werden vor
dem Versand in HTML umgewandelt.

```html
<!doctype html>
<html lang="de">
<head>
  <meta charset="utf-8">
  <title>{{ .Subject }}</title>
</head>
<body style="margin:0;background:#f4f4f5;font-family:Arial,sans-serif;">
  <container>
    <row>
      <columns>
        <h1 style="font-size:22px;">{{ .SiteName }}</h1>
        <p>Hallo {{ with .Data.Object.vorname }}{{ . }}{{ else }}liebe Leserin, lieber Leser{{ end }},</p>
        {{ .Doc.Editable.Wysiwyg "inhalt" (dict "placeholder" "Newsletter-Text …") }}
        {{ .Doc.Editable.Image "titelbild" (dict "thumbnail" "teaser") }}
        <p><a href="https://www.beispiel.ch/aktionen">Zu den Aktionen</a></p>
      </columns>
    </row>
    <row>
      <columns>
        <p style="font-size:12px;color:#666;">
          Sie erhalten diese E-Mail, weil Sie sich angemeldet haben.
          <a href="{{ .Data.UnsubscribeURL }}">Newsletter abbestellen</a>
        </p>
      </columns>
    </row>
  </container>
</body>
</html>
```

## Platzhalter

| Platzhalter | Bedeutung |
|---|---|
| `{{ .Subject }}` | Betreff des E-Mail-Dokuments |
| `{{ .SiteName }}` | Name der Website (Einstellung `site_name`) |
| `{{ .Data.Email }}` | Empfängeradresse |
| `{{ .Data.Object.<feld> }}` | Felder des Empfängerobjekts, z. B. `vorname`. Der Feldname ist der Schlüssel der Empfänger-Klasse. Fehlt das Feld, bleibt die Ausgabe leer. |
| `{{ .Data.UnsubscribeURL }}` | Abmeldelink dieses Empfängers. Pflicht, siehe Regeln. |
| `{{ .Doc.Editable.Wysiwyg "name" }}` | Formatierter Text aus dem Dokument (Editable `name`) |
| `{{ .Doc.Editable.Image "name" (dict "thumbnail" "teaser") }}` | Bild aus dem Dokument mit Vorschaubild `teaser` |
| `{{ .Doc.Editable.Link "name" }}` | Link-Feld (Ziel wird beim Speichern als absolute URL gesetzt) |

Die Editable-Namen (`inhalt`, `titelbild`) legst du in der Vorlage fest. Sie
erscheinen im Studio als Felder des E-Mail-Dokuments.

## Regeln, die der Versand prüft

- **Genau ein Abmeldelink** mit `{{ .Data.UnsubscribeURL }}`. Ohne ihn wird
  der Versand abgelehnt, weil Abmeldungen sonst nicht funktionieren.
- **Absolute Links.** Relative Adressen wie `/aktionen` funktionieren in
  E-Mails nicht. Links im Editor-Feld werden automatisch absolut gesetzt;
  feste Links im Template schreibst du als `https://…`.
- **Keine Skripte.** `<script>`, Event-Attribute und `javascript:`-Links
  werden nicht ausgeliefert.
- **Jeder Empfänger bekommt sein eigenes HTML**, daher die Platzhalter
  pro Empfänger. Die Vorschau im Studio zeigt die Ausgabe für einen
  Beispiel-Empfänger.

## Vorgehen

1. Vorlage als Datei unter `templates/site/emails/` anlegen (Name
   frei wählbar, Endung `.html`).
2. Im Studio ein E-Mail-Dokument anlegen und diese Vorlage wählen.
3. Editables füllen, Betreff setzen.
4. Vorschau öffnen und den Abmeldelink prüfen.
5. Test an ein Postfach senden (z. B. Mailpit in der Entwicklung) und
   Darstellung in mehreren Clients ansehen.
6. Kampagne im Newsletter-Arbeitsbereich starten. Der Versand gleicht
   die Vorschau mit dem Startzeitpunkt ab.

## Eigene Felder im Empfänger

`.Data.Object.<feld>` greift auf die Felder der Empfänger-Klasse zu. Neue
Felder legst du im Studio in der Klasse an, dann stehen sie im Template
zur Verfügung. Namen wie `vorname` müssen mit dem Klassenfeld
übereinstimmen.
