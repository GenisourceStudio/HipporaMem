package extensions

import (
	"context"
	"strings"
	"testing"
)

type fakeLifecycle struct {
	init, start, stop int
	events            *[]string
	id                string
}

func (f *fakeLifecycle) Initialize(context.Context) error {
	f.init++
	if f.events != nil {
		*f.events = append(*f.events, f.id+":init")
	}
	return nil
}
func (f *fakeLifecycle) Start(context.Context) error {
	f.start++
	if f.events != nil {
		*f.events = append(*f.events, f.id+":start")
	}
	return nil
}
func (f *fakeLifecycle) Stop(context.Context) error {
	f.stop++
	if f.events != nil {
		*f.events = append(*f.events, f.id+":stop")
	}
	return nil
}

func contract(id string, requires []string, events *[]string) Contract {
	return Contract{ID: id, Version: "v1", Capabilities: []Capability{CapabilityCoreMemoryRead}, Requires: requires, Lifecycle: &fakeLifecycle{id: id, events: events}}
}

func TestRegisterValidationAndDuplicates(t *testing.T) {
	if _, err := Register(Contract{ID: "", Version: "v1", Lifecycle: &fakeLifecycle{}}); err == nil {
		t.Fatal("empty ID must fail")
	}
	dup := contract("a", nil, nil)
	if _, err := Register(dup, dup); err == nil {
		t.Fatal("duplicate ID must fail")
	}
	if _, err := Register(contract("a", []string{"missing"}, nil)); err == nil {
		t.Fatal("missing dependency must fail")
	}
	c := contract("a", nil, nil)
	c.Capabilities = []Capability{"x", "x"}
	if _, err := Register(c); err == nil {
		t.Fatal("duplicate capability must fail")
	}
}

func TestStartStopDependencyOrder(t *testing.T) {
	var events []string
	r, err := Register(contract("notes", []string{"evidence"}, &events), contract("evidence", nil, &events))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Enabled(), ","); got != "evidence,notes" {
		t.Fatalf("order = %s", got)
	}
	if err := r.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.StopAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := "evidence:init,evidence:start,notes:init,notes:start,notes:stop,evidence:stop"
	if got := strings.Join(events, ","); got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
}

func TestDisableExtensionKeepsCoreRunning(t *testing.T) {
	var events []string
	r, err := Register(contract("evidence", nil, &events), contract("notes", nil, &events))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Disable("notes"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.Enabled(), ","); got != "evidence" {
		t.Fatalf("enabled = %s", got)
	}
	if err := r.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(events, ","), "notes:") {
		t.Fatal("disabled extension was started")
	}
}

func TestDisableRequiredByEnabledFails(t *testing.T) {
	r, err := Register(contract("evidence", nil, nil), contract("notes", []string{"evidence"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Disable("evidence"); err == nil {
		t.Fatal("disabling a required extension must fail")
	}
}

func TestDependencyCycleRejected(t *testing.T) {
	_, err := Register(contract("a", []string{"b"}, nil), contract("b", []string{"a"}, nil))
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestContractCopyAndSortedCapabilities(t *testing.T) {
	c := contract("a", nil, nil)
	c.Capabilities = []Capability{CapabilityNotes, CapabilityCoreMemoryRead}
	r, err := Register(c)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := r.Contract("a")
	if !ok || len(got.Capabilities) != 2 {
		t.Fatalf("contract = %+v", got)
	}
	sorted := got.SortedCapabilities()
	if sorted[0] != CapabilityCoreMemoryRead || sorted[1] != CapabilityNotes {
		t.Fatalf("sorted = %v", sorted)
	}
}
