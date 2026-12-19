package registry

import (
	"testing"

	"hippora/internal/domainpolicy/builtin/companion"
	"hippora/internal/domainpolicy/builtin/project"
)

func TestRegistryRegistersAndReturnsBuiltInPolicies(t *testing.T) {
	projectPolicy,err:=project.New("project-a")
	if err!=nil { t.Fatal(err) }
	companionPolicy:=companion.New()
	registry,err:=New(projectPolicy,companionPolicy)
	if err!=nil { t.Fatal(err) }

	gotProject,err:=registry.Get("project_development")
	if err!=nil { t.Fatal(err) }
	gotCompanion,err:=registry.Get("emotional_companion")
	if err!=nil { t.Fatal(err) }
	if gotProject.Name()!="project_development" || gotCompanion.Name()!="emotional_companion" {
		t.Fatalf("unexpected policy registrations: %q / %q",gotProject.Name(),gotCompanion.Name())
	}
	names:=registry.Names()
	if len(names)!=2 || names[0]!="emotional_companion" || names[1]!="project_development" {
		t.Fatalf("registry names are not deterministic: %v",names)
	}
}

func TestRegistryRejectsDuplicateAndUnknownPolicies(t *testing.T) {
	first,_:=project.New("project-a")
	second,_:=project.New("project-b")
	registry,err:=New(first)
	if err!=nil { t.Fatal(err) }
	if err:=registry.Register(second);err==nil { t.Fatal("duplicate policy name should be rejected") }
	if _,err:=registry.Get("not-registered");err==nil { t.Fatal("unknown policy should be rejected") }
}

func TestRegistryDoesNotLoadPoliciesDynamically(t *testing.T) {
	// The Registry exposes only explicit registration and lookup. No filesystem,
	// reflection, shared-library, or runtime plugin discovery is performed.
	registry,err:=New()
	if err!=nil { t.Fatal(err) }
	if len(registry.Names())!=0 { t.Fatalf("empty registry unexpectedly contains policies: %v",registry.Names()) }
}
