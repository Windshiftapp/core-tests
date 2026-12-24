//go:build test

package handlers

import (
	"context"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
	"windshift/internal/testutils"
)

type operatorAdmissionFunc func(context.Context) (func(), error)

func (f operatorAdmissionFunc) Acquire(ctx context.Context) (func(), error) { return f(ctx) }

func TestOperatorImportWaitingAndOutageFailBeforeImportEffects(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	// A restored queued job intentionally precedes the new policy; the public
	// start endpoint cannot create this legacy-policy state.
	insertJiraImportConnection(t, db.Database, "operator-connection")
	insertJiraImportJob(t, db.Database, "operator-job", "operator-connection", "queued", []string{"OLD"})
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Imports: &operatorcontrols.ImportPolicy{AdmissionDirectory: t.TempDir(), Slots: 1, WaitSeconds: 10}})
	if err != nil {
		t.Fatal(err)
	}
	var before int
	if err := db.Database.QueryRow(`SELECT COUNT(*) FROM workspaces`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	called := false
	admission := operatorAdmissionFunc(func(ctx context.Context) (func(), error) {
		called = true
		estimate, ok := operatorcontrols.ImportEstimateFromContext(ctx)
		if !ok || estimate.JobID != "operator-job" || estimate.Projects != 1 || estimate.EstimatedIssues != nil {
			t.Fatalf("admission estimate=%#v present=%t", estimate, ok)
		}
		var status, phase string
		if err := db.Database.QueryRow(`SELECT status,phase FROM jira_import_jobs WHERE id=?`, "operator-job").Scan(&status, &phase); err != nil {
			t.Fatal(err)
		}
		if status != "running" || phase != "admission_waiting" {
			t.Fatalf("waiting state=%s/%s", status, phase)
		}
		if _, bounded := ctx.Deadline(); !bounded {
			t.Fatal("admission wait has no deadline")
		}
		return nil, operatorcontrols.ErrAdmissionUnavailable
	})
	handler := NewJiraImportHandler(database.WithOperatorControls(db.Database, controls), "operator-import-test-secret-32-bytes", "", blobstore.NewLocal(t.TempDir())).WithImportAdmission(admission)
	handler.executeImport("operator-job", StartImportRequest{ConnectionID: "operator-connection", ProjectKeys: []string{"OLD"}})
	var status, phase, message string
	if err := db.Database.QueryRow(`SELECT status,phase,error_message FROM jira_import_jobs WHERE id=?`, "operator-job").Scan(&status, &phase, &message); err != nil {
		t.Fatal(err)
	}
	if !called || status != "failed" || phase != "admission_denied" || message != "Operator import admission was unavailable, canceled or exceeded its wait bound." {
		t.Fatalf("outcome=%t %s/%s %q", called, status, phase, message)
	}
	var after, mappings int
	if err := db.Database.QueryRow(`SELECT COUNT(*) FROM workspaces`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if err := db.Database.QueryRow(`SELECT COUNT(*) FROM jira_import_id_mappings WHERE job_id=?`, "operator-job").Scan(&mappings); err != nil {
		t.Fatal(err)
	}
	if before != after || mappings != 0 {
		t.Fatalf("denied import had effects: workspaces %d->%d mappings=%d", before, after, mappings)
	}
}
