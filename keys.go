package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// signingKey is the keypad's Ed25519 identity. The private key stays in a
// 0600 file readable only by the keypad service; the alarm stores only the
// public key (enrolled as key_id=<base64url public key> in SIGNER_KEYS).
type signingKey struct {
	keyID string
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
}

type keyFile struct {
	Version    int    `json:"version"`
	KeyID      string `json:"key_id"`
	PrivateKey string `json:"private_key"` // base64url of the 32-byte Ed25519 seed
}

func loadOrCreateKey(path, keyID string) (*signingKey, error) {
	if !validKeyID(keyID) {
		return nil, fmt.Errorf("KEYPAD_KEY_ID: invalid key id")
	}
	// #nosec G304 -- the path comes from configuration (KEYPAD_KEY_FILE), not user input.
	data, err := os.ReadFile(path)
	if err == nil {
		var kf keyFile
		if err := json.Unmarshal(data, &kf); err != nil {
			return nil, fmt.Errorf("keypair file: %w", err)
		}
		if kf.Version != 1 {
			return nil, fmt.Errorf("keypair file: unsupported version %d", kf.Version)
		}
		if kf.KeyID != "" && kf.KeyID != keyID {
			return nil, fmt.Errorf("keypair file belongs to key id %q, config wants %q", kf.KeyID, keyID)
		}
		seed, err := DecodeBase64URL(kf.PrivateKey)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, errors.New("keypair file: invalid private key")
		}
		return newSigningKey(keyID, seed), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("keypair file: %w", err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate keypair: %w", err)
	}
	seed := priv.Seed()
	if err := saveKeyFile(path, keyID, seed); err != nil {
		return nil, err
	}
	return newSigningKey(keyID, seed), nil
}

func newSigningKey(keyID string, seed []byte) *signingKey {
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return &signingKey{keyID: keyID, priv: priv, pub: pub}
}

func saveKeyFile(path, keyID string, seed []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("keypair directory: %w", err)
	}
	b, err := json.MarshalIndent(keyFile{
		Version:    1,
		KeyID:      keyID,
		PrivateKey: EncodeBase64URL(seed),
	}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, ".keypair-*.json")
	if err != nil {
		return fmt.Errorf("keypair file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// enrollmentLine is the key_id=<base64url public key> entry to add to the
// alarm's SIGNER_KEYS configuration.
func (k *signingKey) enrollmentLine() string {
	return k.keyID + "=" + EncodeBase64URL(k.pub)
}
