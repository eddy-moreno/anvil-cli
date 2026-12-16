// Package secrets reads and writes the FoundryAI token in the OS credential
// store. The token is never written to the config directory.
package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/zalando/go-keyring"
)

const (
	// Service is the credential-store service name.
	Service = "anvil"
	// Account is the credential-store account name.
	// On Windows the generic credential target is "anvil:fai-token".
	Account = "fai-token"
	// EnvVar is the session fallback when the credential store has no token.
	EnvVar = "ANVIL_FAI_TOKEN"
)

// ErrNotFound is returned when the credential store has no anvil token.
var ErrNotFound = keyring.ErrNotFound

// Ring is the OS credential store. Tests substitute a memory implementation.
type Ring interface {
	Get(service, user string) (string, error)
	Set(service, user, secret string) error
	Delete(service, user string) error
}

// OS uses the platform credential store via go-keyring:
// Windows Credential Manager, macOS Keychain, Linux Secret Service.
type OS struct{}

func (OS) Get(service, user string) (string, error) { return keyring.Get(service, user) }
func (OS) Set(service, user, secret string) error {
	return keyring.Set(service, user, secret)
}
func (OS) Delete(service, user string) error { return keyring.Delete(service, user) }

// Mem is an in-memory ring for tests.
type Mem struct {
	m   map[string]string
	Err error
}

func (m *Mem) Get(service, user string) (string, error) {
	if m.Err != nil {
		return "", m.Err
	}
	if m.m == nil {
		return "", keyring.ErrNotFound
	}
	v, ok := m.m[service+"\x00"+user]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (m *Mem) Set(service, user, secret string) error {
	if m.Err != nil {
		return m.Err
	}
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[service+"\x00"+user] = secret
	return nil
}

func (m *Mem) Delete(service, user string) error {
	if m.Err != nil {
		return m.Err
	}
	if m.m == nil {
		return keyring.ErrNotFound
	}
	k := service + "\x00" + user
	if _, ok := m.m[k]; !ok {
		return keyring.ErrNotFound
	}
	delete(m.m, k)
	return nil
}

// Resolve returns the token and where it came from.
// ANVIL_FAI_TOKEN overrides a token saved in the credential store.
func Resolve(r Ring) (token, source string, err error) {
	if env := strings.TrimSpace(os.Getenv(EnvVar)); env != "" {
		return env, EnvVar, nil
	}
	if r != nil {
		tok, getErr := r.Get(Service, Account)
		if getErr == nil && strings.TrimSpace(tok) != "" {
			return strings.TrimSpace(tok), "credential store", nil
		}
		err = getErr
	}
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return "", "", fmt.Errorf("credential store: %w", err)
	}
	return "", "", fmt.Errorf("no FoundryAI token; run `anvil auth login` or set %s", EnvVar)
}
