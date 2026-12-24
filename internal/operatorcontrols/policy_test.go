//go:build test

package operatorcontrols

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestOperatorPolicyRejectsInvalidInput(t *testing.T) {
	for _, input := range []string{`null`, `{"denny":["ldap"]}`, `{"deny":["unknown"]}`, `{"limits":{"blob_bytes":-1}}`, `{} {}`, ``} {
		t.Run(input, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.json")
			if err := os.WriteFile(path, []byte(input), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil {
				t.Fatalf("accepted invalid policy %q", input)
			}
		})
	}
}

func TestOperatorPolicyIsImmutableAndDefaultsAllow(t *testing.T) {
	policy := Policy{Deny: []Capability{LDAP}, Limits: Limits{AttachmentBytes: 100}}
	controls, err := New(policy)
	if err != nil {
		t.Fatal(err)
	}
	policy.Deny[0] = Scripts
	projection := controls.Snapshot()
	projection.Deny[0] = AI
	if got := controls.Snapshot(); !reflect.DeepEqual(got, Snapshot{Deny: []Capability{LDAP}, Limits: Limits{AttachmentBytes: 100}}) {
		t.Fatalf("policy mutated: %#v", got)
	}
	var denied *DeniedError
	if !errors.As(controls.Check(LDAP), &denied) || denied.Capability != LDAP {
		t.Fatalf("wrong denial: %v", controls.Check(LDAP))
	}
	var unrestricted *Controls
	for _, capability := range capabilities {
		if err := unrestricted.Check(capability); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOperatorAdmissionIsInstanceWideAndReleasesOnce(t *testing.T) {
	controls, err := New(Policy{})
	if err != nil {
		t.Fatal(err)
	}
	release, err := controls.Acquire(context.Background(), "request", 1)
	if err != nil {
		t.Fatal(err)
	}
	const contenders = 16
	var wg sync.WaitGroup
	for range contenders {
		wg.Go(func() {
			_, err := controls.Acquire(context.Background(), "request", 1)
			var limited *LimitError
			if !errors.As(err, &limited) || limited.Resource != "request" {
				t.Errorf("wrong admission: %v", err)
			}
		})
	}
	wg.Wait()
	release()
	release()
	release, err = controls.Acquire(context.Background(), "request", 1)
	if err != nil {
		t.Fatal(err)
	}
	release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := controls.Acquire(ctx, "request", 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled admission: %v", err)
	}
}
