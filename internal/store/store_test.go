package store

import (
	"path/filepath"
	"sync"
	"testing"
)

func TestUpdateConcurrent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "n.json")
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var n struct{ N int }
			if err := Update(p, &n, func() error { n.N++; return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var n struct{ N int }
	if err := Read(p, &n); err != nil || n.N != 20 {
		t.Fatalf("N = %d, %v", n.N, err)
	}
}
