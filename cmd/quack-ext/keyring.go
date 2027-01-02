package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"
)

const keyringService = "Quack Extensions"

type credential struct{ user string }

func keyCredential(slot string) credential {
	return credential{user: "key-" + strings.TrimPrefix(slot, "os-")}
}

func (s *accountStore) credential(l login) credential {
	// Keep names short and case-sensitive even on Windows.
	return credential{user: fmt.Sprintf("login-%x", sha256.Sum256([]byte(s.ext+"\x00"+l.Server+"\x00"+l.Name)))}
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
	if err := ctx.Err(); err != nil {
		return "", err
	}
	token, err := keyring.Get(keyringService, c.user)
	if err != nil {
		return "", err
	}
	return validToken([]byte(token))
}

func (c credential) remove(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := keyring.Delete(keyringService, c.user)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errors.New("Could not remove the credential from the system keyring")
	}
	return nil
}
