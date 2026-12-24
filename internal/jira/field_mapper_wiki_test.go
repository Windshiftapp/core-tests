//go:build test

package jira

import (
	"strings"
	"testing"
)

func TestConvertWikiMarkupToMarkdown(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"heading", "h2. Overview", "## Overview"},
		{"bold", "This is *bold* text.", "This is **bold** text."},
		{"italic", "This is _italic_ text.", "This is *italic* text."},
		{"strike", "This is -gone- text.", "This is ~~gone~~ text."},
		{"underline", "This is +under+ text.", "This is <u>under</u> text."},
		{"citation", "This is ??cited?? text.", "This is <cite>cited</cite> text."},
		{"superscript", "This is ^sup^ text.", "This is <sup>sup</sup> text."},
		{"subscript", "This is ~sub~ text.", "This is <sub>sub</sub> text."},
		{"attachment link", "Read [^guide.pdf].", "Read [guide.pdf](guide.pdf)."},
		{"image with params", "!chart.png|width=200!", "![chart.png](chart.png)"},
		{"monospace", "Use {{code}} here.", "Use `code` here."},
		{"code block with language", "{code:go}\nfmt.Println(\"hi\")\n{code}", "```go\nfmt.Println(\"hi\")\n```"},
		{"noformat block", "{noformat}\nraw text\n{noformat}", "```\nraw text\n```"},
		{"note macro", "{note}\nHeads up\n{note}", "> **Note:** Heads up"},
		{"warning macro", "{warning}\nCareful\n{warning}", "> **Warning:** Careful"},
		{"named link", "See [docs|https://example.com] now.", "See [docs](https://example.com) now."},
		{"bare url link", "See [https://example.com] now.", "See <https://example.com> now."},
		{"mention", "Ping [~alice] please.", "Ping @alice please."},
		{"bullet list", "* one\n* two", "- one\n- two"},
		{"nested bullet list", "* one\n** nested", "- one\n  - nested"},
		{"ordered list", "# first\n# second", "1. first\n1. second"},
		{"horizontal rule", "before\n----\nafter", "before\n---\n\nafter"},
		{"table", "||Name||Notes||\n|API|uses pipes|", "| Name | Notes |\n| --- | --- |\n| API | uses pipes |"},
		{"image", "!chart.png!", "![chart.png](chart.png)"},
		{"plain text unchanged", "Just a sentence.", "Just a sentence."},
		{"empty", "   ", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ConvertWikiMarkupToMarkdown(tt.in, nil); got != tt.want {
				t.Fatalf("ConvertWikiMarkupToMarkdown(%q) =\n%q\nwant\n%q", tt.in, got, tt.want)
			}
		})
	}
}

func TestConvertWikiMarkupResolvesAttachmentImages(t *testing.T) {
	resolver := NewMediaResolver(map[string]MediaAttachment{
		"chart.png": {ID: 7, OriginalFilename: "chart.png", MimeType: "image/png"},
	})
	got := ConvertWikiMarkupToMarkdown("See !chart.png! inline", resolver)
	want := "See ![chart.png](/api/attachments/7/download) inline"
	if got != want {
		t.Fatalf("resolved image = %q, want %q", got, want)
	}
}

// TestMediaResolverMatchesWikiFilenamesFromIDKeyedReferences is the WI-2047
// regression: the production reference map is keyed by Jira attachment id, but
// Data Center wiki bodies name files, so the resolver must also match unique
// filenames.
func TestMediaResolverMatchesWikiFilenamesFromIDKeyedReferences(t *testing.T) {
	t.Parallel()

	resolver := NewMediaResolver(map[string]MediaAttachment{
		"9001": {ID: 7, OriginalFilename: "chart.png", MimeType: "image/png"},
		"9002": {ID: 8, OriginalFilename: "notes.pdf", MimeType: "application/pdf"},
	})

	got := ConvertWikiMarkupToMarkdown("See !chart.png! and [^notes.pdf]", resolver)
	want := "See ![chart.png](/api/attachments/7/download) and [notes.pdf](/api/attachments/8/download)"
	if got != want {
		t.Fatalf("resolved wiki media = %q, want %q", got, want)
	}
}

// TestMediaResolverLeavesAmbiguousFilenamesUnresolved proves a duplicated name
// does not link an arbitrary file while the id-keyed ADF lookup still works.
func TestMediaResolverLeavesAmbiguousFilenamesUnresolved(t *testing.T) {
	t.Parallel()

	resolver := NewMediaResolver(map[string]MediaAttachment{
		"9001": {ID: 7, OriginalFilename: "report.pdf", MimeType: "application/pdf"},
		"9002": {ID: 8, OriginalFilename: "report.pdf", MimeType: "application/pdf"},
	})

	if got := resolver("report.pdf"); got.Resolved {
		t.Fatalf("resolver(report.pdf) = %#v, want unresolved for an ambiguous filename", got)
	}
	if got := resolver("9001"); !got.Resolved || got.Markdown != "[report.pdf](/api/attachments/7/download)" {
		t.Fatalf("resolver(9001) = %#v, want the id-keyed resolution", got)
	}
}

func TestConvertJiraRichTextDispatchesByShape(t *testing.T) {
	wiki := ConvertJiraRichText("h1. Title\n*item*", nil, nil)
	if wiki != "# Title\n\n**item**" {
		t.Fatalf("wiki dispatch = %q", wiki)
	}

	adf := map[string]any{
		"type":    "doc",
		"version": 1,
		"content": []any{
			map[string]any{
				"type":    "paragraph",
				"content": []any{map[string]any{"type": "text", "text": "hello"}},
			},
		},
	}
	if got := ConvertJiraRichText(adf, nil, nil); !strings.Contains(got, "hello") {
		t.Fatalf("adf dispatch = %q, want it to contain %q", got, "hello")
	}
}
