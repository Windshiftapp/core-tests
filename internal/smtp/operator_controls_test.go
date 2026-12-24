//go:build test

package smtp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestOperatorManagedMailRejectsOtherSendersBeforeDial(t *testing.T) {
	policy := operatorcontrols.Policy{Mail: &operatorcontrols.MailPolicy{Mode: "managed", Host: "relay.invalid", Port: 587, Encryption: "starttls", FromAddress: "notifications@example.com", Password: "private-relay-password", RelayAbuseControls: true}}
	controls, err := operatorcontrols.New(policy)
	if err != nil {
		t.Fatal(err)
	}
	sender := NewNotificationSMTPSender(database.WithOperatorControls(nil, controls))
	config, err := sender.getSMTPConfig()
	if err != nil || config.SMTPFromEmail != "notifications@example.com" || config.SMTPPassword != "private-relay-password" {
		t.Fatalf("managed transport not selected: config=%#v err=%v", config, err)
	}
	err = sender.dispatchContext(context.Background(), &models.ChannelConfig{SMTPFromEmail: "attacker@example.com"}, "recipient@example.com", nil)
	var denied *operatorcontrols.DeniedError
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.MailTransport {
		t.Fatalf("unverified sender accepted: %v", err)
	}
	encoded, err := json.Marshal(controls.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private-relay-password", "relay.invalid", "notifications@example.com", "password", "admission_directory"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("discovery leaked %q: %s", secret, encoded)
		}
	}
}

func TestOperatorMailDailyAllowanceStopsDispatchBeforeDial(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	controls, err := operatorcontrols.NewWithClock(operatorcontrols.Policy{Limits: operatorcontrols.Limits{MailRecipientsPerDay: 1}}, repository.NewOperatorUsageRepository(db.Database), func() time.Time { return time.Unix(1800000000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	if err := controls.Consume(context.Background(), "mail_recipients", 1, 1, 24*time.Hour); err != nil {
		t.Fatal(err)
	}
	sender := NewNotificationSMTPSender(database.WithOperatorControls(db.Database, controls))
	err = sender.dispatchContext(context.Background(), &models.ChannelConfig{SMTPHost: "relay.invalid", SMTPPort: 587, SMTPEncryption: "starttls", SMTPFromEmail: "notifications@example.com"}, "recipient@example.com", nil)
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "mail_recipients" {
		t.Fatalf("exhausted dispatch=%v", err)
	}
	if used, err := controls.Used(context.Background(), "mail_recipients", 24*time.Hour); err != nil || used != 1 {
		t.Fatalf("denied attempt changed usage: %d %v", used, err)
	}
}

func TestOperatorMailSuspensionBlocksPersistedTransportBeforeLookup(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Mail: &operatorcontrols.MailPolicy{Mode: "tenant", Suspended: true}})
	if err != nil {
		t.Fatal(err)
	}
	sender := NewNotificationSMTPSender(database.WithOperatorControls(nil, controls))
	_, err = sender.getSMTPConfig()
	var denied *operatorcontrols.DeniedError
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.MailSend {
		t.Fatalf("suspended get config: %v", err)
	}
	err = sender.dispatchContext(context.Background(), nil, "recipient@example.com", nil)
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.MailSend {
		t.Fatalf("suspended dispatch: %v", err)
	}
}
