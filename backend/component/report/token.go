package report

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// ShareLinkTokenBytes is the entropy of a public link token. 32 bytes is the
	// 256-bit minimum the design asks for; base64url renders it in 43 characters.
	ShareLinkTokenBytes = 32
	// MaxShareLinkLifetime bounds the expiration an owner may request. A link has
	// no lifetime when none is requested; this only caps an explicit one.
	MaxShareLinkLifetime = 365 * 24 * time.Hour
	// shareLinkFingerprintHex is how many hex characters of the digest the
	// display fingerprint shows. It identifies a link in the UI and in a ledger
	// without being a usable prefix of the token.
	shareLinkFingerprintHex = 6
)

// NewShareLinkToken mints one public link token. It returns the plaintext token
// (shown once, never stored), the digest the store indexes, and the short
// fingerprint the owner and audit rows see.
func NewShareLinkToken() (token string, hash []byte, fingerprint string, err error) {
	raw := make([]byte, ShareLinkTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, "", errors.Wrap(err, "failed to generate the share link token")
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	hash = ShareLinkTokenHash(token)
	return token, hash, ShareLinkFingerprint(hash), nil
}

// ShareLinkTokenHash is the digest of a presented token. It is a plain SHA-256
// over the token bytes: the token is already 256 bits of randomness, so the
// digest is not a password hash and does not need a work factor.
func ShareLinkTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// ShareLinkFingerprint renders the short display value of a token digest.
func ShareLinkFingerprint(hash []byte) string {
	encoded := hex.EncodeToString(hash)
	if len(encoded) <= shareLinkFingerprintHex {
		return encoded
	}
	return encoded[:shareLinkFingerprintHex]
}

// PublicLinkReachable is the whole anonymous read gate: the link is live, the
// report is READY and not deleted, and the workspace has public links switched
// on. It is one function so the metadata read, the content read and the page
// cannot answer differently.
func PublicLinkReachable(message *store.ReportMessage, link *store.ReportShareLinkMessage, publicLinksEnabled bool, now time.Time) bool {
	if message == nil || message.ReadyAt == nil || message.DeletedAt != nil {
		return false
	}
	if !publicLinksEnabled {
		return false
	}
	return link.Active(now)
}
