package main

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/zalando/go-keyring"
)

func TestCredentialMigration(t *testing.T) {
	home := accountHome(t, true)
	ctx := context.Background()
	s := accountStore{ext: "test.ext"}
	for _, c := range []credential{keyCredential(strings.Repeat("a", 32)), s.credential(login{Server: "api.example.com", Name: "ada"})} {
		_, err := gitCredential(ctx, "approve", c.legacy+"password=old-secret\n")
		must(t, err)
		token, err := c.load(ctx)
		must(t, err)
		if token != "old-secret" {
			t.Fatal("could not import old credential")
		}
		b, err := os.ReadFile(filepath.Join(home, ".git-credentials"))
		must(t, err)
		if len(b) != 0 {
			t.Fatal("Git still holds migrated secret")
		}
		token, err = keyring.Get(keyringService, c.user)
		if err != nil || token != "old-secret" {
			t.Fatal("missing migrated credential")
		}
		must(t, c.remove(ctx))
	}
}

func TestCredentialWithoutGit(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	t.Setenv("PATH", t.TempDir())
	s := accountStore{ext: "test.ext"}
	for _, c := range []credential{keyCredential("os-" + strings.Repeat("b", 32)), s.credential(login{Server: "api.example.com", Name: "ada", Native: true})} {
		checkCredential(t, c)
	}
}

// Opt in on a desktop with an unlocked test keyring.
func TestCredentialNative(t *testing.T) {
	if os.Getenv("QUACK_TEST_KEYRING") != "1" {
		t.Skip("requires a real desktop keyring")
	}
	checkCredential(t, credential{user: "test-" + rand.Text()})
}

func checkCredential(t *testing.T, c credential) {
	t.Helper()
	ctx := context.Background()
	defer c.remove(ctx)
	for _, token := range []string{"test-first", "test-second"} {
		if !c.save(ctx, token) {
			t.Fatal("keyring save failed")
		}
		got, err := c.load(ctx)
		if err != nil || got != token {
			t.Fatal("keyring read failed")
		}
	}
	must(t, c.remove(ctx))
	if _, err := c.load(ctx); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("credential was not removed")
	}
}

func TestCredentialLockedReplacement(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	keyring.MockInitWithError(errors.New("locked"))
	t.Cleanup(keyring.MockRestore)
	m, err := extbridge.ParseManifest([]byte(keyManifest))
	must(t, err)
	s := accountStore{ext: m.ID, manifest: m, tokens: make(map[string]signedIn)}
	file, err := s.keyFile("ai")
	must(t, err)
	old := "os-" + strings.Repeat("a", 32)
	must(t, os.MkdirAll(filepath.Dir(file), 0700))
	must(t, os.WriteFile(file, []byte(old), 0600))
	if _, err = s.setKey(t.Context(), "ai", "replacement"); err == nil {
		t.Fatal("replaced a key in a locked keyring")
	}
	if _, err = s.setKey(t.Context(), "ai", ""); err == nil {
		t.Fatal("forgot a key in a locked keyring")
	}
	got, err := readKeySlot(file)
	must(t, err)
	if got != old {
		t.Fatal("lost the saved key handle")
	}
}
