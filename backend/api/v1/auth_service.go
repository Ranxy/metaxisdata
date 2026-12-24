package v1

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"

	"github.com/pkg/errors"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/api/auth"
	"github.com/Ranxy/metaxisdata/backend/api/oauth"
	"github.com/Ranxy/metaxisdata/backend/component/audit"

	"github.com/Ranxy/metaxisdata/backend/config"
	"github.com/Ranxy/metaxisdata/backend/store"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

var (
	invalidUserOrPasswordError = connect.NewError(connect.CodeUnauthenticated, errors.Errorf("the email or password is not valid"))

	// dummyPasswordHash is compared when the email is unknown so the login path
	// costs the same whether or not the account exists. It hashes a fixed,
	// unguessable string at the default bcrypt cost.
	dummyPasswordHash = sync.OnceValues(func() ([]byte, error) {
		return bcrypt.GenerateFromPassword([]byte("metaxisdata-timing-equalizer"), bcrypt.DefaultCost)
	})
)

// AuthService implements the auth service.
type AuthService struct {
	v1connect.UnimplementedAuthServiceHandler
	store    *store.Store
	secret   string
	profile  *config.Profile
	stateCfg *state.State
	// oauth is the slice of the store the OAuth sign-in paths use, so their tests
	// can substitute a fake without a database. In production it is the store
	// itself; nil means "use store".
	oauth oauthStore
	// now is the clock the OAuth handlers read. In production it is time.Now.
	now func() time.Time
}

// NewAuthService creates a new AuthService.
func NewAuthService(store *store.Store, secret string, profile *config.Profile, stateCfg *state.State) *AuthService {
	return &AuthService{
		store:    store,
		secret:   secret,
		profile:  profile,
		stateCfg: stateCfg,
		oauth:    store,
		now:      time.Now,
	}
}

