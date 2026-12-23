package v1

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The budgets are the state package's constants; they are repeated here so a
// silent change to them shows up as a failing test rather than passing either
// way.
const (
	testLoginSourceBudget      = 120
	testCreateUserSourceBudget = 20
	testOAuthStartSourceBudget = 120
)

func newTestThrottleInterceptor(t *testing.T, trustedProxies []string) *ThrottleInterceptor {
	t.Helper()
	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	return NewThrottleInterceptor(stateCfg, trustedProxies)
}

func requireResourceExhausted(t *testing.T, err error) {
	t.Helper()
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeResourceExhausted, connectErr.Code(), "unexpected error: %v", err)
}

// allow runs check exactly count times and returns the first error, so a test can
// show that a budget allows up to its limit and refuses after it.
func allow(t *testing.T, interceptor *ThrottleInterceptor, count int, procedure string, header http.Header, peer string, now time.Time) error {
	t.Helper()
	var err error
	for range count {
		if err = interceptor.check(context.Background(), procedure, header, peer, now); err != nil {
			return err
		}
	}
	return nil
}

// TestThrottleInterceptorLoginBudget pins that anonymous Login is bounded per
// source: the 31st request from one address in the window is refused, while
// another address still gets its own budget.
func TestThrottleInterceptorLoginBudget(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	now := time.Now()

	require.NoError(t, allow(t, interceptor, testLoginSourceBudget, v1connect.AuthServiceLoginProcedure, http.Header{}, "203.0.113.5:4040", now))
	requireResourceExhausted(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, http.Header{}, "203.0.113.5:4040", now))
	require.NoError(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, http.Header{}, "198.51.100.9:4040", now))
}

// TestThrottleInterceptorCreateUserBudget pins that anonymous signup, which
// hashes a password, has its own smaller budget.
func TestThrottleInterceptorCreateUserBudget(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	now := time.Now()

	require.NoError(t, allow(t, interceptor, testCreateUserSourceBudget, v1connect.UserServiceCreateUserProcedure, http.Header{}, "203.0.113.5:4040", now))
	requireResourceExhausted(t, interceptor.check(context.Background(), v1connect.UserServiceCreateUserProcedure, http.Header{}, "203.0.113.5:4040", now))
}

// TestThrottleInterceptorOAuthStartBudget pins that the OAuth start methods are
// bounded too: each call writes one pending flow into a bounded store, so without
// a budget a caller evicts the flow of users who are mid-sign-in, and it is the
// only way to reach the identity provider's token endpoint.
func TestThrottleInterceptorOAuthStartBudget(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	now := time.Now()
	procedure := v1connect.AuthServiceStartOAuthProcedure

	require.NoError(t, allow(t, interceptor, testOAuthStartSourceBudget, procedure, http.Header{}, "203.0.113.5:4040", now))
	requireResourceExhausted(t, interceptor.check(context.Background(), procedure, http.Header{}, "203.0.113.5:4040", now))
	require.NoError(t, interceptor.check(context.Background(), procedure, http.Header{}, "198.51.100.9:4040", now))

	// It has a budget of its own rather than the Login one. The two carry the same
	// numbers — one sign-in flow is one flow plus one login — so only the identity of
	// the limiter distinguishes them, and the behavioural assertions above cannot.
	startLimiter, startExempt := interceptor.limiterFor(procedure)
	require.False(t, startExempt, "starting a flow is never a normal signed-in call")
	require.Same(t, interceptor.stateCfg.OAuthStartRequestLimiter, startLimiter)
	loginLimiter, _ := interceptor.limiterFor(v1connect.AuthServiceLoginProcedure)
	require.NotSame(t, loginLimiter, startLimiter, "an OAuth login must not spend the budget of the flow it was started with")

	// StartIdentityProviderTest writes into the same pending flow store and shares
	// its budget.
	testLimiter, testExempt := interceptor.limiterFor(v1connect.IdentityProviderServiceStartIdentityProviderTestProcedure)
	require.False(t, testExempt)
	require.Same(t, interceptor.stateCfg.OAuthStartRequestLimiter, testLimiter)
}

// TestThrottleInterceptorExemptsAuthenticatedCreateUserButNotLogin pins the one
// difference between the two budgets: an administrator may create users in bulk,
// but Login is never a normal signed-in call and every request still spends
// bcrypt, so presenting a credential does not buy an unbounded mint/logout loop.
func TestThrottleInterceptorExemptsAuthenticatedCreateUserButNotLogin(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7, Email: "admin@example.com"})
	now := time.Now()

	// CreateUser: a signed-in caller is exempt, so far more than the budget is fine.
	for range testCreateUserSourceBudget * 3 {
		require.NoError(t, interceptor.check(ctx, v1connect.UserServiceCreateUserProcedure, http.Header{}, "203.0.113.5:4040", now))
	}
	// Login: the budget applies even with a credential.
	require.NoError(t, allow(t, interceptor, testLoginSourceBudget, v1connect.AuthServiceLoginProcedure, http.Header{}, "203.0.113.5:4040", now))
	requireResourceExhausted(t, interceptor.check(ctx, v1connect.AuthServiceLoginProcedure, http.Header{}, "203.0.113.5:4040", now))
}

