//go:build test

package services

import (
	"strings"
	"testing"
	"unicode/utf8"

	"windshift/internal/testutils"
)

// excerptBudget is the byte budget deriveExcerpt applies before appending the
// ellipsis. Kept in sync with the unexported constant in page_service.go.
const excerptBudget = 240

const ellipsis = "…"

func TestDeriveExcerpt_DoesNotSplitMultiByteRuneAtBudget(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			// Repro from WI-2593: 239 ASCII bytes then a two-byte Cyrillic
			// capital A straddles the 240-byte cutoff.
			name: "two-byte rune straddles the cutoff",
			body: strings.Repeat("a", 239) + "А",
			want: strings.Repeat("a", 239) + ellipsis,
		},
		{
			name: "four-byte rune straddles the cutoff",
			body: strings.Repeat("a", 238) + "😀" + "tail",
			want: strings.Repeat("a", 238) + ellipsis,
		},
		{
			// The rune begins exactly at the budget: it is dropped whole
			// instead of being cut in half.
			name: "rune starts exactly at the cutoff",
			body: strings.Repeat("a", 240) + "é" + "tail",
			want: strings.Repeat("a", 240) + ellipsis,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveExcerpt(tc.body)
			if !utf8.ValidString(got) {
				t.Fatalf("excerpt is not valid UTF-8: %q", got)
			}
			if got != tc.want {
				t.Fatalf("excerpt = %q, want %q", got, tc.want)
			}
			if len(got) > excerptBudget+len(ellipsis) {
				t.Errorf("excerpt exceeds budget+ellipsis: %d bytes", len(got))
			}
		})
	}
}

func TestDeriveExcerpt_KeepsExactBudgetTextIntact(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "ascii", body: strings.Repeat("a", excerptBudget)},
		{name: "multi-byte ending", body: strings.Repeat("a", excerptBudget-2) + "é"},
		{name: "long multi-byte tail", body: strings.Repeat("é", excerptBudget/2)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveExcerpt(tc.body)
			if got != tc.body {
				t.Fatalf("excerpt = %q, want the untouched body %q", got, tc.body)
			}
			if strings.HasSuffix(got, ellipsis) {
				t.Fatalf("text ending at the limit must not gain an ellipsis: %q", got)
			}
		})
	}
}

func TestDeriveExcerpt_TrimsTrailingSpaceBeforeEllipsis(t *testing.T) {
	body := strings.Repeat("a", excerptBudget-1) + " " + strings.Repeat("b", 20)
	got := deriveExcerpt(body)
	if !utf8.ValidString(got) {
		t.Fatalf("excerpt is not valid UTF-8: %q", got)
	}
	if got != strings.Repeat("a", excerptBudget-1)+ellipsis {
		t.Fatalf("excerpt = %q, want trailing space trimmed before the ellipsis", got)
	}
}

func TestDeriveExcerpt_KeepsByteBudgetAndEllipsisForLongAscii(t *testing.T) {
	got := deriveExcerpt(strings.Repeat("word ", 200))
	// 48 repetitions fill the budget; the trailing space is trimmed.
	if want := strings.Repeat("word ", 47) + "word" + ellipsis; got != want {
		t.Fatalf("excerpt = %q, want %q", got, want)
	}
	if len(got) != excerptBudget-1+len(ellipsis) {
		t.Fatalf("excerpt length = %d, want %d", len(got), excerptBudget-1+len(ellipsis))
	}
}

// TestPageService_ExcerptAndBodySurviveSplitCharacterBoundary exercises the
// write path so a PostgreSQL run rejects an excerpt cut mid-rune with
// SQLSTATE 22021 while still persisting the original body.
func TestPageService_ExcerptAndBodySurviveSplitCharacterBoundary(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)
	service := NewPageService(tdb.GetDatabase())

	createBody := strings.Repeat("a", 239) + "А"
	page, err := service.Create(data.UserID, CreatePageInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Split character boundary",
		Content:     createBody,
	})
	if err != nil {
		t.Fatalf("create page: %v", err)
	}
	if page.Content != createBody {
		t.Fatalf("created content = %q, want the original body", page.Content)
	}
	if !utf8.ValidString(page.Excerpt) {
		t.Fatalf("created excerpt is not valid UTF-8: %q", page.Excerpt)
	}
	if want := strings.Repeat("a", 239) + ellipsis; page.Excerpt != want {
		t.Fatalf("created excerpt = %q, want %q", page.Excerpt, want)
	}

	updateBody := strings.Repeat("a", 238) + "😀" + " updated tail"
	updated, err := service.Update(data.UserID, UpdatePageInput{
		ID:      page.ID,
		Title:   page.Title,
		Content: updateBody,
	})
	if err != nil {
		t.Fatalf("update page: %v", err)
	}
	if updated.Content != updateBody {
		t.Fatalf("updated content = %q, want the original body", updated.Content)
	}
	if !utf8.ValidString(updated.Excerpt) {
		t.Fatalf("updated excerpt is not valid UTF-8: %q", updated.Excerpt)
	}
	if want := strings.Repeat("a", 238) + ellipsis; updated.Excerpt != want {
		t.Fatalf("updated excerpt = %q, want %q", updated.Excerpt, want)
	}

	stored, err := service.GetByID(page.ID)
	if err != nil {
		t.Fatalf("reload page: %v", err)
	}
	if stored.Content != updateBody || stored.Excerpt != updated.Excerpt {
		t.Fatalf("reloaded page = %q / %q", stored.Content, stored.Excerpt)
	}
}
