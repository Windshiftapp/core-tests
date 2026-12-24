//go:build test

package email

import (
	"strings"
	"testing"

	"windshift/internal/sanitize"
)

func TestEmailBodyMarkdownSelectsAlternative(t *testing.T) {
	tests := []struct {
		name, plain, html, want string
	}{
		{"plain only", "First paragraph.\n\nSecond paragraph.", "", "First paragraph.\n\nSecond paragraph."},
		{"plain line breaks", "First line\r\nSecond line\r\n\r\nNext paragraph", "", "First line  \nSecond line\n\nNext paragraph"},
		{"HTML only", "", "<p>Hello <strong>team</strong>.</p><p>Please investigate.</p>", "Hello **team**.\n\nPlease investigate."},
		{"prefer HTML", "Hello team.", "<p>Hello <strong>team</strong>.</p>", "Hello **team**."},
		{"image-only HTML", "The printer is offline.", `<img src="https://example.com/pixel" alt="tracking">`, "The printer is offline."},
		{"empty HTML", "Use this text.", "<p>&nbsp; </p>", "Use this text."},
		{"non-content HTML", "Use this text.", "<script>malicious</script><style>body { color: red; }</style>", "Use this text."},
		{"short HTML reply", "Thanks for investigating.", "<p>Thanks</p>", "Thanks"},
		{"incomplete HTML", strings.Repeat("a", 200), "<p>" + strings.Repeat("b", 20) + "</p>", strings.Repeat("a", 200)},
		{"below minimum plain length", strings.Repeat("a", 99), "<p>short</p>", "short"},
		{"at minimum plain length", strings.Repeat("a", 100), "<p>short</p>", strings.Repeat("a", 100)},
		{"below ratio boundary", strings.Repeat("a", 200), "<p>" + strings.Repeat("b", 49) + "</p>", strings.Repeat("a", 200)},
		{"at ratio boundary", strings.Repeat("a", 200), "<p>" + strings.Repeat("b", 50) + "</p>", strings.Repeat("b", 50)},
		{"count Unicode characters not bytes", strings.Repeat("界", 99), "<p>短い</p>", "短い"},
		{"normalize whitespace", strings.Repeat(" ", 200) + "short text", "<p>HTML</p>", "HTML"},
		{"decode entities for comparison", strings.Repeat("a", 100), "<p>" + strings.Repeat("&amp;", 24) + "</p>", strings.Repeat("a", 100)},
		{"ignore link URL length", strings.Repeat("a", 200), `<p><a href="https://example.com/` + strings.Repeat("a", 200) + `">short</a></p>`, strings.Repeat("a", 200)},
		{"compare before signature removal", "Actual message.\n\nBest regards,\n" + strings.Repeat("a", 200), "<p>Actual <strong>message</strong>.</p>", "Actual message."},
		{"malformed HTML", "", "<p>Broken <strong>but readable", "Broken **but readable**"},
		{"HTML conversion size limit", "Text fallback.", strings.Repeat("x", maxEmailHTMLBytes+1), "Text fallback."},
		{"no text", "", "", ""},
		{"HTML with only images and no text alternative", "", `<img src="cid:logo">`, ""},
		{"HTML with only whitespace and no text alternative", "", `<p>&nbsp; </p>`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := ParsedEmail{PlainBody: tt.plain, HTMLBody: tt.html}
			if got := message.bodyMarkdown(false); got != tt.want {
				t.Fatalf("bodyMarkdown = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEmailBodyMarkdownConvertsSupportedFormatting(t *testing.T) {
	tests := []struct {
		name, html, want string
	}{
		{"lists and emphasis", `<p><strong>Important</strong> and <em>urgent</em></p><ul><li>First</li><li>Second</li></ul>`, "**Important** and *urgent*\n\n- First\n- Second"},
		{"ordered list", `<ol start="3"><li>Restart</li><li>Verify</li></ol>`, "3. Restart\n4. Verify"},
		{"safe link", `<p>See <a href="https://example.com/help">the guide</a>.</p>`, "See [the guide](https://example.com/help)."},
		{"blockquote on new request", `<p>Reported error:</p><blockquote><p>Access denied</p></blockquote>`, "Reported error:\n\n> Access denied"},
		{"line breaks", `<p>Line one<br>Line two</p>`, "Line one  \nLine two"},
		{"layout table", `<table role="presentation"><tr><td>Hello</td></tr><tr><td><strong>Team</strong></td></tr></table>`, "Hello\n\n**Team**"},
		{"explicit layout table with headers", `<table role="presentation"><tr><th>Hello</th></tr><tr><td>Team</td></tr></table>`, "Hello\n\nTeam"},
		{"headerless layout table", `<table><tr><td>Hello</td></tr><tr><td>Team</td></tr></table>`, "Hello\n\nTeam"},
		{"data table", `<table><tr><th>Device</th><th>Status</th></tr><tr><td>Printer</td><td>Offline</td></tr></table>`, "| Device  | Status  |\n|---------|---------|\n| Printer | Offline |"},
		{"data table inside layout wrapper", `<table><tr><td><table><tr><th>Device</th><th>Status</th></tr><tr><td>Printer</td><td>Offline</td></tr></table></td></tr></table>`, "| Device  | Status  |\n|---------|---------|\n| Printer | Offline |"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := ParsedEmail{HTMLBody: tt.html}
			if got := message.bodyMarkdown(false); got != tt.want {
				t.Fatalf("bodyMarkdown = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEmailBodyMarkdownRejectsActiveContentAndImages(t *testing.T) {
	message := ParsedEmail{HTMLBody: `<p onclick="alert(1)">Hello</p><script>alert(1)</script><style>secret</style><iframe src="https://example.com"></iframe><p><a href="javascript:alert(1)">Unsafe</a> <a href="data:text/html,evil">Data</a></p><img src="https://example.com/track"><img src="cid:logo">`}
	got := sanitize.Comment.Sanitize(message.bodyMarkdown(false))
	if want := "Hello\n\nUnsafe Data"; got != want {
		t.Fatalf("sanitized body = %q, want %q", got, want)
	}
}

func TestEmailBodyMarkdownEscapesPlainTextFormatting(t *testing.T) {
	message := ParsedEmail{PlainBody: "# Not a heading\n*literal* [not a link](https://example.com)\n- Not a list\n1. Not a list\n> Not a quote"}
	want := "\\# Not a heading  \n\\*literal\\* \\[not a link\\](https://example.com)  \n\\- Not a list  \n1\\. Not a list  \n\\> Not a quote"
	if got := message.bodyMarkdown(false); got != want {
		t.Fatalf("bodyMarkdown = %q, want %q", got, want)
	}
}

func TestEmailBodyMarkdownReplyCleanupPreservesCode(t *testing.T) {
	message := ParsedEmail{HTMLBody: "<p>Diagnostic output:</p><pre><code>From: application\n&gt; unexpected token\n--\nThanks\n</code></pre><p>Best regards,</p><p>Customer</p><blockquote><p>Previous email</p></blockquote>"}
	want := "Diagnostic output:\n\n```\nFrom: application\n> unexpected token\n--\nThanks\n```"
	if got := message.bodyMarkdown(true); got != want {
		t.Fatalf("bodyMarkdown = %q, want %q", got, want)
	}
}

func TestEmailBodyMarkdownMultipartMIMEKeepsBodyAndAttachmentSeparate(t *testing.T) {
	raw := "From: Customer <customer@example.com>\r\n" +
		"To: support@example.com\r\nSubject: Printer offline\r\n" +
		"Message-ID: <mime-body@example.com>\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=mixed\r\n\r\n" +
		"--mixed\r\nContent-Type: text/html\r\nContent-Disposition: attachment; filename=report.html\r\n\r\n" +
		"<p>This is an attachment, not the body.</p>\r\n" +
		"--mixed\r\nContent-Type: multipart/alternative; boundary=alternative\r\n\r\n" +
		"--alternative\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nThe café printer is offline.\r\n" +
		"--alternative\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n" +
		"<p>The caf=C3=A9 printer is <strong>offline</strong>.</p>\r\n" +
		"--alternative--\r\n--mixed--\r\n"
	message := NewParser().Parse(&FetchedMessage{UID: 42, Raw: []byte(raw)})
	if got, want := message.bodyMarkdown(false), "The café printer is **offline**."; got != want {
		t.Fatalf("bodyMarkdown = %q, want %q", got, want)
	}
	if message.MessageID != "<mime-body@example.com>" || message.UID != 42 || message.From.Address != "customer@example.com" {
		t.Fatalf("message identity changed: %#v", message)
	}
	if len(message.Attachments) != 1 || message.Attachments[0].Filename != "report.html" || string(message.Attachments[0].Data) != "<p>This is an attachment, not the body.</p>" {
		t.Fatalf("attachments = %#v, want separate report.html content", message.Attachments)
	}
}

func TestEmailBodyMarkdownFallbackEscapesIncompleteHTMLPlainAlternative(t *testing.T) {
	plain := "*Literal* request details. " + strings.Repeat("x", 200)
	message := ParsedEmail{PlainBody: plain, HTMLBody: "<p>short</p>"}
	if got, want := message.bodyMarkdown(false), `\*Literal\* request details. `+strings.Repeat("x", 200); got != want {
		t.Fatalf("bodyMarkdown = %q, want %q", got, want)
	}
}

func TestEmailBodyMarkdownOversizedHTMLOnlyKeepsBoundedText(t *testing.T) {
	message := ParsedEmail{HTMLBody: strings.Repeat("x", maxEmailHTMLBytes+1)}
	if got, want := message.bodyMarkdown(false), strings.Repeat("x", maxEmailHTMLBytes); got != want {
		t.Fatalf("fallback length = %d, want %d; matching prefix = %t", len(got), len(want), got == want)
	}
}

func TestEmailBodyMarkdownPlainTextDoesNotCreateMarkdownBlocks(t *testing.T) {
	for line, want := range map[string]string{
		"1. Not a list": `1\. Not a list`, "1) Not a list": `1\) Not a list`,
		"- Not a list": `\- Not a list`, "+ Not a list": `\+ Not a list`,
		"---": `\---`, "===": `\===`,
	} {
		t.Run(line, func(t *testing.T) {
			message := ParsedEmail{PlainBody: line}
			if got := message.bodyMarkdown(false); got != want {
				t.Fatalf("bodyMarkdown = %q, want %q", got, want)
			}
		})
	}
}

func TestEmailBodyTextRemainsPlainForSystemMailDetection(t *testing.T) {
	message := ParsedEmail{PlainBody: "Original plaintext", HTMLBody: "<p>HTML <strong>alternative</strong></p>"}
	if got := message.GetBodyText(); got != "Original plaintext" {
		t.Fatalf("GetBodyText = %q, want original plaintext", got)
	}
}
