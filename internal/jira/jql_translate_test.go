//go:build test

package jira

import (
	"strings"
	"testing"

	"windshift/internal/itemorder"
)

func TestTranslateJQLNestedBooleanPreservesGrouping(t *testing.T) {
	ql, unsupported := TranslateJQLToWindshiftQL(
		`project = X AND (status = Open OR status = Closed) AND priority = Highest`, 7)
	if len(unsupported) != 0 {
		t.Fatalf("unsupported = %#v, want none", unsupported)
	}
	for _, want := range []string{
		`workspace_id = 7`,
		`status = "Open"`,
		`status = "Closed"`,
		`OR`,
		`priority = "Critical"`,
	} {
		if !strings.Contains(ql, want) {
			t.Fatalf("ql = %q, want to contain %q", ql, want)
		}
	}
}

func TestTranslateJQLTopLevelOrAndNot(t *testing.T) {
	orQL, unsupported := TranslateJQLToWindshiftQL(`status = Open OR status = Done`, 3)
	if len(unsupported) != 0 {
		t.Fatalf("OR unsupported = %#v", unsupported)
	}
	if !strings.Contains(orQL, `status = "Open" OR status = "Done"`) {
		t.Fatalf("OR ql = %q", orQL)
	}

	notQL, unsupported := TranslateJQLToWindshiftQL(`NOT status = Done`, 3)
	if len(unsupported) != 0 {
		t.Fatalf("NOT unsupported = %#v", unsupported)
	}
	if !strings.Contains(notQL, `NOT (status = "Done")`) {
		t.Fatalf("NOT ql = %q", notQL)
	}
}

func TestTranslateJQLUnsupportedNestedClauseRejectsWholeExpression(t *testing.T) {
	ql, unsupported := TranslateJQLToWindshiftQL(`status = Open AND (labels = a AND sprint = 5)`, 3)
	if len(unsupported) == 0 {
		t.Fatal("expected an unsupported clause")
	}
	// A partial translation would widen the selector, so only the workspace
	// guard may remain.
	if strings.Contains(ql, `status = "Open"`) {
		t.Fatalf("ql = %q, must not partially translate an unsupported expression", ql)
	}
	if !strings.Contains(ql, `workspace_id = 3`) {
		t.Fatalf("ql = %q, want the workspace guard", ql)
	}
}

func TestTranslateJQLRequestTypeAndOrganization(t *testing.T) {
	ql, unsupported := TranslateJQLToWindshiftQL(`request type = "Bug report" AND organization = Acme`, 9)
	if len(unsupported) != 0 {
		t.Fatalf("unsupported = %#v, want none", unsupported)
	}
	for _, want := range []string{
		`requesttypename = "Bug report"`,
		`customerorganisation = "Acme"`,
	} {
		if !strings.Contains(ql, want) {
			t.Fatalf("ql = %q, want to contain %q", ql, want)
		}
	}
}

func TestTranslateJQLReportsMembershipCompleteness(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		jql             string
		wantComplete    bool
		wantUnsupported bool
	}{
		{name: "unsupported history predicate is incomplete", jql: `project = APP AND status CHANGED`, wantComplete: false, wantUnsupported: true},
		{name: "supported ordering keeps membership complete", jql: `project = APP AND status = Open ORDER BY created DESC`, wantComplete: true, wantUnsupported: false},
		{name: "fully supported stays complete", jql: `project = APP AND status = Open`, wantComplete: true, wantUnsupported: false},
		{name: "empty jql stays complete", jql: ``, wantComplete: true, wantUnsupported: false},
	}
	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			translation := TranslateJQL(test.jql, 11)
			if translation.MembershipComplete != test.wantComplete {
				t.Fatalf("MembershipComplete = %t, want %t (unsupported=%#v)", translation.MembershipComplete, test.wantComplete, translation.Unsupported)
			}
			if (len(translation.Unsupported) > 0) != test.wantUnsupported {
				t.Fatalf("unsupported = %#v, want any=%t", translation.Unsupported, test.wantUnsupported)
			}
		})
	}
}

func TestTranslateJQLViewerRelativeAssignee(t *testing.T) {
	t.Parallel()

	translation := TranslateJQL(`assignee = currentUser() AND status != Done`, 5)
	if !translation.MembershipComplete || len(translation.Unsupported) != 0 {
		t.Fatalf("translation = %#v, want a complete predicate", translation)
	}
	if !strings.Contains(translation.QL, `assignee = currentUser()`) {
		t.Fatalf("ql = %q, want the currentUser() expression preserved", translation.QL)
	}

	notTranslation := TranslateJQL(`assignee != currentUser()`, 5)
	if !strings.Contains(notTranslation.QL, `assignee != currentUser()`) {
		t.Fatalf("ql = %q, want a negated currentUser() expression", notTranslation.QL)
	}

	empty := TranslateJQL(`assignee IS EMPTY OR assignee IS NOT EMPTY`, 5)
	if !strings.Contains(empty.QL, `assignee IS NULL`) || !strings.Contains(empty.QL, `assignee IS NOT NULL`) {
		t.Fatalf("ql = %q, want both null checks", empty.QL)
	}

	// A named user has no proven mapping and must not be quoted as a literal.
	named := TranslateJQL(`assignee = "Alice"`, 5)
	if named.MembershipComplete {
		t.Fatalf("named assignee translation = %#v, want unsupported membership", named)
	}
}

