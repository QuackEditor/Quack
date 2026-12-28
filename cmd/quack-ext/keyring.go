package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/zalando/go-keyring"
)

const keyringService = "Quack Extensions"

// Only older records have a Git lookup. Never pass a new secret to Git.
type credential struct {
	user   string
	legacy string
}

func keyCredential(slot string) credential {
	c := credential{user: "key-" + strings.TrimPrefix(slot, "os-")}
	if !strings.HasPrefix(slot, "os-") {
		c.legacy = "host=key-" + slot + ".quack.invalid\nusername=key\n"
	}
	return c
}

func (s *accountStore) credential(l login) credential {
	// Keep names short and case-sensitive even on Windows.
	c := credential{user: fmt.Sprintf("login-%x", sha256.Sum256([]byte(s.ext+"\x00"+l.Server+"\x00"+l.Name)))}
	if !l.Native {
		c.legacy = "host=" + strings.ReplaceAll(l.Server, ":", "-") + "." + s.ext + ".quack.invalid\nusername=" + l.Name + "\n"
	}
	return c
}

func (c credential) save(ctx context.Context, token string) bool {
	if ctx.Err() != nil || keyring.Set(keyringService, c.user, token) != nil {
		return false
	}
	saved, err := keyring.Get(keyringService, c.user)
	if err != nil || saved != token {
		keyring.Delete(keyringService, c.user)
		return false
	}
	return true
}

func (c credential) load(ctx context.Context) (string, error) {
	token, err := keyring.Get(keyringService, c.user)
	if err == nil {
		return validToken([]byte(token))
	}
	if c.legacy == "" || !errors.Is(err, keyring.ErrNotFound) {
		return "", err
	}
	// Leave the old credential in place unless we can read back its replacement.
	token, err = gitCredential(ctx, "fill", c.legacy)
	if err == nil && c.save(ctx, token) {
		gitCredential(ctx, "reject", c.legacy)
	}
	return token, err
}

func (c credential) remove(ctx context.Context) error {
	err := keyring.Delete(keyringService, c.user)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("Could not remove the credential from the system keyring")
	}
	if c.legacy != "" {
		if _, err := gitCredential(ctx, "reject", c.legacy); err != nil && !errors.Is(err, exec.ErrNotFound) {
			return errors.New("Could not remove the old login from Git")
		}
	}
	return nil
}