// Login is the password sign-in method.
func (s *AuthService) Login(ctx context.Context, req *connect.Request[v1pb.LoginRequest]) (*connect.Response[v1pb.LoginResponse], error) {
	request := req.Msg

	response := &v1pb.LoginResponse{}
	resp := connect.NewResponse(response)
	// The source is the resolved client address, not the TCP peer: behind a
	// proxy the peer is the proxy for every caller, which would let one client
	// lock every account and would collapse all sources onto one budget. The
	// same resolver the audit ledger uses keeps the two from disagreeing.
	source := audit.BuildRequestMetadata(req.Header(), req.Peer().Addr, s.profile.TrustedProxies).GetIp()
	if s.stateCfg.LoginLimiter.Blocked(request.Email, source, time.Now()) {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.Errorf("too many failed login attempts, try again later"))
	}
	loginUser, err := s.getAndVerifyUser(ctx, request)
	if err != nil {
		s.stateCfg.LoginLimiter.RecordFailure(request.Email, source, time.Now())
		return nil, err
	}
	s.stateCfg.LoginLimiter.ResetAccount(request.Email)
	// Reset password restriction only works for end user with email & password login.
	response.RequireResetPassword = s.needResetPassword(ctx, loginUser)

	if loginUser.MemberDeleted {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.Errorf("user has been deactivated by administrators"))
	}

	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to find workspace setting, error"))
	}
	isWorkspaceAdmin, err := isUserWorkspaceAdmin(ctx, s.store, loginUser)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to check user roles, error"))
	}
	// disallow_password_signin covers every principal that authenticates with a
	// password-style credential. A service account signs in with its access
	// key, so exempting it was a policy bypass.
	if !isWorkspaceAdmin && setting.DisallowPasswordSignin {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.Errorf("password signin is disallowed"))
	}
	if !isWorkspaceAdmin && loginUser.Type == storepb.PrincipalType_END_USER {
		// Check domain restriction for end users.
		if err := validateEmailWithDomains(ctx, s.store, loginUser.Email, false); err != nil {
			return nil, err
		}
	}

	tokenDuration := auth.GetTokenDuration()

	var loginToken string
	switch loginUser.Type {
	case storepb.PrincipalType_END_USER:
		var token string
		var err error
		if response.RequireResetPassword {
			// The password policy requires a rotation, so the token only
			// authorizes the rotation itself instead of the whole API.
			token, err = auth.GenerateRestrictedAccessToken(loginUser.Name, loginUser.ID, s.profile.Mode, s.secret, tokenDuration, auth.TokenRestrictionResetPassword)
		} else {
			token, err = auth.GenerateAccessToken(loginUser.Name, loginUser.ID, s.profile.Mode, s.secret, tokenDuration)
		}
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate API access token"))
		}
		loginToken = token
	case storepb.PrincipalType_SERVICE_ACCOUNT:
		token, err := auth.GenerateAPIToken(loginUser.Name, loginUser.ID, s.profile.Mode, s.secret)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate API access token"))
		}
		loginToken = token
	default:
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.Errorf("user type %s cannot login", loginUser.Type))
	}

	// A web login carries the token in an HttpOnly cookie only. Echoing it in
	// the response body as well would let any script that reads the response
	// recover it, which defeats the point of HttpOnly.
	if !request.Web {
		response.Token = loginToken
	}

	if request.Web {
		// Only allow end users to use web login, not service accounts.
		if loginUser.Type != storepb.PrincipalType_END_USER {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.Errorf("only users can use web login"))
		}

		// A forced password reset gets no refresh token: its access token is
		// restricted to the rotation itself, and a refreshable session would be a
		// way to outlive the policy that forced it.
		if !response.RequireResetPassword {
			if err := s.setWebRefreshCookie(ctx, resp.Header(), loginUser); err != nil {
				return nil, err
			}
		}
		resp.Header().Add("Set-Cookie", auth.GetTokenCookie(ctx, s.store, loginToken).String())
	}

	// Stamp the login time with a targeted JSONB write instead of rewriting the
	// whole profile column: the row this request holds may already be stale, and
	// a rewrite would undo the password change time an adopted account carries,
	// which is what retires the previous holder's sessions.
	if err := s.store.RecordLastLogin(ctx, loginUser, time.Now()); err != nil {
		slog.Error("failed to update user profile", log.WithError(err), slog.Int("user_id", loginUser.ID))
	}

	// The response reports the login this request just recorded. The profile is
	// cloned so the entry the store caches is never mutated in place.
	responseUser := *loginUser
	responseUser.Profile = profileWithLastLogin(loginUser.Profile)
	response.User = convertToUser(&responseUser)

	return resp, nil
}

// randomPasswordHash hashes a password nobody ever learns. An account that signs
// in through an identity provider still needs a hash in the column, and adopting
// an account replaces the password its previous holder knew with exactly this, so
// that password stops working along with the sessions it authorized.
func randomPasswordHash() (string, error) {
	password, err := common.RandomString(20)
	if err != nil {
		return "", errors.Errorf("failed to generate a random password")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", errors.Errorf("failed to generate password hash")
	}
	return string(hash), nil
}

// profileWithLastLogin returns a copy of the current profile with
// LastLoginTime set to now. Copying keeps the caller from mutating the profile
// the store caches, and patching the whole profile as a clone preserves every
// other field instead of replacing the column with just the fields named here.
func profileWithLastLogin(current *storepb.UserProfile) *storepb.UserProfile {
	profile := proto.CloneOf(current)
	if profile == nil {
		profile = &storepb.UserProfile{}
	}
	profile.LastLoginTime = timestamppb.Now()
	return profile
}

