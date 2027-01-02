package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Unlike a user login, an API key has no identity endpoint. Store only a
// random credential handle, scoped to this source, provider and destination
// list. Projects share the handle, never the permission to use it.
func (s *accountStore) keyFile(id string) (string, error) {
	dir, err := stateDir(s.ext)
	if err != nil {
		return "", err
	}
	v := s.manifest.Permissions.Accounts[id]
	scope := extbridge.Data([]any{s.source, id, v.Server, v.APIKey.Post})
	return filepath.Join(dir, fmt.Sprintf("api-key-%x", sha256.Sum256(scope))), nil
}

func readKeySlot(file string) (string, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	slot := string(b)
	value, ok := strings.CutPrefix(slot, "session-")
	if !ok {
		value, ok = strings.CutPrefix(slot, "os-")
		if !ok {
			return "", nil
		}
	}
	if _, err := hex.DecodeString(value); len(value) != 32 || err != nil {
		return "", errors.New("invalid API key handle")
	}
	return slot, nil
}

func eraseSlot(ctx context.Context, slot string) error {
	if slot == "" || strings.HasPrefix(slot, "session-") {
		return nil
	}
	return keyCredential(slot).remove(ctx)
}

// Read the handle before every use so another window can rotate or revoke
// the key without waiting for this host to restart.
func (s *accountStore) keyLogin(id string) (login, error) {
	file, err := s.keyFile(id)
	if err != nil {
		return login{}, err
	}
	slot, err := readKeySlot(file)
	if err != nil {
		return login{}, err
	}
	v := s.manifest.Permissions.Accounts[id]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tokens[id].Name != slot {
		delete(s.tokens, id)
	}
	if slot == "" || strings.HasPrefix(slot, "session-") && s.tokens[id].token == "" {
		return login{}, signedOut("Set the %s API key first", v.Title)
	}
	return login{Server: v.Server, Name: slot}, nil
}

func (s *accountStore) setKey(ctx context.Context, id, token string) (*login, error) {
	file, err := s.keyFile(id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := readKeySlot(file)
	if err != nil {
		return nil, err
	}
	if token == "" {
		if old == "" {
			return nil, nil
		}
		if err := eraseSlot(ctx, old); err != nil {
			return nil, err
		}
		if err := os.Remove(file); err != nil {
			return nil, err
		}
		delete(s.tokens, id)
		return nil, nil
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	slot := "os-" + hex.EncodeToString(nonce[:])
	if !keyCredential(slot).save(ctx, token) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if old != "" && !strings.HasPrefix(old, "session-") {
			return nil, errors.New("Could not save the new API key. Unlock the system keyring and try again. The previous key is unchanged.")
		}
		slot = "session-" + hex.EncodeToString(nonce[:])
	}
	if err := replaceFile(file, []byte(slot)); err != nil {
		eraseSlot(ctx, slot)
		return nil, err
	}
	l := login{Name: slot, Server: s.manifest.Permissions.Accounts[id].Server}
	s.tokens[id] = signedIn{l, token}
	if err := eraseSlot(ctx, old); err != nil {
		return nil, errors.New("The key changed but Quack could not remove the old credential")
	}
	return &l, nil
}

func forgetKeys(ctx context.Context, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "api-key-") {
			continue
		}
		slot, err := readKeySlot(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		if err := eraseSlot(ctx, slot); err != nil {
			return err
		}
	}
	return nil
}