// TestThrottleInterceptorIgnoresUnrelatedProcedures pins that the interceptor is
// a no-op for every method that is not CPU-bound and anonymous.
func TestThrottleInterceptorIgnoresUnrelatedProcedures(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	now := time.Now()

	for range testLoginSourceBudget * 3 {
		require.NoError(t, interceptor.check(context.Background(), "/metaxisdata.v1.InstanceService/ListInstances", http.Header{}, "203.0.113.5:4040", now))
	}
}

// TestThrottleInterceptorKeysOnTheResolvedClientAddress pins the M1/M3 contract:
// the bucket follows the address the audit ledger would record, not the bare TCP
// peer and not whatever the client prepended to X-Forwarded-For.
func TestThrottleInterceptorKeysOnTheResolvedClientAddress(t *testing.T) {
	t.Parallel()

	now := time.Now()

	t.Run("a trusted proxy's forwarded address is the key", func(t *testing.T) {
		t.Parallel()

		interceptor := newTestThrottleInterceptor(t, []string{"10.0.0.1"})
		header := http.Header{}
		header.Set("X-Forwarded-For", "9.9.9.9, 198.51.100.7")

		require.NoError(t, allow(t, interceptor, testLoginSourceBudget, v1connect.AuthServiceLoginProcedure, header, "10.0.0.1:5000", now))
		requireResourceExhausted(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, header, "10.0.0.1:5000", now))

		// A different real client behind the same proxy has its own budget, and
		// the forged leftmost entry the first client sent changes nothing.
		other := http.Header{}
		other.Set("X-Forwarded-For", "9.9.9.9, 198.51.100.8")
		require.NoError(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, other, "10.0.0.1:5000", now))
	})

	t.Run("an untrusted peer's forwarded header cannot rotate the key", func(t *testing.T) {
		t.Parallel()

		interceptor := newTestThrottleInterceptor(t, []string{"10.0.0.1"})
		for i := range testLoginSourceBudget {
			header := http.Header{}
			header.Set("X-Forwarded-For", fmt.Sprintf("9.9.9.%d", i+1))
			require.NoError(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, header, "203.0.113.5:4040", now))
		}
		header := http.Header{}
		header.Set("X-Forwarded-For", "9.9.9.250")
		requireResourceExhausted(t, interceptor.check(context.Background(), v1connect.AuthServiceLoginProcedure, header, "203.0.113.5:4040", now))
	})
}

// stubAuthService answers Login without touching the store, so the test can
// exercise the interceptor as Connect runs it rather than calling check directly.
type stubAuthService struct {
	v1connect.UnimplementedAuthServiceHandler
}

func (stubAuthService) Login(context.Context, *connect.Request[v1pb.LoginRequest]) (*connect.Response[v1pb.LoginResponse], error) {
	return connect.NewResponse(&v1pb.LoginResponse{}), nil
}

// TestThrottleInterceptorRunsInTheConnectChain pins the wiring: the interceptor is
// what Connect applies to the procedure, with the peer address the transport
// reports, and the budget answer arrives as a ConnectRPC error — not merely that
// check() would refuse if it were called.
func TestThrottleInterceptorRunsInTheConnectChain(t *testing.T) {
	t.Parallel()

	stateCfg, err := state.New(nil)
	require.NoError(t, err)

	path, handler := v1connect.NewAuthServiceHandler(
		stubAuthService{},
		connect.WithInterceptors(NewThrottleInterceptor(stateCfg, nil)),
	)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := v1connect.NewAuthServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	for i := range testLoginSourceBudget {
		_, err := client.Login(ctx, connect.NewRequest(&v1pb.LoginRequest{Email: "nobody@example.com", Password: "x"}))
		require.NoError(t, err, "request %d is inside the budget", i+1)
	}
	_, err = client.Login(ctx, connect.NewRequest(&v1pb.LoginRequest{Email: "nobody@example.com", Password: "x"}))
	requireResourceExhausted(t, err)
}

// The streaming path has to spend the same budget as the unary one. It used to be
// a pass-through, so an anonymous method implemented as a stream would have been
// in limiterFor — passing every guard — and never counted at all.
func TestThrottleInterceptorStreamingHandlerAppliesTheBudget(t *testing.T) {
	t.Parallel()

	interceptor := newTestThrottleInterceptor(t, nil)
	procedure := v1connect.AuthServiceCreateDeviceLoginProcedure

	called := 0
	handler := interceptor.WrapStreamingHandler(func(context.Context, connect.StreamingHandlerConn) error {
		called++
		return nil
	})
	conn := &fakeStreamingConn{procedure: procedure}

	for i := range deviceLoginCreateSourceBudget {
		require.NoError(t, handler(context.Background(), conn), "stream %d is inside the budget", i+1)
	}
	requireResourceExhausted(t, handler(context.Background(), conn))
	require.Equal(t, deviceLoginCreateSourceBudget, called, "a refused stream must not reach the handler")
}
