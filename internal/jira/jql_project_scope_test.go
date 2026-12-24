//go:build test

package jira

import (
	"reflect"
	"testing"
)

func TestAnalyzeJQLProjectScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		jql  string
		want JQLProjectScope
	}{
		{name: "empty expression", jql: ``, want: JQLProjectScope{Analyzed: true}},
		{name: "no project clause", jql: `status = Open AND priority = High`, want: JQLProjectScope{Analyzed: true}},
		{name: "project equals", jql: `project = ABC`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC"}, Analyzed: true}},
		{name: "project in list", jql: `project IN (ABC, DEF)`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC", "DEF"}, Analyzed: true}},
		{name: "project not in", jql: `project NOT IN (ABC)`, want: JQLProjectScope{HasClause: true, Exclude: []string{"ABC"}, Analyzed: true}},
		{name: "project not equals", jql: `project != ABC`, want: JQLProjectScope{HasClause: true, Exclude: []string{"ABC"}, Analyzed: true}},
		{name: "negated project equals", jql: `NOT (project = ABC)`, want: JQLProjectScope{HasClause: true, Exclude: []string{"ABC"}, Analyzed: true}},
		{name: "double negation", jql: `NOT (project != ABC)`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC"}, Analyzed: true}},
		{name: "project or project", jql: `project = ABC OR project = DEF`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC", "DEF"}, Analyzed: true}},
		{name: "project and status", jql: `project = ABC AND status = Open`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC"}, Analyzed: true}},
		{name: "case and quoting", jql: `PROJECT in ("ABC")`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC"}, Analyzed: true}},
		{name: "order by ignored", jql: `project = ABC ORDER BY created DESC`, want: JQLProjectScope{HasClause: true, Include: []string{"ABC"}, Analyzed: true}},
		{name: "malformed project clause", jql: `project =`, want: JQLProjectScope{Analyzed: false}},
		{name: "unparseable expression", jql: `project = ABC AND (`, want: JQLProjectScope{Analyzed: false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := AnalyzeJQLProjectScope(tt.jql)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("AnalyzeJQLProjectScope(%q) = %#v, want %#v", tt.jql, got, tt.want)
			}
		})
	}
}

func TestDecideJQLProjectScope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		jql       string
		workspace []string
		want      JQLProjectScopeDecision
	}{
		{name: "no project clause is workspace wide", jql: `status = Open`, workspace: []string{"A"}, want: JQLScopeWorkspaceWide},
		{name: "single project workspace", jql: `project = A`, workspace: []string{"A"}, want: JQLScopeWorkspaceWide},
		{name: "project targets another workspace", jql: `project = B`, workspace: []string{"A"}, want: JQLScopeUnrelated},
		{name: "in list covers merged workspace", jql: `project IN (A, B)`, workspace: []string{"A", "B"}, want: JQLScopeWorkspaceWide},
		{name: "or covers merged workspace", jql: `project = A OR project = B`, workspace: []string{"A", "B"}, want: JQLScopeWorkspaceWide},
		{name: "project narrows merged workspace", jql: `project = A`, workspace: []string{"A", "B"}, want: JQLScopeNarrowed},
		{name: "cross workspace include narrows", jql: `project IN (A, C)`, workspace: []string{"A", "B"}, want: JQLScopeNarrowed},
		{name: "exclude outside workspace stays wide", jql: `project != C`, workspace: []string{"A", "B"}, want: JQLScopeWorkspaceWide},
		{name: "exclude inside workspace narrows", jql: `project != B`, workspace: []string{"A", "B"}, want: JQLScopeNarrowed},
		{name: "project key case is ignored", jql: `project = a`, workspace: []string{"A"}, want: JQLScopeWorkspaceWide},
		{name: "malformed clause is indeterminate", jql: `project =`, workspace: []string{"A"}, want: JQLScopeIndeterminate},
		{name: "empty workspace is indeterminate", jql: `project = A`, workspace: nil, want: JQLScopeIndeterminate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := DecideJQLProjectScope(AnalyzeJQLProjectScope(tt.jql), tt.workspace)
			if got != tt.want {
				t.Fatalf("DecideJQLProjectScope(%q, %v) = %v, want %v", tt.jql, tt.workspace, got, tt.want)
			}
		})
	}
}
