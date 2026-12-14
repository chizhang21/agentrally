package toolgateway

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
)

// Vault binds every upstream credential to its exact Group identity, origin
// and authentication type. Its encryption key is installed separately from SQL.
type Vault struct {
	Repository *metadata.Database
	key        []byte
}

func NewVault(repo *metadata.Database, encodedKey string) (*Vault, error) {
	if encodedKey == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("credential encryption key must be base64-encoded 32 bytes")
	}
	return &Vault{Repository: repo, key: key}, nil
}

func (v *Vault) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func credentialAAD(id, groupID, origin, kind string) []byte {
	return []byte(id + "\x00" + groupID + "\x00" + origin + "\x00" + kind)
}

func (v *Vault) Seal(ctx context.Context, groupID, origin, kind, value string) (string, error) {
	if v == nil || v.Repository == nil {
		return "", errors.New("management credential vault is unavailable")
	}
	if value == "" || len(value) > 8192 {
		return "", errors.New("invalid credential length")
	}
	id, err := api.NewID()
	if err != nil {
		return "", err
	}
	aead, err := v.aead()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ciphertext := aead.Seal(nil, nonce, []byte(value), credentialAAD(id, groupID, origin, kind))
	record := metadata.ManagedCredential{ID: id, GroupID: groupID, Origin: origin, Kind: kind, KeyVersion: 1,
		Nonce: base64.StdEncoding.EncodeToString(nonce), Ciphertext: base64.StdEncoding.EncodeToString(ciphertext)}
	if err := v.Repository.CreateManagedCredential(ctx, record); err != nil {
		return "", err
	}
	return id, nil
}

func (v *Vault) Open(ctx context.Context, id, groupID, origin, kind string) (string, error) {
	if v == nil || v.Repository == nil {
		return "", errors.New("management credential vault is unavailable")
	}
	record, err := v.Repository.ManagedCredential(ctx, id)
	if err != nil {
		return "", err
	}
	if record.GroupID != groupID || record.Origin != origin || record.Kind != kind || record.KeyVersion != 1 {
		return "", errors.New("credential scope changed")
	}
	aead, err := v.aead()
	if err != nil {
		return "", err
	}
	nonce, err := base64.StdEncoding.DecodeString(record.Nonce)
	if err != nil || len(nonce) != aead.NonceSize() {
		return "", errors.New("invalid credential nonce")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(record.Ciphertext)
	if err != nil {
		return "", errors.New("invalid credential ciphertext")
	}
	value, err := aead.Open(nil, nonce, ciphertext, credentialAAD(id, groupID, origin, kind))
	if err != nil {
		return "", errors.New("credential authentication failed")
	}
	return string(value), nil
}
