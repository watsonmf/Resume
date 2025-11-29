package syncmap

import (
	"errors"
	"sync"
)

type SyncMap[K comparable, V any] struct {
	mu  sync.RWMutex
	m   map[K]V
	mum map[K]*sync.Mutex
}

func New[K comparable, V any]() SyncMap[K, V] {
	return SyncMap[K, V]{
		mu:  sync.RWMutex{},
		m:   map[K]V{},
		mum: make(map[K]*sync.Mutex),
	}
}

// Get the value of the key.
// Warning: The returned object is not concurrency-safe.
func (m *SyncMap[K, V]) Get(key K) (V, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.m[key]
	return v, ok
}

// Set the value for specified key.
func (m *SyncMap[K, V]) Set(key K, value V) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[key] = value
	m.mum[key] = &sync.Mutex{}
}

// Take the value and delete the key from the map.
func (m *SyncMap[K, V]) Pop(key K) (V, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[key]
	if !ok {
		return v, false
	}
	m.mum[key].Lock()
	defer m.mum[key].Unlock()
	delete(m.m, key)
	delete(m.mum, key)
	return v, ok
}

// Delete key and value from map.
func (m *SyncMap[K, V]) Delete(key K) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mum[key].Lock()
	defer m.mum[key].Unlock()
	delete(m.m, key)
	delete(m.mum, key)
}

// Borrow the key from the map.
// The caller must return the key to the map or delete the map entry or the map for the key will be locked forever.
func (m *SyncMap[K, V]) Borrow(key K) (V, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.m[key]
	if !ok {
		return v, false
	}
	m.mum[key].Lock()
	return v, ok
}

// Return the key to the map
func (m *SyncMap[K, V]) Return(key K) {
	if mu, ok := m.mum[key]; ok {
		mu.Unlock()
	}
}

// Range iterates over the map and calls f for each key/value pair.
func (m *SyncMap[K, V]) Range(f func(key K, value V) bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for k, v := range m.m {
		if !f(k, v) {
			break
		}
	}
}

// Exec executes the function f against the value of the key.
func (m *SyncMap[K, V]) Exec(key K, f func(value V) error) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.m[key]
	if !ok {
		return errors.New("key not found")
	}
	m.mum[key].Lock()
	defer m.mum[key].Unlock()
	return f(v)
}
