// Package credentials manages OS-keychain-backed credentials for Sable services.
package credentials

import (
	"errors"

	"github.com/egoist/mygo"
)

// ErrNotFound reports that no credential or secret exists for the requested key.
var ErrNotFound = errors.New("credential secret not found")

// SecretBackend abstracts OS credential store operations for MCP secrets.
//
// This file is the sole boundary touching github.com/egoist/mygo (mygo.Secrets
// and mygo.ErrSecretNotFound). Higher layers and tests inject a SecretBackend
// implementation so credential logic stays decoupled from the desktop shell and
// never mutates the host Keychain during automated tests.
type SecretBackend interface {
	Set(key string, val []byte) error
	Get(key string) ([]byte, error)
	Delete(key string) error
}

type mygoSecretsBackend struct {
	mod mygo.SecretsModule
}

// SystemSecrets returns the production SecretBackend backed by mygo.Secrets
// (macOS Keychain, Linux Secret Service, or Windows Credential Manager).
func SystemSecrets() SecretBackend {
	return mygoSecretsBackend{mod: mygo.Secrets}
}

func (b mygoSecretsBackend) Set(key string, val []byte) error {
	return b.mod.Set(key, val)
}

func (b mygoSecretsBackend) Get(key string) ([]byte, error) {
	val, err := b.mod.Get(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, ErrNotFound
	}
	return val, err
}

func (b mygoSecretsBackend) Delete(key string) error {
	err := b.mod.Delete(key)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return ErrNotFound
	}
	return err
}
