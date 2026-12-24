//go:build test

package models

import "testing"

// RequestType and AssetReport must apply the same group-or-organisation
// audience rule. They delegate to one predicate (WI-2347).
func TestRequestTypeAndAssetReportShareVisibilityRule(t *testing.T) {
	org := 7
	otherOrg := 8
	cases := []struct {
		name        string
		groups      []int
		orgs        []int
		userGroups  []int
		customerOrg *int
		want        bool
	}{
		{name: "no restrictions", want: true},
		{name: "group match", groups: []int{3}, userGroups: []int{3}, want: true},
		{name: "group miss", groups: []int{3}, userGroups: []int{4}, want: false},
		{name: "org match", orgs: []int{7}, customerOrg: &org, want: true},
		{name: "org miss", orgs: []int{7}, customerOrg: &otherOrg, want: false},
		{name: "org required but no customer", orgs: []int{7}, want: false},
		{name: "group miss with org match", groups: []int{3}, orgs: []int{7}, userGroups: []int{4}, customerOrg: &org, want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requestType := RequestType{VisibilityGroupIDs: tc.groups, VisibilityOrgIDs: tc.orgs}
			assetReport := AssetReport{VisibilityGroupIDs: tc.groups, VisibilityOrgIDs: tc.orgs}
			if got := requestType.IsVisibleTo(tc.userGroups, tc.customerOrg); got != tc.want {
				t.Errorf("RequestType.IsVisibleTo = %v, want %v", got, tc.want)
			}
			if got := assetReport.IsVisibleTo(tc.userGroups, tc.customerOrg); got != tc.want {
				t.Errorf("AssetReport.IsVisibleTo = %v, want %v", got, tc.want)
			}
		})
	}
}
