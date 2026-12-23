package channel

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// Registration is the compile-time metadata of one provider. Providers()
// returns these so the API and UI can validate and label a provider without
// naming its adapter package.
type Registration struct {
	Provider Provider
	// Label is the user-facing provider name, e.g. "Feishu".
	Label string
	// Capabilities is the provider baseline before one app is configured;
	// Adapter.Capabilities() may report fewer features for a constrained app.
	Capabilities Capabilities
}

// Factory builds an adapter for one provider from the generic channel
// credentials.
type Factory func(credentials Credentials) (Adapter, error)

type registryEntry struct {
	registration Registration
	factory      Factory
}

type registry struct {
	mu      sync.RWMutex
	entries map[Provider]registryEntry
}

func newRegistry() *registry {
	return &registry{entries: map[Provider]registryEntry{}}
}

// register adds one provider. A duplicate id, an empty id or a nil factory is a
// programming error and panics, matching database/sql driver registration.
func (r *registry) register(registration Registration, factory Factory) {
	if registration.Provider == "" {
		panic("channel: Register provider id is empty")
	}
	if factory == nil {
		panic(fmt.Sprintf("channel: Register %s has a nil factory", registration.Provider))
	}
	if registration.Label == "" {
		registration.Label = string(registration.Provider)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.entries[registration.Provider]; dup {
		panic(fmt.Sprintf("channel: Register called twice for provider %s", registration.Provider))
	}
	r.entries[registration.Provider] = registryEntry{registration: registration, factory: factory}
}

// open builds the adapter for provider. There is no default provider: an empty
// or unknown id is an error.
func (r *registry) open(provider Provider, credentials Credentials) (Adapter, error) {
	if provider == "" {
		return nil, errors.New("channel: a provider is required")
	}
	r.mu.RLock()
	entry, ok := r.entries[provider]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("channel: unknown provider %q", provider)
	}
	adapter, err := entry.factory(credentials)
	if err != nil {
		return nil, err
	}
	if adapter == nil {
		return nil, fmt.Errorf("channel: provider %q returned a nil adapter", provider)
	}
	if got := adapter.Provider(); got != provider {
		// One configured channel's adapter must speak for the provider it was
		// opened as; a mismatch would mix identity, labels and capabilities.
		return nil, fmt.Errorf("channel: provider %q returned an adapter for %q", provider, got)
	}
	return adapter, nil
}

func (r *registry) registrations() []Registration {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Registration, 0, len(r.entries))
	for _, entry := range r.entries {
		result = append(result, entry.registration)
	}
	slices.SortFunc(result, func(a, b Registration) int {
		return cmp.Compare(a.Provider, b.Provider)
	})
	return result
}

func (r *registry) lookup(provider Provider) (Registration, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[provider]
	return entry.registration, ok
}

var defaultProviders = newRegistry()

// Register makes a provider available under its id. Adapter subpackages call it
// from init, following the backend/plugin/db pattern. It panics when the id is
// empty, the factory is nil, or the id was already registered: those are
// programming errors, not runtime conditions. An empty Label falls back to the
// provider id.
func Register(registration Registration, factory Factory) {
	defaultProviders.register(registration, factory)
}

// Open builds the adapter for provider from generic credentials. It never falls
// back to a default provider: an empty or unknown id is an error.
func Open(provider Provider, credentials Credentials) (Adapter, error) {
	return defaultProviders.open(provider, credentials)
}

// Providers returns the compiled-in providers ordered by provider id.
func Providers() []Registration {
	return defaultProviders.registrations()
}

// Lookup returns the registration of provider, if it is compiled in.
func Lookup(provider Provider) (Registration, bool) {
	return defaultProviders.lookup(provider)
}
