package db

import (
	"fmt"
	"sync"
)

// Registry manages named SQL database connections.
type Registry struct {
	mu         sync.RWMutex
	sqlDrivers map[string]SQLDriver
	defaultDB  string
}

// NewRegistry creates a new database connection registry.
func NewRegistry() *Registry {
	return &Registry{
		sqlDrivers: make(map[string]SQLDriver),
	}
}

// SetDefault sets the default database name.
func (r *Registry) SetDefault(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.defaultDB = name
}

// Default returns the default database name.
func (r *Registry) Default() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.defaultDB
}

// RegisterSQL adds a SQL driver under name.
func (r *Registry) RegisterSQL(name string, driver SQLDriver) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.sqlDrivers[name]; exists {
		return fmt.Errorf("SQL driver %q already registered", name)
	}
	r.sqlDrivers[name] = driver
	return nil
}

// GetSQL returns a SQL driver by name.
func (r *Registry) GetSQL(name string) (SQLDriver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	driver, ok := r.sqlDrivers[name]
	if !ok {
		return nil, fmt.Errorf("SQL driver %q not found", name)
	}
	return driver, nil
}

// List returns all registered database names with their driver types.
func (r *Registry) List() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(map[string]string, len(r.sqlDrivers))
	for name := range r.sqlDrivers {
		result[name] = "sql"
	}
	return result
}

// Close closes all registered database connections.
func (r *Registry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	var errs []error
	for name, driver := range r.sqlDrivers {
		if err := driver.Close(); err != nil {
			errs = append(errs, fmt.Errorf("closing SQL %q: %w", name, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("close errors: %v", errs)
	}
	return nil
}
