package settings

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"passwordbot/internal/password"
)

type Store struct {
	mu     sync.RWMutex
	path   string
	values map[int64]password.Generation
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, values: make(map[int64]password.Generation)}
	f, e := os.Open(path) // #nosec G304 -- path is explicitly configured by the local operator
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil {
		return nil, e
	}
	if err := f.Chmod(0600); err != nil {
		return nil, err
	}
	if len(b) > 1<<20 {
		return nil, errors.New("settings file exceeds 1 MiB")
	}
	if e = json.Unmarshal(b, &s.values); e != nil {
		return nil, errors.New("settings file is invalid JSON")
	}
	if s.values == nil {
		return nil, errors.New("settings file must contain an object")
	}
	for id, v := range s.values {
		if id <= 0 || v.Length < 8 || v.Length > 128 || (!v.Groups.Lower && !v.Groups.Upper && !v.Groups.Digits && !v.Groups.Symbols) {
			return nil, errors.New("settings file contains invalid settings")
		}
	}
	return s, nil
}
func (s *Store) Get(id int64) password.Generation {
	s.mu.RLock()
	v, ok := s.values[id]
	s.mu.RUnlock()
	if !ok {
		return password.Generation{Length: 16, Groups: password.Groups{Lower: true, Upper: true, Digits: true, Symbols: true}}
	}
	return v
}
func (s *Store) Set(id int64, v password.Generation) error {
	if id <= 0 {
		return errors.New("invalid user ID")
	}
	if v.Length < 8 || v.Length > 128 {
		return errors.New("length must be between 8 and 128")
	}
	if !v.Groups.Lower && !v.Groups.Upper && !v.Groups.Digits && !v.Groups.Symbols {
		return errors.New("select at least one character group")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.values[id]
	s.values[id] = v
	if err := s.persist(); err != nil {
		if existed {
			s.values[id] = previous
		} else {
			delete(s.values, id)
		}
		return err
	}
	return nil
}
func (s *Store) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, existed := s.values[id]
	delete(s.values, id)
	if err := s.persist(); err != nil {
		if existed {
			s.values[id] = previous
		}
		return err
	}
	return nil
}
func (s *Store) persist() error {
	if e := os.MkdirAll(filepath.Dir(s.path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(s.values, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(s.path), filepath.Base(s.path)+".tmp-*") // #nosec G304 -- temp file is created beside the configured settings file
	if e != nil {
		return e
	}
	tmp := f.Name()
	cleanup := func(cause error) error { return errors.Join(cause, f.Close(), os.Remove(tmp)) }
	if _, e = f.Write(b); e != nil {
		return cleanup(e)
	}
	if e = f.Sync(); e != nil {
		return cleanup(e)
	}
	if e = f.Close(); e != nil {
		return errors.Join(e, os.Remove(tmp))
	}
	if e = os.Chmod(tmp, 0600); e != nil {
		return errors.Join(e, os.Remove(tmp))
	}
	if e = os.Rename(tmp, s.path); e != nil {
		return errors.Join(e, os.Remove(tmp))
	}
	d, e := os.Open(filepath.Dir(s.path))
	if e != nil {
		return e
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	return errors.Join(syncErr, closeErr)
}
