package main

import (
	"os"
	"path/filepath"
	"sync"
)

// diskCache provides a thread-safe in-memory + atomic on-disk binary cache.
type diskCache struct {
	dir string
	mu  sync.Mutex
	mem map[string][]byte
}

func newDiskCache(dir string) *diskCache {
	return &diskCache{
		dir: dir,
		mem: map[string][]byte{},
	}
}

func (c *diskCache) get(name string) ([]byte, bool) {
	if !validCacheKey(name) {
		return nil, false
	}
	c.mu.Lock()
	if b, ok := c.mem[name]; ok && len(b) > 0 {
		c.mu.Unlock()
		return b, true
	}
	c.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(c.dir, name+".bin"))
	if err != nil || len(data) == 0 {
		return nil, false
	}
	c.mu.Lock()
	c.mem[name] = data
	c.mu.Unlock()
	return data, true
}

func (c *diskCache) set(name string, data []byte) {
	if len(data) == 0 || !validCacheKey(name) {
		return
	}
	if os.MkdirAll(c.dir, 0700) == nil {
		tmp := filepath.Join(c.dir, name+".bin.tmp")
		dst := filepath.Join(c.dir, name+".bin")
		if os.WriteFile(tmp, data, 0600) == nil {
			_ = os.Rename(tmp, dst)
		}
	}
	c.mu.Lock()
	c.mem[name] = data
	c.mu.Unlock()
}
