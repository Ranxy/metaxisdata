package report

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/store"
)

// A public link token is 256 bits of randomness rendered as base64url, and the
// store sees only its digest. The fingerprint is display metadata derived from
// that digest, never a prefix of the token itself.
func TestNewShareLinkTokenIsRandomAndFingerprinted(t *testing.T) {
	t.Parallel()

	first, firstHash, firstFingerprint, err := NewShareLinkToken()
	require.NoError(t, err)
	second, secondHash, _, err := NewShareLinkToken()
	require.NoError(t, err)

	require.NotEqual(t, first, second, "two links must not share a token")
	raw, err := base64.RawURLEncoding.DecodeString(first)
	require.NoError(t, err)
	require.Len(t, raw, ShareLinkTokenBytes)
	require.Len(t, firstHash, 32)
	require.Equal(t, firstHash, ShareLinkTokenHash(first))
	require.NotEqual(t, firstHash, secondHash)

	require.Len(t, firstFingerprint, shareLinkFingerprintHex)
	require.NotContains(t, first, firstFingerprint, "the fingerprint is not a token prefix")
}

func TestShareLinkFingerprintHandlesShortDigests(t *testing.T) {
	t.Parallel()

	require.Equal(t, "ab", ShareLinkFingerprint([]byte{0xab}))
	require.Equal(t, "abcd", ShareLinkFingerprint([]byte{0xab, 0xcd}))
}

// The anonymous read gate has one answer for metadata, content and the page:
// only a live link to a READY, non-deleted report in a workspace that allows
// public links may resolve.
func TestPublicLinkReachable(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ready := now.Add(-time.Hour)
	expiresLater := now.Add(time.Hour)
	expiresNow := now
	expiresBefore := now.Add(-time.Hour)
	revoked := now.Add(-time.Minute)
	deleted := now.Add(-time.Minute)

	liveReport := &store.ReportMessage{ReadyAt: &ready}
	liveLink := &store.ReportShareLinkMessage{ExpiresAt: &expiresLater}

	cases := []struct {
		name     string
		message  *store.ReportMessage
		link     *store.ReportShareLinkMessage
		enabled  bool
		expected bool
	}{
		{"a live link to a ready report", liveReport, liveLink, true, true},
		{"a link that does not expire", liveReport, &store.ReportShareLinkMessage{}, true, true},
		{"a revoked link", liveReport, &store.ReportShareLinkMessage{RevokedAt: &revoked}, true, false},
		{"an expired link", liveReport, &store.ReportShareLinkMessage{ExpiresAt: &expiresBefore}, true, false},
		{"a link expiring now", liveReport, &store.ReportShareLinkMessage{ExpiresAt: &expiresNow}, true, false},
		{"a report that is not ready", &store.ReportMessage{}, liveLink, true, false},
		{"a deleted report", &store.ReportMessage{ReadyAt: &ready, DeletedAt: &deleted}, liveLink, true, false},
		{"a workspace with public links off", liveReport, liveLink, false, false},
		{"a missing report", nil, liveLink, true, false},
		{"a missing link", liveReport, nil, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.expected, PublicLinkReachable(tc.message, tc.link, tc.enabled, now))
		})
	}
}
