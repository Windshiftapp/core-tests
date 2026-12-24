//go:build test

package operatorcontrols

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOperatorImportAdmissionCoordinatesIsolatedInstances(t *testing.T) {
	dir := t.TempDir()
	first := FileImportAdmission{Directory: dir, Slots: 1}
	second := FileImportAdmission{Directory: dir, Slots: 1}
	release, err := first.TryAcquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	_, err = second.TryAcquire(context.Background())
	var limited *LimitError
	if !errors.As(err, &limited) || limited.Resource != "import_slots" {
		t.Fatalf("second instance bypassed permit: %v", err)
	}
	release()
	release()
	release, err = second.TryAcquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := first.Acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled admission: %v", err)
	}
	if _, err := (FileImportAdmission{Directory: filepath.Join(dir, "missing"), Slots: 1}).TryAcquire(context.Background()); !errors.Is(err, ErrAdmissionUnavailable) {
		t.Fatalf("missing control directory did not fail closed: %v", err)
	}
}

func TestOperatorImportPermitReleasesAfterProcessDeath(t *testing.T) {
	if directory := os.Getenv("WINDSHIFT_TEST_OPERATOR_LOCK_CHILD"); directory != "" {
		release, err := (FileImportAdmission{Directory: directory, Slots: 1}).TryAcquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		fmt.Println("locked")
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}
	directory := t.TempDir()
	command := exec.Command(os.Args[0], "-test.run=^TestOperatorImportPermitReleasesAfterProcessDeath$")
	command.Env = append(os.Environ(), "WINDSHIFT_TEST_OPERATOR_LOCK_CHILD="+directory)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		if command.Process != nil {
			_ = command.Process.Kill()
		}
	})
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || ready != "locked\n" {
		t.Fatalf("child readiness=%q err=%v", ready, err)
	}
	admission := FileImportAdmission{Directory: directory, Slots: 1}
	if release, err := admission.TryAcquire(context.Background()); err == nil {
		release()
		t.Fatal("child did not own permit")
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	var exited *exec.ExitError
	if err := command.Wait(); !errors.As(err, &exited) {
		t.Fatalf("child termination: %v", err)
	}
	release, err := admission.TryAcquire(context.Background())
	if err != nil {
		t.Fatalf("dead process retained permit: %v", err)
	}
	release()
}
