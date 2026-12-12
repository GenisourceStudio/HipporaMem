// Package registry provides an explicit in-process registry and static
// routing for built-in Domain Policies. It has no dynamic plugin loader.
package registry

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	policycontract "hippora/internal/domainpolicy/contract"
)

type Route struct {
	PolicyName string
	AgentID string
	SessionID string
	WorkspacePath string
}

type Router struct {
	registry *Registry
	routes []Route
}

func NewRouter(registry *Registry,routes []Route)(*Router,error) {
	if registry==nil { return nil,errors.New("Domain Policy Registry is required") }
	if len(routes)==0 { return nil,errors.New("at least one static Domain Policy route is required") }
	normalized:=make([]Route,0,len(routes))
	for index,route:=range routes {
		if strings.TrimSpace(route.PolicyName)=="" { return nil,fmt.Errorf("route %d has no policy name",index) }
		if route.AgentID=="" && route.SessionID=="" && route.WorkspacePath=="" {
			return nil,fmt.Errorf("route %d has no matching condition",index)
		}
		if _,err:=registry.Get(route.PolicyName);err!=nil { return nil,fmt.Errorf("route %d: %w",index,err) }
		if route.WorkspacePath!="" {
			if !filepath.IsAbs(route.WorkspacePath) { return nil,fmt.Errorf("route %d workspace path must be absolute",index) }
			route.WorkspacePath=filepath.Clean(route.WorkspacePath)
		}
		for _,existing:=range normalized {
			if existing==route { return nil,fmt.Errorf("duplicate Domain Policy route for %q",route.PolicyName) }
		}
		normalized=append(normalized,route)
	}
	return &Router{registry:registry,routes:normalized},nil
}

// Resolve applies deterministic most-specific-match routing. A tie is an
// explicit configuration error; the router never guesses a user's domain.
func (r *Router) Resolve(event policycontract.EventContext)(policycontract.Policy,error) {
	if r==nil || r.registry==nil { return nil,errors.New("Domain Policy Router is not configured") }
	workspace:=event.Metadata["workspace_path"]
	if workspace!="" && filepath.IsAbs(workspace) { workspace=filepath.Clean(workspace) }

	bestScore:=-1
	bestPolicy:=""
	tiedPolicies:=make(map[string]bool)
	for _,route:=range r.routes {
		if route.AgentID!="" && route.AgentID!=event.AgentID { continue }
		if route.SessionID!="" && route.SessionID!=event.SessionID { continue }
		if route.WorkspacePath!="" && route.WorkspacePath!=workspace { continue }
		score:=0
		if route.AgentID!="" { score++ }
		if route.SessionID!="" { score++ }
		if route.WorkspacePath!="" { score++ }
		if score>bestScore {
			bestScore=score
			bestPolicy=route.PolicyName
			tiedPolicies=map[string]bool{route.PolicyName:true}
		} else if score==bestScore {
			tiedPolicies[route.PolicyName]=true
		}
	}
	if bestScore<0 { return nil,fmt.Errorf("no Domain Policy route matches Agent %q Session %q",event.AgentID,event.SessionID) }
	if len(tiedPolicies)>1 {
		tied:=make([]string,0,len(tiedPolicies))
		for name:=range tiedPolicies { tied=append(tied,name) }
		sort.Strings(tied)
		return nil,fmt.Errorf("ambiguous Domain Policy routes at specificity %d: %s",bestScore,strings.Join(tied,", "))
	}
	return r.registry.Get(bestPolicy)
}
