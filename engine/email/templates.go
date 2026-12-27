package email

import (
	"bytes"
	htmltmpl "html/template"
	"strings"
	texttmpl "text/template"
)

type DetailRow struct {
	Label string
	Value string
}

type TemplateData struct {
	OrgName     string
	Preheader   string
	Title       string
	Summary     string
	Details     []DetailRow
	ActionLabel string
	ActionURL   string
	FooterNote  string
}

var parsedHTML = htmltmpl.Must(htmltmpl.New("mail_html").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{{.Title}}</title>
</head>
<body style="margin:0;padding:0;background-color:#f4f4f5;color:#09090b;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;">
  {{if .Preheader}}<div style="display:none;max-height:0;overflow:hidden;opacity:0;">{{.Preheader}}</div>{{end}}
  <table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="background-color:#f4f4f5;padding:32px 16px;">
    <tr>
      <td align="center">
        <table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="max-width:560px;background-color:#ffffff;border:1px solid #e4e4e7;border-radius:10px;overflow:hidden;">
          <tr>
            <td style="padding:20px 24px;border-bottom:1px solid #e4e4e7;">
              <span style="font-size:14px;font-weight:700;letter-spacing:-0.01em;color:#09090b;">lightr</span>{{if .OrgName}}<span style="font-size:13px;color:#71717a;"> &nbsp;/&nbsp; {{.OrgName}}</span>{{end}}
            </td>
          </tr>
          <tr>
            <td style="padding:24px;">
              <h1 style="margin:0 0 10px 0;font-size:18px;line-height:1.35;font-weight:600;color:#09090b;">{{.Title}}</h1>
              {{if .Summary}}<p style="margin:0 0 18px 0;font-size:14px;line-height:1.55;color:#3f3f46;">{{.Summary}}</p>{{end}}
              {{if .Details}}
              <table role="presentation" width="100%" cellspacing="0" cellpadding="0" border="0" style="margin:0 0 20px 0;border:1px solid #e4e4e7;border-radius:6px;background-color:#fafafa;">
                {{range .Details}}
                <tr>
                  <td style="padding:9px 12px;border-bottom:1px solid #e4e4e7;font-size:12px;color:#71717a;width:36%;vertical-align:top;">{{.Label}}</td>
                  <td style="padding:9px 12px;border-bottom:1px solid #e4e4e7;font-size:12px;color:#09090b;font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;word-break:break-word;">{{.Value}}</td>
                </tr>
                {{end}}
              </table>
              {{end}}
              {{if and .ActionLabel .ActionURL}}
              <table role="presentation" cellspacing="0" cellpadding="0" border="0" style="margin:0 0 18px 0;">
                <tr>
                  <td style="border-radius:6px;background-color:#09090b;">
                    <a href="{{.ActionURL}}" target="_blank" rel="noopener noreferrer" style="display:inline-block;padding:10px 18px;font-size:13px;font-weight:600;color:#fafafa;text-decoration:none;border-radius:6px;">{{.ActionLabel}}</a>
                  </td>
                </tr>
              </table>
              <p style="margin:0;font-size:12px;line-height:1.5;color:#71717a;">If the button does not work, copy this link into your browser:<br><span style="font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;word-break:break-all;color:#3f3f46;">{{.ActionURL}}</span></p>
              {{end}}
            </td>
          </tr>
          <tr>
            <td style="padding:14px 24px;background-color:#fafafa;border-top:1px solid #e4e4e7;">
              <p style="margin:0;font-size:11px;line-height:1.5;color:#71717a;">{{if .FooterNote}}{{.FooterNote}}{{else}}This automated notification was sent by your lightr control plane. If you did not expect this message, review your security settings or ignore it.{{end}}</p>
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`))

var parsedText = texttmpl.Must(texttmpl.New("mail_text").Parse(`lightr{{if .OrgName}} / {{.OrgName}}{{end}}

{{.Title}}
{{if .Summary}}
{{.Summary}}
{{end}}{{if .Details}}
{{range .Details}}{{.Label}}: {{.Value}}
{{end}}{{end}}{{if and .ActionLabel .ActionURL}}
{{.ActionLabel}}: {{.ActionURL}}
{{end}}
---
{{if .FooterNote}}{{.FooterNote}}{{else}}This automated notification was sent by your lightr control plane. If you did not expect this message, review your security settings or ignore it.{{end}}
`))

func safeHTTPURL(raw string) string {
	u := strings.TrimSpace(raw)
	low := strings.ToLower(u)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
		return u
	}
	return ""
}

func Render(data TemplateData) (string, string, error) {
	data.ActionURL = safeHTTPURL(data.ActionURL)
	var hb, tb bytes.Buffer
	if err := parsedHTML.Execute(&hb, data); err != nil {
		return "", "", err
	}
	if err := parsedText.Execute(&tb, data); err != nil {
		return "", "", err
	}
	return hb.String(), tb.String(), nil
}