func (s *AuthService) needResetPassword(ctx context.Context, user *store.UserMessage) bool {
	// Reset password restriction only works for end user with email & password login.
	if user.Type != storepb.PrincipalType_END_USER {
		return false
	}

	passwordRestriction, err := s.store.GetPasswordRestrictionSetting(ctx)
	if err != nil {
		slog.Error("failed to get password restriction", log.WithError(err))
		return false
	}

	if user.Profile.LastLoginTime == nil {
		if !passwordRestriction.RequireResetPasswordForFirstLogin {
			return false
		}
		count, err := s.store.CountUsers(ctx, storepb.PrincipalType_END_USER)
		if err != nil {
			slog.Error("failed to count end users", log.WithError(err))
			return false
		}
		// The 1st workspace admin login don't need to reset the password
		return count > 1
	}

	if passwordRestriction.PasswordRotation != nil {
		lastChangePasswordTime := user.CreatedAt
		if user.Profile.LastChangePasswordTime != nil {
			lastChangePasswordTime = user.Profile.LastChangePasswordTime.AsTime()
		}
		if lastChangePasswordTime.Add(passwordRestriction.PasswordRotation.AsDuration()).Before(time.Now()) {
			return true
		}
	}

	return false
}

// Logout is the auth logout method.
func (s *AuthService) Logout(ctx context.Context, req *connect.Request[v1pb.LogoutRequest]) (*connect.Response[emptypb.Empty], error) {
	accessTokenStr, err := auth.GetTokenFromHeaders(req.Header())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}
	// Only a token this server actually issued may be revoked. Without this check
	// an unauthenticated caller could flood the revocation records with forged
	// strings. The audience is deliberately not checked: an MCP token carries the
	// MCP endpoint's resource identifier as its audience, and revoking one has to
	// work, or a leaked MCP token would have no self-service remedy at all.
	identity, err := auth.VerifyAccessTokenProvenance(accessTokenStr, s.secret)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.Errorf("invalid access token"))
	}
	// Every token this server signs carries a jti, and it is what the revocation
	// record is keyed by. Refusing here keeps a logout from reporting success
	// without a record that Resolve can act on.
	if identity.TokenID == "" {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("access token carries no revocable token id"))
	}
	// The record is persistent, keyed by the token's jti and kept only until the
	// token's own expiry, so a caller cannot evict it by logging in and out and
	// another replica refuses the token too. The cache makes this process refuse
	// it immediately instead of on the next table read.
	if err := s.store.RevokeToken(ctx, identity.TokenID, identity.ExpiresAt); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to revoke the access token"))
	}
	s.stateCfg.TokenRevocationCache.Revoke(identity.TokenID, time.Now())

	// A token that names the client it was issued to can retire what could replace
	// it, so the logout is not undone by a rotation a moment later. Without that,
	// the client would rotate and the logout would amount to nothing. The rows are
	// kept (revoked, not deleted) so the connected-apps page can show what the
	// logout ended.
	//
	// An MCP token names a registration, which is the app itself: every grant that
	// client holds for the user ends. A CLI token names a session, which is one
	// device: only its own grant ends, or signing out on one machine would sign the
	// user out of every other one.
	if identity.ClientID != "" {
		now := time.Now()
		revokedBy := identity.UserID
		if identity.ClientID == oauth.CLIClientID && identity.GrantID != 0 {
			if _, err := s.store.RevokeOAuthGrant(ctx, identity.GrantID, now, &revokedBy); err != nil {
				slog.Error("failed to revoke a logged-out CLI session", log.WithError(err))
			} else {
				// Marked after the write commits, so this replica refuses the
				// session's tokens immediately instead of after the next read.
				s.stateCfg.GrantRevocationCache.Revoke(strconv.FormatInt(identity.GrantID, 10), now)
			}
		} else {
			grantIDs, err := s.store.RevokeOAuthGrantsByUserAndClient(ctx, identity.UserID, identity.ClientID, now, &revokedBy)
			if err != nil {
				// The access token is already revoked, which is the primary action,
				// so a failure here is logged rather than reported as a failed logout.
				slog.Error("failed to revoke the OAuth grants of a logged-out client", log.WithError(err))
			}
			// The cache is marked after the write commits, so this replica refuses the
			// grants immediately instead of after the next table read.
			for _, grantID := range grantIDs {
				s.stateCfg.GrantRevocationCache.Revoke(strconv.FormatInt(grantID, 10), now)
			}
		}
	}
	// The web session's refresh cookie is a credential of its own: logging out
	// must delete the row it stands for, not merely stop sending the cookie.
	if refreshToken := auth.GetRefreshTokenFromCookie(req.Header()); refreshToken != "" {
		if err := s.store.DeleteWebRefreshToken(ctx, auth.HashToken(refreshToken)); err != nil {
			slog.Error("failed to delete the web refresh token on logout", log.WithError(err))
		}
	}

	resp := connect.NewResponse(&emptypb.Empty{})

	// Both cookies are cleared: a browser that only dropped the access cookie
	// would keep presenting the refresh cookie on the next visit.
	resp.Header().Add("Set-Cookie", auth.GetTokenCookie(ctx, s.store, "").String())
	resp.Header().Add("Set-Cookie", auth.GetRefreshTokenCookie(ctx, s.store, "", time.Time{}).String())
	return resp, nil
}

