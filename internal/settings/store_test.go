package settings

import (
	"fmt"
	"os"
	"passwordbot/internal/password"
	"path/filepath"
	"sync"
	"testing"
)

func TestSaveLoadAtomicPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.json")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	v := password.Generation{Length: 20, Groups: password.Groups{Lower: true, Digits: true}}
	if e = s.Set(42, v); e != nil {
		t.Fatal(e)
	}
	loaded, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	if got := loaded.Get(42); got != v {
		t.Fatalf("got %+v", got)
	}
	info, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	temporaryFiles, e := filepath.Glob(path + ".tmp-*")
	if e != nil || len(temporaryFiles) != 0 {
		t.Fatalf("temporary files remain: %v (%v)", temporaryFiles, e)
	}
}
func TestConcurrentAccessAndUserIsolation(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "users.json"))
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := int64(i + 1)
			v := password.Generation{Length: 8 + i%120, Groups: password.Groups{Lower: true}}
			if e := s.Set(id, v); e != nil {
				t.Error(e)
			}
			_ = s.Get(id)
		}(i)
	}
	wg.Wait()
	if s.Get(1).Length == s.Get(2).Length {
		t.Fatal("unexpectedly identical fixture")
	}
}
func TestRejectCorruptAndInvalidData(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(p, []byte("not json"), 0600)
	if _, e := Open(p); e == nil {
		t.Fatal("accepted corrupt JSON")
	}
	_ = os.WriteFile(p, []byte(fmt.Sprintf(`{"1":{"length":3,"groups":{"lower":true}}}`)), 0600)
	if _, e := Open(p); e == nil {
		t.Fatal("accepted invalid setting")
	}
}

func TestRejectNullSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "null.json")
	if err := os.WriteFile(p, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p); err == nil {
		t.Fatal("accepted null JSON instead of settings object")
	}
}

func TestOversizeSettingsRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "large.json")
	if err := os.WriteFile(p, make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p); err == nil || err.Error() != "settings file exceeds 1 MiB" {
		t.Fatalf("expected size error, got %v", err)
	}
}
