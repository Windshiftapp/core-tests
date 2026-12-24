//go:build test

package ldap

import (
	"context"
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
)

func TestOperatorLDAPDisabledStopsRestoredSyncBeforeDialOrDatabaseAccess(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.LDAP}})
	if err != nil {
		t.Fatal(err)
	}
	service := NewSyncService(database.WithOperatorControls(nil, controls), nil)
	result, err := service.SyncUsers(context.Background(), &models.LDAPConfig{})
	var denied *operatorcontrols.DeniedError
	if result != nil || !errors.As(err, &denied) || denied.Capability != operatorcontrols.LDAP {
		t.Fatalf("restored sync was not denied: result=%#v err=%v", result, err)
	}
}
