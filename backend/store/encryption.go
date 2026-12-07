package store

import (
	"context"
	"encoding/base64"
	"log/slog"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/crypto"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// SetCipher installs the data key every stored credential is encrypted with.
// The server resolves it once at startup; a store without one refuses to read
// or write a credential rather than storing plaintext.
func (s *Store) SetCipher(c *crypto.Cipher) {
	s.cipherMu.Lock()
	defer s.cipherMu.Unlock()
	s.cipher = c
}

// credentialCipher returns the installed data key cipher.
func (s *Store) credentialCipher() (*crypto.Cipher, error) {
	s.cipherMu.RLock()
	defer s.cipherMu.RUnlock()
	if s.cipher == nil {
		return nil, errors.New("the credential cipher is not configured")
	}
	return s.cipher, nil
}

// settingStore is the slice of the store the credential key lifecycle needs. It
// exists so the decisions can be tested without a database: they are what
// decides whether the operator's key-encryption key actually protects anything.
type settingStore interface {
	GetSetting(ctx context.Context, name storepb.SettingName) (*SettingMessage, error)
	UpsertSetting(ctx context.Context, update *SetSettingMessage) (*SettingMessage, error)
}

// dataKey is the deployment credential key and how it was stored.
type dataKey struct {
	key []byte
	// wrappedByCurrent reports whether the stored value was opened with the
	// current key-encryption key. A bare key, or one opened by a retired key, has
	// to be re-wrapped before the current key is the only one that opens it.
	wrappedByCurrent bool
}

// credentialVerifier decides whether a resolved data key is this deployment's,
// by opening a credential the database already holds. It is an interface so the
// key lifecycle can be tested without a database.
type credentialVerifier interface {
	verifyCipher(ctx context.Context, cipher *crypto.Cipher) error
}

// ResolveCipher reads the deployment credential key from the setting table,
// unwraps it with the configured key-encryption keys, checks that it opens a
// credential the database already holds, and installs the resulting cipher on
// the store.
//
// current is the operator's key-encryption key, or nil when none is configured:
// the deployment then keeps its data key in the database alone. previous holds
// retired keys, most recent first, and is only ever used to open a wrapped key —
// it never wraps one, so retiring a key cannot quietly promote it back. A data
// key found bare while a key-encryption key is configured, or opened by a retired
// one, is rewritten under the current key without re-encrypting a single
// credential.
func (s *Store) ResolveCipher(ctx context.Context, current []byte, previous [][]byte) error {
	cipher, err := loadCredentialCipher(ctx, s, s, current, previous)
	if err != nil {
		return err
	}
	s.SetCipher(cipher)
	return nil
}

// loadCredentialCipher resolves the credential key and returns the cipher that
// encrypts and decrypts credentials with it. It refuses a key that opens nothing
// before it re-wraps or installs it: a key edited by hand, or restored from
// another deployment, parses perfectly well, and accepting it would start a
// server that fails every credential read — and, with a key-encryption key
// configured, would re-wrap the intruder's key under the real one.
func loadCredentialCipher(ctx context.Context, settings settingStore, verifier credentialVerifier, current []byte, previous [][]byte) (*crypto.Cipher, error) {
	setting, err := settings.GetSetting(ctx, storepb.SettingName_ENCRYPTION_KEY)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the credential encryption key")
	}
	if setting == nil || setting.Value == "" {
		return nil, errors.New("the credential encryption key is not configured: restore the ENCRYPTION_KEY setting, or clear the stored credentials and enter them again")
	}

	key, err := unwrapDataKey(setting.Value, current, previous)
	if err != nil {
		return nil, err
	}
	if current == nil {
		slog.Info("the credential encryption key is stored unwrapped: a database read or backup recovers every stored credential",
			slog.String("environment", crypto.KeyEnvironment))
	}

	cipher, err := crypto.NewCipher(key.key)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build the credential cipher")
	}
	if err := verifier.verifyCipher(ctx, cipher); err != nil {
		return nil, err
	}

	if current != nil && !key.wrappedByCurrent {
		currentCipher, err := crypto.NewCipher(current)
		if err != nil {
			return nil, errors.Wrap(err, "failed to build the key-encryption cipher")
		}
		wrapped, err := currentCipher.Encrypt(string(key.key))
		if err != nil {
			return nil, errors.Wrap(err, "failed to wrap the credential encryption key")
		}
		if _, err := settings.UpsertSetting(ctx, &SetSettingMessage{
			Name:  storepb.SettingName_ENCRYPTION_KEY,
			Value: wrapped,
		}); err != nil {
			return nil, errors.Wrap(err, "failed to store the wrapped credential encryption key")
		}
		slog.Info("credential encryption key wrapped under the configured key-encryption key",
			slog.Bool("retired_key", len(previous) > 0))
	}
	return cipher, nil
}

// credentialSampleSize bounds how many stored credentials the startup check looks
// at. One opening credential proves the key; the sample only has to contain one.
const credentialSampleSize = 10

// verifyCipher is the startup check the store runs against its own credentials.
func (s *Store) verifyCipher(ctx context.Context, cipher *crypto.Cipher) error {
	candidates, err := s.storedCredentialCiphertexts(ctx)
	if err != nil {
		return err
	}
	return checkCipherAgainstCandidates(cipher, candidates)
}

