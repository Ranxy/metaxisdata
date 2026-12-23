package v1

import (
	"context"
	"net/http"
	"time"

	"connectrpc.com/connect"

	"github.com/Ranxy/metaxisdata/backend/component/audit"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
)

// ThrottleInterceptor bounds the anonymous request rate at the Connect entry for
// the methods whose first real work is a bcrypt comparison or hash. Without it an
// unauthenticated caller reaches Login with an unknown email (which deliberately
// runs a dummy bcrypt comparison to keep the timing flat) or calls CreateUser
// (which hashes a password), and roughly 100 requests a second exhausts the CPU
// for everyone. Login and CreateUser are each counted per source address with a
// global backstop, so one client cannot spend the deployment's CPU and a proxy
// that is not listed as trusted cannot let every client share one budget.
//
// StartOAuth is bounded for a different resource: it is anonymous and writes one
// pending flow into a bounded store, so an unlimited caller fills that store and
// every user who is mid-sign-in loses their flow. It is also the gate in front of
// the identity provider's token endpoint, which a login cannot reach without a
// flow this server started. StartIdentityProviderTest shares the budget because
// it writes into the same store.
//
// CreateUser exempts a signed-in caller, because an administrator may create
// users in bulk and bounding an authenticated principal per user is the general
// rate-limit work (M24). Login does not: it is not a normal signed-in call, and
// every request still spends bcrypt on whoever the address names.
//
// Logout is here because it is the one other anonymous and audited method: it
// writes a ledger row per call, and a token this server signed can be replayed
// against it without limit even though revoking it twice changes nothing. The
// authenticated methods are bounded per principal by PrincipalThrottleInterceptor
// instead.
type ThrottleInterceptor struct {
	stateCfg       *state.State
	trustedProxies []string
}

// NewThrottleInterceptor returns an interceptor reading its budgets from stateCfg.
func NewThrottleInterceptor(stateCfg *state.State, trustedProxies []string) *ThrottleInterceptor {
	return &ThrottleInterceptor{stateCfg: stateCfg, trustedProxies: trustedProxies}
}

func (in *ThrottleInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if err := in.check(ctx, req.Spec().Procedure, req.Header(), req.Peer().Addr, time.Now()); err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

// check applies the budget of procedure. It returns a ConnectRPC error when the
// budget is exhausted.
func (in *ThrottleInterceptor) check(ctx context.Context, procedure string, header http.Header, peerAddr string, now time.Time) error {
	limiter, skipAuthenticated := in.limiterFor(procedure)
	if limiter == nil {
		return nil
	}
	if skipAuthenticated {
		if user, ok := GetUserFromContext(ctx); ok && user != nil {
			return nil
		}
	}
	// The source is the resolved client address, the same one the audit row
	// records, so a caller cannot reset its bucket with a forwarding header.
	source := audit.BuildRequestMetadata(header, peerAddr, in.trustedProxies).GetIp()
	if !limiter.Allow(source, now) {
		return connectThrottled()
	}
	return nil
}

func (*ThrottleInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

// WrapStreamingHandler applies the same budget as the unary path. It used to be a
// pass-through, which left a hole no test could see: an anonymous, audited method
// implemented as a stream would pass the guard (its limiter is in limiterFor) and
// then never be counted at all, writing permanent ledger rows without any bound.
// There is no such method today — the one streaming RPC, ExplainSQL, requires a
// credential and is bounded per principal — so this is the shape being kept
// symmetric rather than a behaviour that changed in production.
func (in *ThrottleInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		if err := in.check(ctx, conn.Spec().Procedure, conn.RequestHeader(), conn.Peer().Addr, time.Now()); err != nil {
			return err
		}
		return next(ctx, conn)
	}
}

// limiterFor returns the budget for a procedure and whether a signed-in caller is
// exempt from it. A nil limiter means the method is not CPU-bound and anonymous.
func (in *ThrottleInterceptor) limiterFor(procedure string) (*state.WindowLimiter, bool) {
	switch procedure {
	case v1connect.AuthServiceLoginProcedure:
		return in.stateCfg.LoginRequestLimiter, false
	case v1connect.AuthServiceRefreshProcedure:
		// Refresh shares the login budget: it is the other anonymous entry point
		// that spends a database round trip on caller-supplied input, and the
		// budget is loose enough that a user with several tabs open is unaffected.
		return in.stateCfg.LoginRequestLimiter, false
	case v1connect.AuthServiceExchangeRefreshTokenProcedure:
		// The CLI's refresh path is the same anonymous, hash-lookup-shaped entry
		// point as Refresh, so it shares the same budget: one caller cannot spend
		// the deployment's database on guessed token hashes.
		return in.stateCfg.LoginRequestLimiter, false
	case v1connect.UserServiceCreateUserProcedure:
		return in.stateCfg.CreateUserRequestLimiter, true
	case v1connect.AuthServiceLogoutProcedure:
		// Logout is anonymous, audited and idempotent: a caller holding one valid
		// token can replay it, and each replay writes a permanent ledger row even
		// though the revocation itself is a no-op. It spends no bcrypt and writes
		// no new revocation record, so it gets its own budget rather than
		// consuming Login's.
		return in.stateCfg.LogoutRequestLimiter, false
	case v1connect.AuthServiceCreateDeviceLoginProcedure:
		// The budget for this one used to live inside the handler, which let an
		// unauthenticated caller write a permanent ledger row per refused request:
		// the audit interceptor wraps the handler, so a refusal it produced was
		// still recorded, and nothing bounded the request rate. On the chain the
		// refusal happens before the audit interceptor and leaves no row.
		return in.stateCfg.DeviceLoginLimiter, false
	case v1connect.AuthServiceStartOAuthProcedure, v1connect.IdentityProviderServiceStartIdentityProviderTestProcedure:
		// Cheap for the server, but each call writes one flow into the bounded
		// store that in-flight OAuth flows occupy, and it is the only way to reach
		// the identity provider's token endpoint. It is never a normal signed-in
		// call, so the budget applies to a caller that presents one too.
		return in.stateCfg.OAuthStartRequestLimiter, false
	case v1connect.AuthServiceCompleteOAuthProcedure:
		// The callback half of the OAuth flow is anonymous, audited, and spends an
		// outbound call to the identity provider plus a database write. It shares
		// the OAuth start budget, so one source cannot spin up flows and complete
		// them without bound.
		return in.stateCfg.OAuthStartRequestLimiter, false
	case v1connect.AuthServiceCreateAccountFromOAuthProcedure:
		// Anonymous, audited account creation: it hashes a placeholder password and
		// writes a principal, exactly the profile CreateUser is bounded for.
		return in.stateCfg.CreateUserRequestLimiter, false
	case v1connect.ReportServiceGetSharedReportProcedure, v1connect.ReportServiceGetSharedReportContentProcedure:
		// The anonymous public-link reads. A token is a bearer capability, so the
		// source budget is the only bound before the token is even parsed; the
		// handler adds a second, per-token budget after hashing it. The two
		// dimensions cover different abuse: one client with many tokens, and one
		// leaked token from many clients.
		return in.stateCfg.ReportShareRequestLimiter, false
	default:
		return nil, false
	}
}
