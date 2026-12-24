package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// User.email_generated and password_set are output-only state the client needs:
// the placeholder address lets the profile page ask for a real one, and the
// "password not set yet" flag lets the account page offer a first password. Both
// must survive the conversion from the stored row.
func TestConvertToUserCarriesOAuthState(t *testing.T) {
	t.Parallel()

	user := &store.UserMessage{
		ID:             7,
		Email:          "oauth-feishu-abc@users.metaxisdata.invalid",
		Name:           "Alice",
		Type:           storepb.PrincipalType_END_USER,
		Profile:        &storepb.UserProfile{},
		EmailGenerated: true,
		PasswordSet:    false,
	}
	converted := convertToUser(user)
	require.True(t, converted.GetEmailGenerated())
	require.False(t, converted.GetPasswordSet())

	user.EmailGenerated = false
	user.PasswordSet = true
	converted = convertToUser(user)
	require.False(t, converted.GetEmailGenerated())
	require.True(t, converted.GetPasswordSet())

	// The profile being nil must not panic conversion (a store row always carries
	// one, but a newly built message may not).
	require.NotNil(t, convertToUser(&store.UserMessage{ID: 8, Type: storepb.PrincipalType_END_USER}))
}

// Changing an email needs metaxisdata.users.update, except replacing a generated
// OAuth placeholder: the account has no real address yet, so its owner may set one
// themselves without an administrator.
func TestEmailChangeRequiresUpdatePermission(t *testing.T) {
	t.Parallel()

	placeholder := &store.UserMessage{EmailGenerated: true}
	realEmail := &store.UserMessage{EmailGenerated: false}
	require.False(t, emailChangeRequiresUpdatePermission(true, placeholder), "the owner may replace a placeholder")
	require.True(t, emailChangeRequiresUpdatePermission(true, realEmail), "a real address stays administrative")
	require.True(t, emailChangeRequiresUpdatePermission(false, placeholder), "an administrator changing another user needs the permission")
	require.True(t, emailChangeRequiresUpdatePermission(false, realEmail))
}

// A user with password_set=false has never chosen a password (the stored hash is a
// random placeholder), so setting the first one must not demand a current
// password. A real password change by its owner still has to prove the current one;
// an administrator is never asked for it.
func TestCurrentPasswordRequired(t *testing.T) {
	t.Parallel()

	noPassword := &store.UserMessage{PasswordSet: false}
	hasPassword := &store.UserMessage{PasswordSet: true}
	require.False(t, currentPasswordRequired(true, noPassword), "setting the first password skips the proof")
	require.True(t, currentPasswordRequired(true, hasPassword), "changing an existing own password proves it")
	require.False(t, currentPasswordRequired(false, noPassword), "an administrator setting another user's password does not need the current one")
	require.False(t, currentPasswordRequired(false, hasPassword))
}
