package handlers

import (
	"strings"
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/services"
)

func completedReleaseNotesProgress() *services.MilestoneProgressReport {
	return &services.MilestoneProgressReport{
		TotalItems:      2,
		CompletedItems:  1,
		PercentComplete: 50,
		StatusBreakdown: []services.StatusBreakdown{
			{CategoryName: "Done", ItemCount: 1, IsCompleted: true},
			{CategoryName: "To Do", ItemCount: 1},
		},
		ItemsByCategory: map[string][]services.ProgressItem{
			"Done":  {{ID: 42, WorkspaceKey: "WI", ItemNumber: 42, Title: "Add grounded release notes"}},
			"To Do": {{ID: 43, WorkspaceKey: "WI", ItemNumber: 43, Title: "Unreleased work"}},
		},
	}
}

// The release-notes user message is pure data: the model's instructions live in
// the overridable release_notes.txt system prompt. It must carry the per-item
// description, type, parent, and comments so the model can describe and group
// the work instead of guessing from titles.
func TestBuildReleaseNotesUserPromptIncludesEnrichedCompletedItems(t *testing.T) {
	progress := completedReleaseNotesProgress()
	items := collectReleaseNotesItems(progress)
	items[0].ItemType = "Bug"
	items[0].Description = "Notes now include the description."
	items[0].ParentKey = "WI"
	items[0].ParentItemNumber = 7
	items[0].ParentTitle = "Release tooling"
	items[0].Comments = []repository.ReleaseNoteComment{
		{Author: "Alice", Content: "Verified locally.", CreatedAt: time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)},
		{Author: "Bob", Content: "Started from the report.", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	}

	prompt := buildReleaseNotesUserPrompt(
		&services.MilestoneResult{Name: "0.8.2"},
		progress,
		nil,
		items,
		len(items),
		defaultReleaseNotesTokenBudget,
	)

	for _, want := range []string{
		"- WI-42 [Bug]: Add grounded release notes",
		"Parent: WI-7 Release tooling",
		"Description: Notes now include the description.",
		"Comments (newest first):",
		"- 2026-01-03 Alice: Verified locally.",
		"- 2026-01-01 Bob: Started from the report.",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "WI-43") {
		t.Fatalf("prompt contains incomplete item: %s", prompt)
	}
	if strings.Contains(prompt, "must cite") {
		t.Fatalf("user prompt should leave citation instructions to the system prompt: %s", prompt)
	}
}

func TestCollectReleaseNotesItemsSkipsIncompleteCategories(t *testing.T) {
	items := collectReleaseNotesItems(completedReleaseNotesProgress())
	if len(items) != 1 || items[0].ID != 42 {
		t.Fatalf("expected only the completed item, got %+v", items)
	}
}

func TestBuildReleaseNotesUserPromptDisclosesItemCap(t *testing.T) {
	progress := completedReleaseNotesProgress()
	items := collectReleaseNotesItems(progress)
	prompt := buildReleaseNotesUserPrompt(
		&services.MilestoneResult{Name: "0.8.2"},
		progress,
		nil,
		items,
		len(items)+5,
		defaultReleaseNotesTokenBudget,
	)
	if !strings.Contains(prompt, "Only 1 of 6 completed items are shown") {
		t.Fatalf("prompt does not disclose the cap: %s", prompt)
	}
}

func TestBuildReleaseNotesUserPromptRespectsTokenBudget(t *testing.T) {
	progress := completedReleaseNotesProgress()
	items := make([]releaseNotesItem, 0, 5)
	for i := 0; i < 5; i++ {
		items = append(items, releaseNotesItem{
			ID:          i + 1,
			Key:         "WI",
			ItemNumber:  i + 1,
			Title:       "Item",
			Description: strings.Repeat("a", releaseNotesDescriptionLimit),
		})
	}

	prompt := buildReleaseNotesUserPrompt(
		&services.MilestoneResult{Name: "0.8.2"},
		progress,
		nil,
		items,
		len(items),
		5000,
	)

	if included := strings.Count(prompt, "- WI-"); included >= len(items) {
		t.Fatalf("expected the budget to drop items, got %d included:\n%s", included, prompt)
	}
	if !strings.Contains(prompt, "of 5 completed items are shown") {
		t.Fatalf("prompt does not disclose the budget truncation:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Milestone: 0.8.2") {
		t.Fatalf("prompt lost its header:\n%s", prompt)
	}
}

func TestEstimateReleaseNotesTokens(t *testing.T) {
	if got := estimateReleaseNotesTokens(strings.Repeat("a", 400)); got != 100 {
		t.Fatalf("ascii estimate = %d, want 100", got)
	}
	// Non-ASCII scripts tokenize near one token per rune; the estimate must not
	// treat them as four-per-token or the budget would be exceeded.
	if got := estimateReleaseNotesTokens(strings.Repeat("界", 100)); got != 100 {
		t.Fatalf("non-ascii estimate = %d, want 100", got)
	}
}

func TestTruncateReleaseNoteTextIsRuneSafe(t *testing.T) {
	if got := truncateReleaseNoteText(strings.Repeat("é", 10), 4); got != "éééé…" {
		t.Fatalf("rune-safe truncation = %q", got)
	}
	if got := truncateReleaseNoteText("  short  ", 20); got != "short" {
		t.Fatalf("trim = %q", got)
	}
	if got := truncateReleaseNoteText("line one\nline\ttwo", 100); got != "line one line two" {
		t.Fatalf("flatten = %q", got)
	}
	if got := truncateReleaseNoteText("unbounded", 0); got != "unbounded" {
		t.Fatalf("limit 0 should disable truncation, got %q", got)
	}
}

func TestReleaseNotesLimitFallsBackToDefault(t *testing.T) {
	var handler AIHandler
	if got := handler.releaseNotesLimit(); got != defaultReleaseNotesItemLimit {
		t.Fatalf("default limit = %d, want %d", got, defaultReleaseNotesItemLimit)
	}
	handler.SetReleaseNotesItemLimit(5)
	if got := handler.releaseNotesLimit(); got != 5 {
		t.Fatalf("configured limit = %d, want 5", got)
	}
	handler.SetReleaseNotesItemLimit(0)
	if got := handler.releaseNotesLimit(); got != defaultReleaseNotesItemLimit {
		t.Fatalf("zero should restore the default, got %d", got)
	}
	handler.SetReleaseNotesItemLimit(maxReleaseNotesItemLimit + 1000)
	if got := handler.releaseNotesLimit(); got != maxReleaseNotesItemLimit {
		t.Fatalf("oversized limit should clamp to %d, got %d", maxReleaseNotesItemLimit, got)
	}
}

func TestReleaseNotesBudgetFallsBackToDefault(t *testing.T) {
	var handler AIHandler
	if got := handler.releaseNotesBudget(); got != defaultReleaseNotesTokenBudget {
		t.Fatalf("default budget = %d, want %d", got, defaultReleaseNotesTokenBudget)
	}
	handler.SetReleaseNotesTokenBudget(10)
	if got := handler.releaseNotesBudget(); got != releaseNotesMinTokenBudget {
		t.Fatalf("tiny budget should floor to %d, got %d", releaseNotesMinTokenBudget, got)
	}
	handler.SetReleaseNotesTokenBudget(64_000)
	if got := handler.releaseNotesBudget(); got != 64_000 {
		t.Fatalf("configured budget = %d, want 64000", got)
	}
}