// credentialCandidate is one stored ciphertext with the additional data it was
// bound to, so the startup check can prove the key without knowing the row.
type credentialCandidate struct {
	ciphertext string
	aad        string
}

// storedCredentialCiphertexts samples the credentials the database already holds.
// The query looks for the ciphertext fields' JSON key rather than unmarshalling
// every row, so it stays a bounded read. The row identity is selected beside the
// metadata because a v2 ciphertext only opens with the AAD it was sealed with.
func (s *Store) storedCredentialCiphertexts(ctx context.Context) ([]credentialCandidate, error) {
	var candidates []credentialCandidate
	instanceRows, err := s.GetDB().QueryContext(ctx,
		`SELECT resource_id, metadata FROM instance WHERE metadata::text LIKE '%Ciphertext%' LIMIT $1`, credentialSampleSize)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read stored instance credentials")
	}
	defer instanceRows.Close()
	for instanceRows.Next() {
		var (
			resourceID string
			metadata   []byte
		)
		if err := instanceRows.Scan(&resourceID, &metadata); err != nil {
			return nil, errors.Wrap(err, "failed to scan stored instance metadata")
		}
		instance := &storepb.Instance{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, instance); err != nil {
			// A row the running server would also refuse to read is not evidence
			// about the key.
			continue
		}
		for _, ds := range instance.GetDataSources() {
			for _, field := range credentialFields(ds) {
				if *field.ciphertext != "" {
					candidates = append(candidates, credentialCandidate{
						ciphertext: *field.ciphertext,
						aad:        instanceCredentialAAD(resourceID, ds.GetId(), field.name),
					})
				}
			}
		}
	}
	if err := instanceRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read stored instance credentials")
	}

	profileRows, err := s.GetDB().QueryContext(ctx,
		`SELECT resource_id, metadata FROM llm_provider_profile WHERE metadata::text LIKE '%apiKeyCiphertext%' LIMIT $1`, credentialSampleSize)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read stored LLM API keys")
	}
	defer profileRows.Close()
	for profileRows.Next() {
		var (
			resourceID string
			metadata   []byte
		)
		if err := profileRows.Scan(&resourceID, &metadata); err != nil {
			return nil, errors.Wrap(err, "failed to scan a stored LLM profile")
		}
		profile := &storepb.LlmProviderProfile{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(metadata, profile); err != nil {
			continue
		}
		if profile.GetApiKeyCiphertext() != "" {
			candidates = append(candidates, credentialCandidate{
				ciphertext: profile.GetApiKeyCiphertext(),
				aad:        llmProfileAPIKeyAAD(resourceID),
			})
		}
	}
	if err := profileRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read stored LLM API keys")
	}
	return candidates, nil
}

// checkCipherAgainstCandidates decides whether a data key belongs to this
// deployment: no stored credential yet means nothing to prove, and one credential
// it can open proves it. Requiring every candidate to open would turn a single
// damaged row into a startup outage, which is the running server's per-row problem
// rather than the key's.
func checkCipherAgainstCandidates(cipher *crypto.Cipher, candidates []credentialCandidate) error {
	if len(candidates) == 0 {
		return nil
	}
	for _, candidate := range candidates {
		if _, err := cipher.DecryptWithAAD(candidate.ciphertext, candidate.aad); err == nil {
			return nil
		}
	}
	return errors.Errorf("the credential encryption key opens none of the %d stored credentials: the ENCRYPTION_KEY setting does not belong to this deployment, so restore it, or clear the stored credentials and enter them again", len(candidates))
}

// unwrapDataKey returns the credential key from its stored form: the bare base64
// of 32 random bytes, or a v1 ciphertext under current or one of previous.
func unwrapDataKey(stored string, current []byte, previous [][]byte) (*dataKey, error) {
	if !crypto.IsCiphertext(stored) {
		key, err := base64.StdEncoding.DecodeString(stored)
		if err != nil {
			return nil, errors.Wrap(err, "the credential encryption key is neither a wrapped key nor base64")
		}
		if len(key) != crypto.KeySize {
			return nil, errors.Errorf("the credential encryption key must be %d bytes, got %d", crypto.KeySize, len(key))
		}
		return &dataKey{key: key}, nil
	}

	if current == nil && len(previous) == 0 {
		return nil, errors.New("the credential encryption key is wrapped with a key-encryption key, but none is configured")
	}
	if current != nil {
		if key, err := openDataKey(stored, current); err == nil {
			return &dataKey{key: key, wrappedByCurrent: true}, nil
		}
	}
	for _, kek := range previous {
		if key, err := openDataKey(stored, kek); err == nil {
			return &dataKey{key: key}, nil
		}
	}
	return nil, errors.New("no configured key-encryption key decrypts the credential encryption key")
}

// openDataKey opens a wrapped credential key and checks its length.
func openDataKey(stored string, kek []byte) ([]byte, error) {
	kekCipher, err := crypto.NewCipher(kek)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build the key-encryption cipher")
	}
	plaintext, err := kekCipher.Decrypt(stored)
	if err != nil {
		return nil, err
	}
	key := []byte(plaintext)
	if len(key) != crypto.KeySize {
		return nil, errors.Errorf("the unwrapped credential encryption key must be %d bytes, got %d", crypto.KeySize, len(key))
	}
	return key, nil
}
