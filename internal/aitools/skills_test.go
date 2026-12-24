//go:build test

package aitools

import (
	"context"
	"reflect"
	"testing"

	"windshift/internal/models"
)

func TestGetAgentSkillReadsOnlyCurrentStandardRunSnapshot(t *testing.T) {
	entry, ok := Default.Lookup("get_agent_skill")
	if !ok {
		t.Fatal("get_agent_skill missing")
	}
	grant := models.SkillGrant{ID: 4, Name: "QA standard", Body: "saved standard v1"}
	for _, tc := range []struct {
		name string
		env  Env
		id   int
		want any
	}{
		{"granted", Env{RunID: 9, Source: SourceStandardAgent, Grants: &models.RunGrants{Skills: []models.SkillGrant{grant}}}, 4, grant},
		{"unattached", Env{RunID: 9, Source: SourceStandardAgent, Grants: &models.RunGrants{Skills: []models.SkillGrant{grant}}}, 5, map[string]string{"error": "skill not found"}},
		{"not a run", Env{Source: SourceStandardAgent, Grants: &models.RunGrants{Skills: []models.SkillGrant{grant}}}, 4, map[string]string{"error": "skill not found"}},
		{"MCP cannot use Standard grants", Env{RunID: 9, Source: SourceMCP, Grants: &models.RunGrants{Skills: []models.SkillGrant{grant}}}, 4, map[string]string{"error": "skill not found"}},
		{"oversized unavailable", Env{RunID: 9, Source: SourceStandardAgent, Grants: &models.RunGrants{Skills: []models.SkillGrant{{ID: 4, Error: "too large"}}}}, 4, map[string]string{"error": "skill activation unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := entry.Run(context.Background(), &tc.env, &getAgentSkillArgs{SkillID: tc.id})
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got=%#v err=%v want=%#v", got, err, tc.want)
			}
		})
	}
}
