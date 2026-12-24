//go:build test

package services

import (
	"context"
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
)

func TestOperatorGenericMailDeniesAuthoringButPreservesOAuthIntake(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.GenericMail}})
	if err != nil {
		t.Fatal(err)
	}
	service := NewChannelService(database.WithOperatorControls(nil, controls), nil)
	for _, kind := range []string{"smtp", "imap"} {
		_, err := service.Create(context.Background(), ChannelCreateRequest{Type: kind})
		var denied *operatorcontrols.DeniedError
		if !errors.As(err, &denied) || denied.Capability != operatorcontrols.GenericMail {
			t.Fatalf("%s authoring=%v", kind, err)
		}
	}
	if err := service.checkChannelPolicy("email", `{"email_provider_id":1}`); err != nil {
		t.Fatalf("approved mailbox was blanket disabled: %v", err)
	}
	if err := service.checkChannelPolicy("portal", `{}`); err != nil {
		t.Fatalf("portal was blanket disabled: %v", err)
	}
}
