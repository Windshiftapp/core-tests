//go:build test

package handlers

import (
	"testing"

	"windshift/internal/jira"
	"windshift/internal/models"
)

func TestCascadingImportPreservesParentContainingSlash(t *testing.T) {
	t.Parallel()
	labels := jiraChoiceLabels{}
	mergeJiraConfiguredChoiceLabels(labels, map[string]jiraCustomFieldConfigurationCapture{
		"customfield_100": {
			configuration: &jira.JiraCustomFieldConfiguration{
				Contexts: []jira.JiraCustomFieldContext{{
					Options: []jira.JiraCustomFieldContextOption{
						{ID: "1", Value: "Sales / Marketing"},
						{ID: "2", Value: "EU", ParentOptionID: "1"},
						{ID: "3", Value: "Sales"},
						{ID: "4", Value: "Marketing / EU", ParentOptionID: "3"},
					},
				}},
			},
		},
	})
	mapping := CustomFieldMapping{JiraID: "customfield_100", WindshiftType: "cascading_select", Action: "create"}
	raw, ids, err := mergeJiraChoiceOptions("", mapping.WindshiftType, labels[mapping.JiraID])
	if err != nil {
		t.Fatal(err)
	}
	opts, err := models.ParseSelectOptions(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"Sales / Marketing", "EU"}, {"Sales", "Marketing / EU"}} {
		fields := &jira.JiraIssueFields{CustomFields: map[string]any{
			mapping.JiraID: map[string]any{"value": pair[0], "child": map[string]any{"value": pair[1]}},
		}}
		value, ok := extractCustomFieldValueWithOptions(mapping, fields, nil, nil, ids)
		id, valid := value.(int)
		child, childOK := opts.FindItem(id)
		parent, parentOK := opts.FindItem(child.ParentID)
		if !ok || !valid || !childOK || !parentOK || parent.ParentID != 0 || parent.Label != pair[0] || child.Label != pair[1] {
			t.Fatalf("want %q with child %q; resolved %v in %s", pair[0], pair[1], value, raw)
		}
	}
	again, _, err := mergeJiraChoiceOptions(raw, mapping.WindshiftType, labels[mapping.JiraID])
	if err != nil || again != raw {
		t.Fatalf("reimport changed options: %s -> %s (%v)", raw, again, err)
	}
}
