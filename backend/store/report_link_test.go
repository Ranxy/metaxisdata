package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A public link is live until it is revoked or its expiration passes; a nil
// expiration is an unexpiring link, not a missing one.
func TestReportShareLinkActive(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	before := now.Add(-time.Minute)
	after := now.Add(time.Minute)

	require.False(t, (*ReportShareLinkMessage)(nil).Active(now), "a missing link is not live")
	require.True(t, (&ReportShareLinkMessage{}).Active(now), "no expiration means no expiry")
	require.True(t, (&ReportShareLinkMessage{ExpiresAt: &after}).Active(now))
	require.False(t, (&ReportShareLinkMessage{ExpiresAt: &now}).Active(now), "the expiration instant itself is closed")
	require.False(t, (&ReportShareLinkMessage{ExpiresAt: &before}).Active(now))
	require.False(t, (&ReportShareLinkMessage{ExpiresAt: &after, RevokedAt: &before}).Active(now))
}
