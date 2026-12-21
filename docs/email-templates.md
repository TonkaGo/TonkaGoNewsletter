# Newsletter e-mail templates

A newsletter is an e-mail document with a template under
`site/emails/<name>.html`. The template decides how it looks, the content
comes from the editables of the document. This page shows the structure with
an example and explains all placeholders and the rules that sending checks.

## The structure in one sentence

The document provides the editables (for example text and links), the
template arranges them, and sending fills in the placeholders for every
recipient.

## The template (example)

The file is `templates/site/emails/newsletter-monthly.html`. It is a
complete HTML document with Go template syntax and may use the Inky tags
(`<container>`, `<row>`, `<columns>`); they are converted to HTML before
sending.

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>{{ .Subject }}</title>
</head>
<body style="margin:0;background:#f4f4f5;font-family:Arial,sans-serif;">
  <container>
    <row>
      <columns>
        <img src="https://www.example.com/static/newsletter-header.jpg" alt="" width="600">
        <h1 style="font-size:22px;">{{ .SiteName }}</h1>
        <p>Hello {{ with .Data.Object.first_name }}{{ . }}{{ else }}dear reader{{ end }},</p>
        {{ .Doc.Editable.Wysiwyg "content" (dict "placeholder" "Newsletter text …") }}
        <p><a href="https://www.example.com/offers">See the offers</a></p>
      </columns>
    </row>
    <row>
      <columns>
        <p style="font-size:12px;color:#666;">
          You receive this e-mail because you signed up for it.
          <a href="{{ .Data.UnsubscribeURL }}">Unsubscribe</a>
        </p>
      </columns>
    </row>
  </container>
</body>
</html>
```

## Placeholders

| Placeholder | Meaning |
|---|---|
| `{{ .Subject }}` | Subject of the e-mail document |
| `{{ .SiteName }}` | Name of the site (setting `site_name`) |
| `{{ .Data.Email }}` | Address of the recipient |
| `{{ .Data.Object.<field> }}` | Fields of the recipient object, for example `first_name`. The field name is the key in the recipient class. If the field is missing, the output stays empty. |
| `{{ .Data.UnsubscribeURL }}` | Unsubscribe link of this recipient. Required, see the rules. |
| `{{ .Doc.Editable.Wysiwyg "name" }}` | Formatted text from the document (editable `name`) |
| `{{ .Doc.Editable.Link "name" }}` | Link field. Enter the target as `https://…`, see the rules. |
| `{{ .Doc.Editable.Image "name" }}` | Image from the document. It outputs the relative address of the asset, which sending rejects, see the rules. |

You choose the names of the editables (`content`) in the template. They
appear in the studio as fields of the e-mail document.

## Rules that sending checks

- **Exactly one unsubscribe link** with `{{ .Data.UnsubscribeURL }}`.
  Without it the campaign is refused, because unsubscribing would not work.
- **Absolute addresses.** Every `<a href>` and `<img src>` needs an address
  with `https://` or `http://`; links may also be `mailto:`, `tel:` or
  `#anchor`. Relative addresses such as `/offers`, links to internal
  documents and images from the assets are not converted: sending stops with
  an error. This also applies to links in the text of the editor. Put images
  into the template with their full address.
- **No scripts.** `<script>`, event attributes and `javascript:` links are
  removed from the text of the editor. Do not write any into the template
  either: it is sent as it is.
- **Every recipient gets their own HTML**, which is why the placeholders
  exist. The preview in the studio and the test mail have no recipient:
  everything under `.Data` is empty there, including the unsubscribe link.

## Steps

1. Create the template as a file under `templates/site/emails/` (any name,
   ending in `.html`).
2. Create an e-mail document in the studio and choose this template.
3. Fill in the editables, set the subject.
4. Open the preview and check the layout.
5. Send a test to a mailbox (for example Mailpit during development) and
   look at the result in several mail clients.
6. Publish the document and start the campaign in the newsletter workspace.
   The unsubscribe link is checked for every recipient at this point. If the
   recipients have changed since the preview, the start is refused and the
   preview has to be loaded again.

## Your own recipient fields

`.Data.Object.<field>` reads the fields of the recipient class. Add new
fields to the class in the studio, and they are available in the template.
Names such as `first_name` must match the field in the class.
