// Package registry provides an explicit in-process registry for built-in
// Domain Policies. It intentionally has no dynamic module/plugin loader.
package registry

import (
	"errors"
	"fmt"
	"sort"

	policycontract "hippora/internal/domainpolicy/contract"
)

type Registry struct { policies map[string]policycontract.Policy }

func New(policies ...policycontract.Policy) (*Registry,error) {
	registry:=&Registry{policies:make(map[string]policycontract.Policy)}
	for _,policy:=range policies {
		if err:=registry.Register(policy);err!=nil { return nil,err }
	}
	return registry,nil
}

func (r *Registry) Register(policy policycontract.Policy) error {
	if r==nil { return errors.New("Domain Policy Registry is nil") }
	if policy==nil { return errors.New("Domain Policy is nil") }
	name:=policy.Name()
	if name=="" { return errors.New("Domain Policy name is required") }
	if r.policies==nil { r.policies=make(map[string]policycontract.Policy) }
	if _,exists:=r.policies[name];exists { return fmt.Errorf("Domain Policy %q is already registered",name) }
	r.policies[name]=policy
	return nil
}

func (r *Registry) Get(name string) (policycontract.Policy,error) {
	if r==nil { return nil,errors.New("Domain Policy Registry is nil") }
	policy,ok:=r.policies[name]
	if !ok { return nil,fmt.Errorf("Domain Policy %q is not registered",name) }
	return policy,nil
}

func (r *Registry) Names() []string {
	if r==nil { return []string{} }
	names:=make([]string,0,len(r.policies))
	for name:=range r.policies { names=append(names,name) }
	sort.Strings(names)
	return names
}
