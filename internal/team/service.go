package team

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
)

var ErrInUse = errors.New("team store is already owned by another application")

// Service owns the product store for the application lifetime. The transport
// owner supplies a fresh Host for each connection and remains the sole event
// consumer. Store is deliberately not bootstrapped with invented team/Bot data.
type Service struct {
	mu          sync.Mutex
	path        string
	credentials CredentialStore
	store       *Store
	lock        *os.File
	host        *Host
	closed      bool
	err         error
}

func NewService(path string) *Service { return NewServiceWithCredentials(path, systemCredentials()) }

func NewServiceWithCredentials(path string, credentials CredentialStore) *Service {
	return &Service{path: path, credentials: credentials}
}

// ForRuntime never lends a new connection's Host to a job from the old client.
func (s *Service) ForRuntime(runtime Runtime) (*Store, *Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.host == nil || reflect.ValueOf(s.host.runtime) != reflect.ValueOf(runtime) {
		return nil, nil, errors.New("team connection has changed or is unavailable")
	}
	return s.store, s.host, nil
}

// Repository opens the local team store without requiring an Agent connection.
// Provisioning/configuration are local operations and must work while offline.
func (s *Service) Repository(ctx context.Context) (*Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("team service closed")
	}
	if err := s.open(ctx); err != nil {
		s.err = err
		return nil, err
	}
	return s.store, nil
}

func (s *Service) open(ctx context.Context) error {
	if s.store != nil {
		return nil
	}
	// Resolve aliases before selecting the persistent lock inode; never unlink
	// it on release, which would allow two owners to lock different inodes.
	lock, path, err := acquireStoreLock(s.path)
	if err != nil {
		return err
	}
	store, err := openWithCredentials(ctx, path, migrationV2, s.credentials)
	if err != nil {
		unlockFile(lock)
		lock.Close()
		return err
	}
	// No other service can own this database now. Unconfirmed work from a
	// previous process stays unresolved; recovery never schedules a prompt.
	if err := store.recoverAll(ctx); err != nil {
		store.Close()
		unlockFile(lock)
		lock.Close()
		return err
	}
	s.store, s.lock = store, lock
	return nil
}

func (s *Service) Attach(ctx context.Context, runtime Runtime) (*Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("team service closed")
	}
	if err := s.open(ctx); err != nil {
		s.err = err
		return nil, err
	}
	if s.host != nil {
		if err := s.host.Disconnect(); err != nil {
			s.err = err
			return nil, err
		}
	}
	s.host = NewHost(s.store, runtime)
	s.err = nil
	return s.host, nil
}

// Snapshot returns the current connection's Host and repository. Callers must
// treat a Host as connection-scoped and handle closure, never retry its prompt
// on another Host. Repository operations remain transactional and authorized.
func (s *Service) Snapshot() (*Store, *Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, errors.New("team service closed")
	}
	return s.store, s.host, s.err
}

func (s *Service) Report(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.err = err
	}
}

func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.err
	}
	s.closed = true
	var err error
	if s.host != nil {
		err = errors.Join(err, s.host.Disconnect())
	}
	if s.store != nil {
		err = errors.Join(err, s.store.Close())
	}
	if s.lock != nil {
		err = errors.Join(err, unlockFile(s.lock), s.lock.Close())
	}
	s.err = errors.Join(s.err, err)
	return err
}