func TestTranslateJQLCompoundOrder(t *testing.T) {
	t.Parallel()

	translation := TranslateJQL(`project = APP AND assignee = currentUser() ORDER BY priority DESC, updated DESC, Rank ASC`, 11)
	if !translation.MembershipComplete {
		t.Fatalf("membership = %#v, want complete", translation)
	}
	want := itemorder.Sort{
		{Field: itemorder.FieldPriority, Direction: itemorder.Desc},
		{Field: itemorder.FieldUpdatedAt, Direction: itemorder.Desc},
		{Field: itemorder.FieldRank, Direction: itemorder.Asc},
	}
	if len(translation.Order) != len(want) {
		t.Fatalf("order = %#v, want %#v", translation.Order, want)
	}
	for i := range want {
		if translation.Order[i] != want[i] {
			t.Fatalf("order[%d] = %#v, want %#v", i, translation.Order[i], want[i])
		}
	}
}

func TestTranslateJQLOmittedDirectionDefaultsAscending(t *testing.T) {
	t.Parallel()

	translation := TranslateJQL(`ORDER BY created`, 3)
	if len(translation.Order) != 1 || translation.Order[0] != (itemorder.Term{Field: itemorder.FieldCreatedAt, Direction: itemorder.Asc}) {
		t.Fatalf("order = %#v, want created asc", translation.Order)
	}
}

func TestTranslateJQLUnsupportedSortFieldRejectsWholeVector(t *testing.T) {
	t.Parallel()

	translation := TranslateJQL(`status = Open ORDER BY priority DESC, votes DESC`, 3)
	if !translation.MembershipComplete {
		t.Fatalf("membership = %#v, want the predicate preserved", translation)
	}
	if len(translation.Order) != 0 {
		t.Fatalf("order = %#v, want no partial vector", translation.Order)
	}
	if len(translation.OrderingDiagnostics) == 0 {
		t.Fatal("want an ordering diagnostic")
	}
}

func TestTranslateJQLOrderByInsideQuotedValueStaysLiteral(t *testing.T) {
	t.Parallel()

	translation := TranslateJQL(`summary = "ORDER BY created DESC"`, 3)
	if len(translation.Order) != 0 {
		t.Fatalf("order = %#v, want a literal summary to remain a predicate", translation.Order)
	}
	if !strings.Contains(translation.QL, `title`) {
		t.Fatalf("ql = %q, want the summary predicate translated", translation.QL)
	}
}

func TestUnsupportedJQLSelectorMatchesNothing(t *testing.T) {
	t.Parallel()

	selector := UnsupportedJQLSelector(7)
	if !strings.Contains(selector, `workspace_id = 7`) {
		t.Fatalf("selector = %q, want the workspace guard", selector)
	}
	if !strings.Contains(selector, `1 = 0`) {
		t.Fatalf("selector = %q, want a non-matching predicate", selector)
	}
}

func TestTranslateJQLNullCheckOnlyForProvenScalarFields(t *testing.T) {
	t.Parallel()

	// Scalar reference fields keep their source meaning as a null check.
	for _, jql := range []string{
		`assignee IS EMPTY`,
		`priority IS NOT EMPTY`,
		`status IS EMPTY`,
	} {
		translation := TranslateJQL(jql, 4)
		if !translation.MembershipComplete || len(translation.Unsupported) != 0 {
			t.Fatalf("%q translation = %#v, want a complete null check", jql, translation)
		}
		if !strings.Contains(translation.QL, "IS NULL") && !strings.Contains(translation.QL, "IS NOT NULL") {
			t.Fatalf("%q ql = %q, want a null check", jql, translation.QL)
		}
	}

	// A transformed or multi-value mapping has no equivalent null check and
	// must not silently match the wrong rows.
	for _, jql := range []string{
		`component IS EMPTY`,
		`labels IS EMPTY`,
		`fixVersion IS EMPTY`,
		`affectedVersion IS NOT EMPTY`,
	} {
		translation := TranslateJQL(jql, 4)
		if translation.MembershipComplete {
			t.Fatalf("%q translation = %#v, want unsupported membership", jql, translation)
		}
		if len(translation.Unsupported) == 0 {
			t.Fatalf("%q translation = %#v, want a diagnostic", jql, translation)
		}
	}
}