func (s *AuthService) getAndVerifyUser(ctx context.Context, request *v1pb.LoginRequest) (*store.UserMessage, error) {
	user, err := s.store.GetUserByEmail(ctx, request.Email)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to get user by email %q", request.Email))
	}
	if user == nil {
		// Still spend the bcrypt time of a real comparison: otherwise the
		// response time tells an attacker which emails exist.
		if hash, err := dummyPasswordHash(); err == nil {
			_ = bcrypt.CompareHashAndPassword(hash, []byte(request.Password))
		}
		return nil, invalidUserOrPasswordError
	}
	// Compare the stored hashed password, with the hashed version of the password that was received.
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)); err != nil {
		// If the two passwords don't match, return a 401 status.
		return nil, invalidUserOrPasswordError
	}
	return user, nil
}

// syncUserGroups syncs the user groups with the given groups.
// The given groups are the groups that the user belongs to in the identity provider.
// Supported groups format: ["group1", "group2", ...], ["dev.example.com", ...]
func (s *AuthService) syncUserGroups(ctx context.Context, user *store.UserMessage, groups []string) error {
	stores := s.oauthStore()
	groupMessageList, err := stores.ListGroups(ctx, &store.FindGroupMessage{})
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list groups"))
	}

	for _, groupMessage := range groupMessageList {
		var isMember bool
		for _, group := range groups {
			// Only the group's resource identifier is matched. The title is a
			// mutable label an admin can set to anything, so it must not decide
			// who inherits the role the group carries.
			if groupMessage.Email == group {
				isMember = true
				break
			}
		}
		var isGroupMember bool
		for _, member := range groupMessage.Payload.Members {
			if member.Member == common.FormatUserUID(user.ID) {
				isGroupMember = true
				break
			}
		}
		if isMember != isGroupMember {
			// The list came out of the group cache, so the mutation has to happen on
			// a copy: writing through it would leave the cache claiming a membership
			// the database does not have if the update below fails, and a concurrent
			// reader would see the state before the commit.
			payload, ok := proto.Clone(groupMessage.Payload).(*storepb.GroupPayload)
			if !ok {
				return connect.NewError(connect.CodeInternal, errors.Errorf("failed to clone the payload of group %q", groupMessage.Email))
			}
			if isMember {
				// Add the user to the group.
				payload.Members = append(payload.Members, &storepb.GroupMember{
					Role:   storepb.GroupMember_MEMBER,
					Member: common.FormatUserUID(user.ID),
				})
			} else {
				// Remove the user from the group.
				payload.Members = slices.DeleteFunc(payload.Members, func(member *storepb.GroupMember) bool {
					return member.Member == common.FormatUserUID(user.ID)
				})
			}
			if _, err := stores.UpdateGroup(ctx, groupMessage.Email, &store.UpdateGroupMessage{
				Payload: payload,
			}); err != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to update group %q", groupMessage.Email))
			}
		}
	}

	return nil
}
