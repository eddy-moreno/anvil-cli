package secrets

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestResolveEnvOverridesStore(t *testing.T) {
	t.Setenv(EnvVar, "from-env")
	mem := &Mem{}
	if err := mem.Set(Service, Account, "from-store"); err != nil {
		t.Fatal(err)
	}
	tok, src, err := Resolve(mem)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "from-env" || src != EnvVar {
		t.Fatalf("got %s from %s", tok, src)
	}
}

func TestResolveStoreWhenEnvUnset(t *testing.T) {
	t.Setenv(EnvVar, "")
	os.Unsetenv(EnvVar)
	mem := &Mem{}
	if err := mem.Set(Service, Account, "from-store"); err != nil {
		t.Fatal(err)
	}
	tok, src, err := Resolve(mem)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "from-store" || src != "credential store" {
		t.Fatalf("got %s from %s", tok, src)
	}
}

func TestResolveEnvFallback(t *testing.T) {
	t.Setenv(EnvVar, "from-env")
	tok, src, err := Resolve(&Mem{})
	if err != nil {
		t.Fatal(err)
	}
	if tok != "from-env" || src != EnvVar {
		t.Fatalf("got %s from %s", tok, src)
	}
}

func TestResolveStoreErrorWithoutEnv(t *testing.T) {
	t.Setenv(EnvVar, "")
	os.Unsetenv(EnvVar)
	mem := &Mem{Err: errors.New("secret service unavailable")}
	_, _, err := Resolve(mem)
	if err == nil || !strings.Contains(err.Error(), "secret service") {
		t.Fatal(err)
	}
}

func TestResolveMissing(t *testing.T) {
	t.Setenv(EnvVar, "")
	os.Unsetenv(EnvVar)
	_, _, err := Resolve(&Mem{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestKeyringMockRoundTrip(t *testing.T) {
	keyring.MockInit()
	const secret = "mock-token-value"
	if err := keyring.Set("anvil-unit", "user", secret); err != nil {
		t.Fatal(err)
	}
	got, err := keyring.Get("anvil-unit", "user")
	if err != nil {
		t.Fatal(err)
	}
	if got != secret {
		t.Fatal("round trip mismatch")
	}
	if err := keyring.Delete("anvil-unit", "user"); err != nil {
		t.Fatal(err)
	}
	if _, err := keyring.Get("anvil-unit", "user"); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal(err)
	}
}
