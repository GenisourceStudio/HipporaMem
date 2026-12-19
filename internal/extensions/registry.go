package extensions

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// Registry is an immutable, explicitly registered set of Extensions.
// Disabled or unregistered extensions never affect Core startup.
type Registry struct {
	contracts map[string]Contract
	enabled   map[string]bool
	order     []string // validated enable/start order (dependencies first)
}

// Register validates contracts and returns a registry with every extension
// enabled. Duplicate IDs and missing dependencies are rejected.
func Register(contracts ...Contract) (*Registry, error) {
	r := &Registry{contracts: map[string]Contract{}, enabled: map[string]bool{}}
	for _, c := range contracts {
		if err := c.Validate(); err != nil {
			return nil, fmt.Errorf("extension %q: %w", c.ID, err)
		}
		if _, exists := r.contracts[c.ID]; exists {
			return nil, fmt.Errorf("duplicate extension id %q", c.ID)
		}
		c.Capabilities = append([]Capability(nil), c.Capabilities...)
		c.Requires = append([]string(nil), c.Requires...)
		r.contracts[c.ID] = c
		r.enabled[c.ID] = true
	}
	for _, c := range contracts {
		for _, dep := range c.Requires {
			if _, ok := r.contracts[dep]; !ok {
				return nil, fmt.Errorf("extension %q requires missing extension %q", c.ID, dep)
			}
		}
	}
	order, err := r.resolveOrder()
	if err != nil {
		return nil, err
	}
	r.order = order
	return r, nil
}

// resolveOrder topologically sorts enabled extensions; a dependency cycle is
// an explicit configuration error.
func (r *Registry) resolveOrder() ([]string, error) {
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	var order []string
	var visit func(string) error
	visit = func(id string) error {
		if state[id] == 1 {
			return fmt.Errorf("extension dependency cycle involving %q", id)
		}
		if state[id] == 2 {
			return nil
		}
		state[id] = 1
		deps := append([]string(nil), r.contracts[id].Requires...)
		sort.Strings(deps)
		for _, dep := range deps {
			if !r.enabled[dep] {
				continue
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		order = append(order, id)
		return nil
	}
	ids := make([]string, 0, len(r.contracts))
	for id := range r.contracts {
		if r.enabled[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// Disable marks an extension disabled. Core still starts; a dependent enabled
// extension that requires it becomes invalid and Disable returns an error.
func (r *Registry) Disable(id string) error {
	if r == nil {
		return errors.New("extension registry is nil")
	}
	if _, ok := r.contracts[id]; !ok {
		return fmt.Errorf("unknown extension %q", id)
	}
	for other, c := range r.contracts {
		if other == id || !r.enabled[other] {
			continue
		}
		for _, dep := range c.Requires {
			if dep == id {
				return fmt.Errorf("cannot disable %q: required by enabled extension %q", id, other)
			}
		}
	}
	r.enabled[id] = false
	order, err := r.resolveOrder()
	if err != nil {
		r.enabled[id] = true
		return err
	}
	r.order = order
	return nil
}

// StartAll calls Initialize+Start in dependency order for enabled extensions.
func (r *Registry) StartAll(ctx context.Context) error {
	if r == nil {
		return errors.New("extension registry is nil")
	}
	for _, id := range r.order {
		c := r.contracts[id]
		if err := c.Lifecycle.Initialize(ctx); err != nil {
			return fmt.Errorf("initialize extension %q: %w", id, err)
		}
		if err := c.Lifecycle.Start(ctx); err != nil {
			return fmt.Errorf("start extension %q: %w", id, err)
		}
	}
	return nil
}

// StopAll calls Stop in reverse dependency order for enabled extensions.
func (r *Registry) StopAll(ctx context.Context) error {
	if r == nil {
		return errors.New("extension registry is nil")
	}
	var firstErr error
	for i := len(r.order) - 1; i >= 0; i-- {
		c := r.contracts[r.order[i]]
		if err := c.Lifecycle.Stop(ctx); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("stop extension %q: %w", c.ID, err)
		}
	}
	return firstErr
}

// Enabled returns the enabled extension IDs in start order.
func (r *Registry) Enabled() []string { return append([]string(nil), r.order...) }

// Contract returns a copy of a registered contract by ID.
func (r *Registry) Contract(id string) (Contract, bool) {
	if r == nil {
		return Contract{}, false
	}
	c, ok := r.contracts[id]
	return c, ok
}
