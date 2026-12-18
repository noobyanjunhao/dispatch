package sim

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrNotFound = errors.New("scenario not found")
	ErrTooMany  = errors.New("too many running scenarios")
)

// Manager owns all scenarios in this process.
type Manager struct {
	mu           sync.RWMutex
	scenarios    map[string]*Scenario
	maxScenarios int
	orbitAPIURL  string
}

func NewManager(maxScenarios int, orbitAPIURL string) *Manager {
	return &Manager{scenarios: make(map[string]*Scenario), maxScenarios: maxScenarios, orbitAPIURL: orbitAPIURL}
}

// Create validates cfg, builds the scenario and starts its tick loop.
func (m *Manager) Create(ctx context.Context, cfg Config) (*Scenario, error) {
	cfg, err := cfg.Normalize()
	if err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	m.mu.RLock()
	n := len(m.scenarios)
	m.mu.RUnlock()
	if n >= m.maxScenarios {
		return nil, ErrTooMany
	}
	s, err := newScenario(ctx, newID(), cfg, m.orbitAPIURL)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if len(m.scenarios) >= m.maxScenarios {
		m.mu.Unlock()
		return nil, ErrTooMany
	}
	m.scenarios[s.ID] = s
	m.mu.Unlock()

	runCtx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go s.run(runCtx)
	return s, nil
}

func (m *Manager) Get(id string) (*Scenario, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.scenarios[id]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}

func (m *Manager) List() []*Scenario {
	m.mu.RLock()
	out := make([]*Scenario, 0, len(m.scenarios))
	for _, s := range m.scenarios {
		out = append(out, s)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Delete stops a scenario and waits for its loop to exit.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	s, ok := m.scenarios[id]
	delete(m.scenarios, id)
	m.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	s.cancel()
	<-s.done
	return nil
}

// StopAll is used on shutdown.
func (m *Manager) StopAll() {
	for _, s := range m.List() {
		_ = m.Delete(s.ID)
	}
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
