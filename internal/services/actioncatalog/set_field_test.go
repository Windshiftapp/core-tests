//go:build test

package actioncatalog

import (
	"testing"

	"windshift/internal/models"
)

func TestSetFieldLiteralValidation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		config string
		valid  bool
	}{
		{`{"field_name":"priority_id","value":"High"}`, false},
		{`{"field_name":"parent_id","value":"AUD-1"}`, false},
		{`{"field_name":"iteration_id","value":"-2"}`, false},
		{`{"field_name":"project_id","value":"12"}`, true},
		{`{"field_name":"project_id","value":""}`, true},
		{`{"field_name":"assignee_id","value":"{{item.creator_id}}"}`, true},
		{`{"field_name":"title","value":"High"}`, true},
	} {
		msg, field := validateNodeConfigValues(models.ActionNode{NodeType: models.ActionNodeSetField, NodeConfig: tc.config})
		if (msg == "") != tc.valid || (!tc.valid && field != "value") {
			t.Errorf("%s: message %q, field %q", tc.config, msg, field)
		}
	}
}
