// Package backup exports and restores the ledger, optionally encrypted.
package backup

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"finance-suite/internal/store"
)

// Format identifies a ledger backup envelope.
const Format = "ledger-backup"

// Version is the current backup schema version.
const Version = 1

// KDFParams describes how the passphrase was stretched.
type KDFParams struct {
	Algorithm  string `json:"algo"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"`
}

// CipherParams describes the symmetric cipher.
type CipherParams struct {
	Algorithm string `json:"algo"`
	Nonce     string `json:"nonce"`
}

// Document is the backup envelope written to disk.
type Document struct {
	Format    string                      `json:"format"`
	Version   int                         `json:"version"`
	CreatedAt string                      `json:"created_at"`
	Encrypted bool                        `json:"encrypted"`
	Data      map[string][]map[string]any `json:"data,omitempty"`
	KDF       *KDFParams                  `json:"kdf,omitempty"`
	Cipher    *CipherParams               `json:"cipher,omitempty"`
	Payload   string                      `json:"payload,omitempty"`
}

// ErrInvalidBackup is returned for malformed or unsupported documents.
var ErrInvalidBackup = errors.New("invalid backup")

const minPassphrase = 8

// Build dumps one ledger and optionally encrypts it with a passphrase.
func Build(ctx context.Context, st *store.Store, ledgerID, passphrase string) (Document, error) {
	data, err := st.DumpBackup(ctx, ledgerID)
	if err != nil {
		return Document{}, err
	}
	doc := Document{
		Format:    Format,
		Version:   Version,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Encrypted: false,
		Data:      data,
	}
	if passphrase == "" {
		return doc, nil
	}
	if len(passphrase) < minPassphrase {
		return Document{}, fmt.Errorf("%w: passphrase must be at least %d characters", ErrInvalidBackup, minPassphrase)
	}

	plain, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return Document{}, fmt.Errorf("encode payload: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return Document{}, fmt.Errorf("salt: %w", err)
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		return Document{}, fmt.Errorf("nonce: %w", err)
	}
	const iterations = 600000
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
	if err != nil {
		return Document{}, fmt.Errorf("derive key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Document{}, fmt.Errorf("cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Document{}, fmt.Errorf("gcm: %w", err)
	}
	sealed := gcm.Seal(nil, nonce, plain, aad(doc))
	doc.Encrypted = true
	doc.Data = nil
	doc.KDF = &KDFParams{
		Algorithm:  "pbkdf2-hmac-sha256",
		Iterations: iterations,
		Salt:       base64.StdEncoding.EncodeToString(salt),
	}
	doc.Cipher = &CipherParams{Algorithm: "aes-256-gcm", Nonce: base64.StdEncoding.EncodeToString(nonce)}
	doc.Payload = base64.StdEncoding.EncodeToString(sealed)
	return doc, nil
}

// Decode validates an envelope and returns its plaintext table data.
func Decode(doc Document, passphrase string) (map[string][]map[string]any, error) {
	if doc.Format != Format || doc.Version != Version {
		return nil, fmt.Errorf("%w: unsupported format or version", ErrInvalidBackup)
	}
	if !doc.Encrypted {
		if doc.Data == nil {
			return nil, fmt.Errorf("%w: missing data", ErrInvalidBackup)
		}
		return doc.Data, nil
	}
	if passphrase == "" {
		return nil, fmt.Errorf("%w: passphrase required", ErrInvalidBackup)
	}
	if doc.KDF == nil || doc.Cipher == nil || doc.Payload == "" {
		return nil, fmt.Errorf("%w: incomplete encrypted envelope", ErrInvalidBackup)
	}
	if doc.KDF.Iterations < 100000 {
		return nil, fmt.Errorf("%w: kdf iterations too low", ErrInvalidBackup)
	}
	salt, err := base64.StdEncoding.DecodeString(doc.KDF.Salt)
	if err != nil {
		return nil, fmt.Errorf("%w: bad salt", ErrInvalidBackup)
	}
	nonce, err := base64.StdEncoding.DecodeString(doc.Cipher.Nonce)
	if err != nil {
		return nil, fmt.Errorf("%w: bad nonce", ErrInvalidBackup)
	}
	payload, err := base64.StdEncoding.DecodeString(doc.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: bad payload", ErrInvalidBackup)
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, doc.KDF.Iterations, 32)
	if err != nil {
		return nil, fmt.Errorf("%w: derive key", ErrInvalidBackup)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: cipher", ErrInvalidBackup)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: gcm", ErrInvalidBackup)
	}
	plain, err := gcm.Open(nil, nonce, payload, aad(doc))
	if err != nil {
		return nil, fmt.Errorf("%w: wrong passphrase or corrupted file", ErrInvalidBackup)
	}
	var inner struct {
		Data map[string][]map[string]any `json:"data"`
	}
	if err := json.Unmarshal(plain, &inner); err != nil {
		return nil, fmt.Errorf("%w: decode payload", ErrInvalidBackup)
	}
	if inner.Data == nil {
		return nil, fmt.Errorf("%w: empty payload", ErrInvalidBackup)
	}
	return inner.Data, nil
}

// Restore decodes and applies a backup to one ledger, returning per-table row counts.
func Restore(ctx context.Context, st *store.Store, ledgerID string, doc Document, passphrase string) (map[string]int, error) {
	data, err := Decode(doc, passphrase)
	if err != nil {
		return nil, err
	}
	return st.RestoreBackup(ctx, ledgerID, data)
}

func aad(doc Document) []byte {
	return []byte(fmt.Sprintf("%s|%d|%s", doc.Format, doc.Version, doc.CreatedAt))
}
