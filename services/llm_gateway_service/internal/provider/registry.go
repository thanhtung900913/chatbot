package provider

import (
	"sort"
	"sync"
)

// ProviderInfo exposes provider availability without leaking secrets.
type ProviderInfo struct {
	Name   string       `json:"name"`
	Status HealthStatus `json:"status"`
}

// Registry holds initialized provider adapters and tracks their runtime health.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]Provider
	statuses  map[string]HealthStatus
}

func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]Provider),
		statuses:  make(map[string]HealthStatus),
	}
}

func (r *Registry) Register(p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.Name()] = p
	r.statuses[p.Name()] = HealthAvailable
}

func (r *Registry) MarkDisabled(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses[name] = HealthDisabled
}

func (r *Registry) SetStatus(name string, status HealthStatus) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.providers[name]; ok {
		r.statuses[name] = status
	}
}

func (r *Registry) Get(name string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[name]
	return p, ok
}

func (r *Registry) Status(name string) HealthStatus {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if s, ok := r.statuses[name]; ok {
		return s
	}
	return HealthDisabled
}

func (r *Registry) HealthSnapshot() []ProviderInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]ProviderInfo, 0, len(r.statuses))
	for name, status := range r.statuses {
		out = append(out, ProviderInfo{Name: name, Status: status})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// HasAvailable reports whether at least one registered provider can serve requests.
func (r *Registry) HasAvailable() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for name, status := range r.statuses {
		if _, registered := r.providers[name]; !registered {
			continue
		}
		if status == HealthAvailable || status == HealthDegraded {
			return true
		}
	}
	return false
}
