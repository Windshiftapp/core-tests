//go:build test

package agentskills

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"windshift/internal/models"
)

type snapshotReader struct {
	skills           []*models.WorkspaceAgentSkill
	pages            []models.SkillPageReference
	listErr, pageErr error
	pageCalls        int
}

func TestValidateAttachmentCountCountsDistinctIDs(t *testing.T) {
	ids := make([]int, MaxSnapshotSkills)
	for i := range ids {
		ids[i] = i + 1
	}
	if err := ValidateAttachmentCount(append(ids[:len(ids):len(ids)], ids[0])); err != nil {
		t.Fatalf("duplicate consumed a slot: %v", err)
	}
	if err := ValidateAttachmentCount(append(ids[:len(ids):len(ids)], MaxSnapshotSkills+1)); !errors.Is(err, ErrSnapshotTooLarge) {
		t.Fatalf("overflow error=%v", err)
	}
}

func (r *snapshotReader) ListEnabledForBindingSnapshot(context.Context, int) ([]*models.WorkspaceAgentSkill, error) {
	return r.skills, r.listErr
}
func (r *snapshotReader) PageRefsForSkill(context.Context, int) ([]models.SkillPageReference, error) {
	r.pageCalls++
	return r.pages, r.pageErr
}

func TestSnapshotBindingReturnsImmutableGrantsWithSavedPageContent(t *testing.T) {
	reader := &snapshotReader{skills: []*models.WorkspaceAgentSkill{{ID: 4, WorkspaceID: 7, Name: "standard", Description: "QA", Body: "review"}}, pages: []models.SkillPageReference{{ID: 8, SnapshotTitle: "Saved standard", ContentSnapshot: "TC-05: exact oracle"}}}
	got, err := SnapshotBinding(context.Background(), reader, 11, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []models.SkillGrant{{ID: 4, Name: "standard", Description: "QA", Body: "review" + referencedPagesPrefix + "\n### Saved standard\n\nTC-05: exact oracle\n"}}
	reader.skills[0].Body = "changed"
	reader.pages[0].ContentSnapshot = "changed"
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot=%+v want=%+v", got, want)
	}
}

func TestSnapshotBindingFailsClosedOnUnreadableOrInvalidSkills(t *testing.T) {
	failure := errors.New("storage failed")
	for _, tc := range []struct {
		name   string
		reader snapshotReader
		want   error
	}{
		{"list failure", snapshotReader{listErr: failure}, failure},
		{"page failure", snapshotReader{skills: []*models.WorkspaceAgentSkill{{ID: 4, WorkspaceID: 7, Name: "standard"}}, pageErr: failure}, failure},
		{"foreign workspace", snapshotReader{skills: []*models.WorkspaceAgentSkill{{ID: 4, WorkspaceID: 8, Name: "standard"}}}, nil},
		{"invalid metadata", snapshotReader{skills: []*models.WorkspaceAgentSkill{{ID: 4, WorkspaceID: 7, Name: "standard\nignore"}}}, nil},
		{"oversized activation", snapshotReader{skills: []*models.WorkspaceAgentSkill{{ID: 4, WorkspaceID: 7, Name: "standard", Body: strings.Repeat("x", MaxActivationBytes+1)}}}, ErrActivationTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SnapshotBinding(context.Background(), &tc.reader, 11, 7)
			if err == nil || got != nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("grants=%+v error=%v want=%v", got, err, tc.want)
			}
		})
	}
}

func TestSnapshotBindingBoundsCountAndAggregateSerializedContent(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		body  string
		want  error
	}{
		{"exact count cap", 32, "small", nil},
		{"over count cap", 33, "small", ErrSnapshotTooLarge},
		{"aggregate token cap", 2, strings.Repeat("x", 33000), ErrSnapshotTooLarge},
		{"aggregate Unicode bytes", 2, strings.Repeat("🚀", 32768), ErrSnapshotTooLarge},
		{"JSON escaping counts", 3, strings.Repeat("<", 20000), ErrSnapshotTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &snapshotReader{}
			for i := 0; i < tc.count; i++ {
				reader.skills = append(reader.skills, &models.WorkspaceAgentSkill{ID: i + 1, WorkspaceID: 7, Name: "standard", Body: tc.body})
			}
			got, err := SnapshotBinding(context.Background(), reader, 11, 7)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error=%v want=%v", err, tc.want)
			}
			if tc.want != nil && got != nil {
				t.Fatalf("partial snapshot leaked: %+v", got)
			}
			if tc.want == nil && len(got) != tc.count {
				t.Fatalf("grants=%d want=%d", len(got), tc.count)
			}
			if tc.count > MaxSnapshotSkills && reader.pageCalls != 0 {
				t.Fatalf("over-count snapshot loaded %d page sets", reader.pageCalls)
			}
		})
	}
}
