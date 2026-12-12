package collector

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeRunner struct {
	name    string
	err     error
	ran     bool
	ranOnce bool
}

func (f *fakeRunner) Name() string { return f.name }

func (f *fakeRunner) Run(_ context.Context) {
	f.ran = true
}

func (f *fakeRunner) RunOnce(_ context.Context) error {
	f.ranOnce = true
	return f.err
}

func TestGroupRunOnceRunsEveryRunner(t *testing.T) {
	first := &fakeRunner{name: "eltoque"}
	second := &fakeRunner{name: "qvapay", err: errors.New("boom")}
	group := NewGroup(first, second)

	err := group.RunOnce(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "qvapay") {
		t.Fatalf("error = %v", err)
	}
	if !first.ranOnce || !second.ranOnce {
		t.Fatalf("runners not executed: %+v %+v", first, second)
	}
}

func TestGroupNames(t *testing.T) {
	group := NewGroup(&fakeRunner{name: "eltoque"}, &fakeRunner{name: "qvapay"})
	names := group.Names()
	if len(names) != 2 || names[0] != "eltoque" || names[1] != "qvapay" {
		t.Fatalf("names = %v", names)
	}
}

func TestEmptyGroupRunOnce(t *testing.T) {
	if err := NewGroup().RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
}
