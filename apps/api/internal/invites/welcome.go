package invites

import (
	"bytes"
	htmltemplate "html/template"
	texttemplate "text/template"

	"medi/internal/digest"
)

const welcomeSubject = "You're invited to Medi"

type welcomeData struct{ Email, URL string }

var welcomeText = texttemplate.Must(texttemplate.New("welcome").Parse(`You're invited to Medi

Medi is a private site for mountain weather and avalanche forecasts.

Sign in with Google, using this address: {{.Email}}
{{.URL}}

To get started, search for a place and press "Save this area". Once you have a saved area, Medi emails you its forecast each morning.

If you weren't expecting this, you can ignore it. Medi won't email you unless you sign in and save an area.
`))

// Colours and type are the digest's (internal/digest/template.go), which follow design.md.
var welcomeHTML = htmltemplate.Must(htmltemplate.New("welcome").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>You're invited to Medi</title>
</head>
<body style="margin:0;padding:0;background:#FFFFFF;color:#0A0A0A;font-family:'Sofia Sans',system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;font-size:16px;line-height:1.5">
<div style="max-width:600px;margin:0 auto;padding:16px">
<h1 style="margin:0;font-size:24px;font-weight:750;line-height:1.25">You're invited to Medi</h1>
<p style="margin:16px 0 0">Medi is a private site for mountain weather and avalanche forecasts.</p>
<p style="margin:16px 0 0;overflow-wrap:anywhere">Sign in with Google, using this address: <strong>{{.Email}}</strong></p>
<p style="margin:24px 0"><a href="{{.URL}}" style="display:inline-block;padding:12px 20px;border-radius:6px;background:#1747B5;color:#FFFFFF;font-weight:700;text-decoration:none">Open Medi</a></p>
<p style="margin:16px 0 0">To get started, search for a place and press <strong>Save this area</strong>. Once you have a saved area, Medi emails you its forecast each morning.</p>
<p style="margin:24px 0 0;border-top:1px solid #D5D6DA;padding-top:16px;font-size:14px;color:#55575C">If you weren't expecting this, you can ignore it. Medi won't email you unless you sign in and save an area.</p>
</div>
</body>
</html>
`))

func welcomeMessage(email, url string) (digest.Message, error) {
	var text, html bytes.Buffer
	data := welcomeData{Email: email, URL: url}
	if err := welcomeText.Execute(&text, data); err != nil {
		return digest.Message{}, err
	}
	if err := welcomeHTML.Execute(&html, data); err != nil {
		return digest.Message{}, err
	}
	return digest.Message{To: email, Subject: welcomeSubject, Body: text.String(), HTML: html.String()}, nil
}
