//go:build integration

package runner

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/api/oauth"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// These cover the three RPC groups the agent CLI is built on, against the real
// server: the device login flow, AnalyzeSQL and GetLineageGraph.

// apiClients bundles the service clients the scenarios need, each bound to the
// credential given.
type apiClients struct {
	auth         v1connect.AuthServiceClient
	user         v1connect.UserServiceClient
	database     v1connect.DatabaseServiceClient
	lineage      v1connect.LineageServiceClient
	connectedApp v1connect.ConnectedAppServiceClient
}

// newAPIClients builds clients that send, or omit, a bearer token. Anonymous
// access is the whole point of two of the device login RPCs, so the token has
// to be genuinely absent there rather than merely ignored.
func newAPIClients(env *integrationenv.ServiceEnv, token string) *apiClients {
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if token != "" {
		httpClient.Transport = bearerRoundTripper{base: http.DefaultTransport, token: token}
	}
	return &apiClients{
		auth:         v1connect.NewAuthServiceClient(httpClient, env.BaseURL),
		user:         v1connect.NewUserServiceClient(httpClient, env.BaseURL),
		database:     v1connect.NewDatabaseServiceClient(httpClient, env.BaseURL),
		lineage:      v1connect.NewLineageServiceClient(httpClient, env.BaseURL),
		connectedApp: v1connect.NewConnectedAppServiceClient(httpClient, env.BaseURL),
	}
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (t bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	cloned.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(cloned)
}

// TestDeviceLoginRealServerIntegration walks the whole flow: an anonymous
// client opens a request, a signed-in user approves it, and the client exchanges
// the polling secret for a token it can then use.
func TestDeviceLoginRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedMySQLServiceEnvNoReset(t)
	ctx := context.Background()
	anonymous := newAPIClients(env, "")
	signedIn := newAPIClients(env, env.AdminToken())

	created, err := anonymous.auth.CreateDeviceLogin(ctx, connect.NewRequest(&v1pb.CreateDeviceLoginRequest{
		ClientName:    "mxd",
		ClientVersion: "0.1.0",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, created.Msg.GetDeviceCode())
	require.Len(t, created.Msg.GetUserCode(), 9, "the human code is XXXX-XXXX")
	require.Equal(t, int32(600), created.Msg.GetExpiresIn())
	require.Positive(t, created.Msg.GetInterval())

	// The page reads the request before anyone decides anything.
	detail, err := signedIn.auth.GetDeviceLogin(ctx, connect.NewRequest(&v1pb.GetDeviceLoginRequest{
		Name: "deviceLogins/" + created.Msg.GetUserCode(),
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.DeviceLoginState_PENDING, detail.Msg.GetState())
	require.Equal(t, "mxd", detail.Msg.GetClientName())
	require.Equal(t, created.Msg.GetUserCode(), detail.Msg.GetUserCode())

	// Polling before the decision reports that nothing has happened yet.
	pending, err := anonymous.auth.ExchangeDeviceLogin(ctx, connect.NewRequest(&v1pb.ExchangeDeviceLoginRequest{
		DeviceCode: created.Msg.GetDeviceCode(),
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.DeviceLoginState_PENDING, pending.Msg.GetState())
	require.Empty(t, pending.Msg.GetToken())

	_, err = signedIn.auth.ApproveDeviceLogin(ctx, connect.NewRequest(&v1pb.ApproveDeviceLoginRequest{
		Name:    "deviceLogins/" + created.Msg.GetUserCode(),
		Approve: true,
	}))
	require.NoError(t, err)

	exchanged, err := anonymous.auth.ExchangeDeviceLogin(ctx, connect.NewRequest(&v1pb.ExchangeDeviceLoginRequest{
		DeviceCode: created.Msg.GetDeviceCode(),
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.DeviceLoginState_APPROVED, exchanged.Msg.GetState())
	require.NotEmpty(t, exchanged.Msg.GetToken())
	require.NotEmpty(t, exchanged.Msg.GetRefreshToken(),
		"a CLI login hands out the session's rotating refresh credential")
	require.Positive(t, exchanged.Msg.GetRefreshExpiresIn())
	require.NotEmpty(t, exchanged.Msg.GetUser().GetEmail())

	// The token is a real credential for the user who approved the request.
	deviceClients := newAPIClients(env, exchanged.Msg.GetToken())
	me, err := deviceClients.user.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
	require.NoError(t, err)
	require.Equal(t, exchanged.Msg.GetUser().GetEmail(), me.Msg.GetEmail())

	// The request is consumed exactly once.
	_, err = anonymous.auth.ExchangeDeviceLogin(ctx, connect.NewRequest(&v1pb.ExchangeDeviceLoginRequest{
		DeviceCode: created.Msg.GetDeviceCode(),
	}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a device login answers once")
}

// TestDeviceLoginDeniedRealServerIntegration covers the refusal path, and that
// a denial cannot be turned into an approval afterwards.
func TestDeviceLoginDeniedRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedMySQLServiceEnvNoReset(t)
	ctx := context.Background()
	anonymous := newAPIClients(env, "")
	signedIn := newAPIClients(env, env.AdminToken())

	created, err := anonymous.auth.CreateDeviceLogin(ctx, connect.NewRequest(&v1pb.CreateDeviceLoginRequest{ClientName: "mxd"}))
	require.NoError(t, err)
	name := "deviceLogins/" + created.Msg.GetUserCode()

	_, err = signedIn.auth.ApproveDeviceLogin(ctx, connect.NewRequest(&v1pb.ApproveDeviceLoginRequest{Name: name, Approve: false}))
	require.NoError(t, err)

	// A denial is final: the decision cannot be flipped while the request is
	// still waiting to be collected.
	_, err = signedIn.auth.ApproveDeviceLogin(ctx, connect.NewRequest(&v1pb.ApproveDeviceLoginRequest{Name: name, Approve: true}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	exchanged, err := anonymous.auth.ExchangeDeviceLogin(ctx, connect.NewRequest(&v1pb.ExchangeDeviceLoginRequest{
		DeviceCode: created.Msg.GetDeviceCode(),
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.DeviceLoginState_DENIED, exchanged.Msg.GetState())
	require.Empty(t, exchanged.Msg.GetToken())

	// Reporting the denial consumes the request, so nothing is left to decide.
	_, err = signedIn.auth.ApproveDeviceLogin(ctx, connect.NewRequest(&v1pb.ApproveDeviceLoginRequest{Name: name, Approve: true}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// An unknown code is not found rather than a server error.
	_, err = signedIn.auth.GetDeviceLogin(ctx, connect.NewRequest(&v1pb.GetDeviceLoginRequest{Name: "deviceLogins/UUUU-UUUU"}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a code outside the alphabet is rejected")
	_, err = signedIn.auth.GetDeviceLogin(ctx, connect.NewRequest(&v1pb.GetDeviceLoginRequest{Name: "deviceLogins/0000-0000"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// TestAnalyzeSQLRealServerIntegration checks the statement analysis against the
// fixture, including the two rules the implementation depends on: a bare SELECT
// has no target object, and a statement that writes somewhere real has exactly
// one.
//
//nolint:tparallel // the subtests share one synced database and one client on purpose
func TestAnalyzeSQLRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupMySQLServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)
	client := newAPIClients(env, env.AdminToken())

	scopeGUID := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	scope := &v1pb.AnalysisScope{Name: "fixture", Guid: scopeGUID}

	usersGUID := fmt.Sprintf("%s;%s;;users", instanceID, sourceDatabase)

	t.Run("bare select", func(t *testing.T) {
		response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{scope},
			SqlText: "SELECT name, age FROM users",
		}))
		require.NoError(t, err)
		require.Len(t, response.Msg.GetResults(), 1)

		result := response.Msg.GetResults()[0]
		require.Equal(t, "fixture", result.GetScopeName())
		require.Equal(t, scopeGUID, result.GetScopeGuid())
		require.NotEmpty(t, result.GetRelations())

		for _, relation := range result.GetRelations() {
			require.Equal(t, usersGUID, relation.GetSourceGuid())
			require.Empty(t, relation.GetTargetGuid(), "a bare SELECT has no target object")
			require.True(t, relation.GetIsTemp())
			require.NotEmpty(t, relation.GetTargetColumn(), "the output alias is still reported")
			require.Equal(t, v1pb.MetaType_TABLE, relation.GetSourceType(), "the type comes from the registry")
		}
	})

	t.Run("create view", func(t *testing.T) {
		response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{scope},
			SqlText: "CREATE VIEW order_totals AS SELECT user_id, amount FROM orders",
		}))
		require.NoError(t, err)

		relations := response.Msg.GetResults()[0].GetRelations()
		require.NotEmpty(t, relations)
		require.False(t, relations[0].GetIsTemp(), "the synthetic result edge is dropped when a real target exists")
		require.Equal(t, fmt.Sprintf("%s;%s;;order_totals", instanceID, sourceDatabase), relations[0].GetTargetGuid())
		require.Equal(t, fmt.Sprintf("%s;%s;;orders", instanceID, sourceDatabase), relations[0].GetSourceGuid())
	})

	t.Run("view definition resolves like the runner does", func(t *testing.T) {
		// The same statement the stored view holds must resolve to the same
		// edges the runner persisted, which is what sharing the identifier
		// completion buys.
		response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{scope},
			SqlText: "SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount FROM users u JOIN orders o ON u.id = o.user_id",
		}))
		require.NoError(t, err)

		relations := response.Msg.GetResults()[0].GetRelations()
		require.NotEmpty(t, relations)
		for _, relation := range relations {
			require.Contains(t, []string{usersGUID, fmt.Sprintf("%s;%s;;orders", instanceID, sourceDatabase)}, relation.GetSourceGuid())
			require.Empty(t, relation.GetTargetGuid())
		}
	})

	t.Run("a partial analysis keeps its relations and reports diagnostics", func(t *testing.T) {
		// A leading WITH before an INSERT is not MySQL syntax: the grammar reads the
		// clause and drops it, so the analyzer reports the gap and keeps the other
		// statement's edges. The response has to carry both: reporting the scope as
		// failed would throw away real lineage over a coverage gap. (The same clause
		// before an UPDATE or a DELETE is recovered from the statement text.)
		response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{scope},
			SqlText: "SELECT name FROM users; WITH recent AS (SELECT name FROM users) INSERT INTO orders (name) SELECT name FROM recent",
		}))
		require.NoError(t, err, "a gap is reported beside the relations, not raised instead of them")

		result := response.Msg.GetResults()[0]
		require.NotEmpty(t, result.GetRelations())
		require.Len(t, result.GetDiagnostics(), 1)

		diagnostic := result.GetDiagnostics()[0]
		require.Equal(t, v1pb.DiagnosticCategory_DIAGNOSTIC_CATEGORY_NOT_MODELLED, diagnostic.GetCategory())
		require.Equal(t, "WITH before INSERT", diagnostic.GetSubject())
		require.Empty(t, diagnostic.GetReference())
		require.Zero(t, result.GetOmittedDiagnosticCount())
	})

	t.Run("one scope may fail while the request succeeds", func(t *testing.T) {
		response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes: []*v1pb.AnalysisScope{
				scope,
				{Name: "missing", Guid: "it-does-not-exist;nope"},
			},
			SqlText: "SELECT name FROM users",
		}))
		require.NoError(t, err, "a scope list is not defeated by one unusable scope")
		require.Len(t, response.Msg.GetResults(), 2)

		require.Empty(t, response.Msg.GetResults()[0].GetWarnings())
		require.NotEmpty(t, response.Msg.GetResults()[1].GetWarnings())
		require.Empty(t, response.Msg.GetResults()[1].GetRelations())
	})

	t.Run("every scope failing the same way is an error", func(t *testing.T) {
		_, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{{Name: "missing", Guid: "it-does-not-exist;nope"}},
			SqlText: "SELECT name FROM users",
		}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("limits and shapes are enforced", func(t *testing.T) {
		_, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{SqlText: "SELECT 1"}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "at least one scope is required")

		_, err = client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{{Guid: "only-one-segment"}},
			SqlText: "SELECT 1",
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a scope is instance;database")

		_, err = client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
			Scopes:  []*v1pb.AnalysisScope{scope},
			SqlText: "   ",
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

// TestAnalyzeSQLFromListedGUIDRealServerIntegration is the path a user takes:
// read the GUID the server reports, put it in the project's scope list, and get
// a usable answer out of it.
func TestAnalyzeSQLFromListedGUIDRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupMySQLServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)
	client := newAPIClients(env, env.AdminToken())

	// Scope the listing to this test's instance: the shared MySQL server holds every
	// parallel scenario's database, and this instance enumerates all of them, so the
	// result is paginated and the scenario's database may be on a later page.
	var (
		scopeGUID string
		pageToken string
	)
	for {
		listed, err := client.database.ListDatabases(ctx, connect.NewRequest(&v1pb.ListDatabasesRequest{
			Parent:    "instances/" + instanceID,
			PageSize:  100,
			PageToken: pageToken,
		}))
		require.NoError(t, err)
		for _, database := range listed.Msg.GetDatabases() {
			if database.GetName() == databaseName {
				scopeGUID = database.GetGuid()
				break
			}
		}
		pageToken = listed.Msg.GetNextPageToken()
		if scopeGUID != "" || pageToken == "" {
			break
		}
	}
	require.NotEmpty(t, scopeGUID, "a listed database carries the GUID that is used as a scope")
	require.Contains(t, scopeGUID, sourceDatabase)

	response, err := client.lineage.AnalyzeSQL(ctx, connect.NewRequest(&v1pb.AnalyzeSQLRequest{
		Scopes:  []*v1pb.AnalysisScope{{Name: "listed", Guid: scopeGUID}},
		SqlText: "SELECT name FROM users",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, response.Msg.GetResults()[0].GetRelations())

	// The metadata listing carries GUIDs too, so its results can be chained
	// into GetMetadata, GetSchemaString and the lineage calls.
	schemas, err := client.database.ListMetadata(ctx, connect.NewRequest(&v1pb.ListMetadataRequest{
		ParentGuid: scopeGUID + ";",
		PageSize:   100,
	}))
	require.NoError(t, err)
	for _, group := range schemas.Msg.GetTypesStoredMetadata() {
		for _, stored := range group.GetList() {
			require.NotEmpty(t, stored.GetGuid(), "every listed object reports the GUID it is addressed by")
		}
	}
}

// TestGetLineageGraphRealServerIntegration walks the stored graph around the
// fixture view and checks the ceilings are reported rather than exceeded.
func TestGetLineageGraphRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupMySQLServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)

	viewGUID := fmt.Sprintf("%s;%s;;user_order_view", instanceID, sourceDatabase)
	usersGUID := fmt.Sprintf("%s;%s;;users", instanceID, sourceDatabase)
	// Wait for the runner to have analyzed the view, so the graph has edges.
	env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name")
	})

	client := newAPIClients(env, env.AdminToken())
	response, err := client.lineage.GetLineageGraph(ctx, connect.NewRequest(&v1pb.GetLineageGraphRequest{
		Guid:  viewGUID,
		Depth: 3,
	}))
	require.NoError(t, err)

	graph := response.Msg
	require.Equal(t, viewGUID, graph.GetRootGuid())
	require.False(t, graph.GetTruncated(), "the fixture graph is tiny")
	require.Positive(t, graph.GetDepthReached())

	var foundUsers bool
	for _, node := range graph.GetNodes() {
		require.NotEmpty(t, node.GetGuid())
		if node.GetGuid() == usersGUID {
			foundUsers = true
			require.Equal(t, int32(-1), node.GetDistance(), "upstream is negative")
			require.Equal(t, "users", node.GetName())
			require.Equal(t, sourceDatabase, node.GetDatabase())
			require.Equal(t, v1pb.MetaType_TABLE, node.GetMetaType())
		}
	}
	require.True(t, foundUsers, "the view's upstream table is in the graph")

	// Upstream only must not reach anything downstream of the view.
	upstreamOnly, err := client.lineage.GetLineageGraph(ctx, connect.NewRequest(&v1pb.GetLineageGraphRequest{
		Guid:        viewGUID,
		LineageType: v1pb.LineageType_SOURCE,
		Depth:       3,
	}))
	require.NoError(t, err)
	for _, node := range upstreamOnly.Msg.GetNodes() {
		require.LessOrEqual(t, node.GetDistance(), int32(0), "a source walk never goes downstream")
	}

	// A depth outside the documented range is refused rather than clamped.
	_, err = client.lineage.GetLineageGraph(ctx, connect.NewRequest(&v1pb.GetLineageGraphRequest{
		Guid:  viewGUID,
		Depth: 99,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestGetLineageCountsRealServerIntegration checks the aggregate a lineage graph
// uses to label every node it draws. The counts must agree with the relations
// GetLineage returns, and must count objects rather than edges.
func TestGetLineageCountsRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupMySQLServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)

	viewGUID := fmt.Sprintf("%s;%s;;user_order_view", instanceID, sourceDatabase)
	usersGUID := fmt.Sprintf("%s;%s;;users", instanceID, sourceDatabase)
	// Wait for the runner to have analyzed the view, so the counts have edges.
	env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name")
	})

	client := newAPIClients(env, env.AdminToken())
	unknownGUID := fmt.Sprintf("%s;%s;;no_such_table", instanceID, sourceDatabase)
	response, err := client.lineage.GetLineageCounts(ctx, connect.NewRequest(&v1pb.GetLineageCountsRequest{
		Guids: []string{viewGUID, usersGUID, unknownGUID, viewGUID},
	}))
	require.NoError(t, err)

	counts := response.Msg.GetCounts()
	require.Len(t, counts, 3, "one entry per distinct guid")
	require.Equal(t, []string{viewGUID, usersGUID, unknownGUID}, []string{
		counts[0].GetGuid(), counts[1].GetGuid(), counts[2].GetGuid(),
	}, "the response keeps the order first requested")
	require.Zero(t, counts[2].GetUpstreamCount(), "a guid with no lineage reports zero rather than failing the batch")
	require.Zero(t, counts[2].GetDownstreamCount())

	// The view's upstream count is the number of distinct objects its relations
	// name, which is exactly what the graph labels the node with.
	relations, err := client.lineage.GetLineage(ctx, connect.NewRequest(&v1pb.GetLineageRequest{
		Guid:     viewGUID,
		MetaType: v1pb.MetaType_VIEW,
	}))
	require.NoError(t, err)
	upstream := map[string]struct{}{}
	for _, rel := range relations.Msg.GetRelationsSource() {
		upstream[rel.GetSourceGuid()] = struct{}{}
	}
	require.NotEmpty(t, upstream)
	require.Equal(t, int32(len(upstream)), counts[0].GetUpstreamCount())

	// The users table is upstream of the view, so its downstream count is not zero.
	require.NotZero(t, counts[1].GetDownstreamCount())

	// An empty list is refused rather than read as "count everything".
	_, err = client.lineage.GetLineageCounts(ctx, connect.NewRequest(&v1pb.GetLineageCountsRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// cliSession is one CLI login as a scenario needs to see it: an access token, the
// rotating refresh credential, and the device facts that identify its connected-app
// row.
type cliSession struct {
	clients       *apiClients
	accessToken   string
	refreshToken  string
	clientVersion string
	user          *v1pb.User
}

// openCLISession walks a device login end to end: anonymous create, signed-in
// approve, exchange for the pair. The client version is unique per call because
// the suite shares one database and the connected-app row is found by it.
func openCLISession(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, anonymous, signedIn *apiClients) *cliSession {
	t.Helper()

	clientVersion := fmt.Sprintf("it-%d", time.Now().UnixNano())
	created, err := anonymous.auth.CreateDeviceLogin(ctx, connect.NewRequest(&v1pb.CreateDeviceLoginRequest{
		ClientName:    "mxd",
		ClientVersion: clientVersion,
	}))
	require.NoError(t, err)
	_, err = signedIn.auth.ApproveDeviceLogin(ctx, connect.NewRequest(&v1pb.ApproveDeviceLoginRequest{
		Name:    "deviceLogins/" + created.Msg.GetUserCode(),
		Approve: true,
	}))
	require.NoError(t, err)
	exchanged, err := anonymous.auth.ExchangeDeviceLogin(ctx, connect.NewRequest(&v1pb.ExchangeDeviceLoginRequest{
		DeviceCode: created.Msg.GetDeviceCode(),
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.DeviceLoginState_APPROVED, exchanged.Msg.GetState())
	require.NotEmpty(t, exchanged.Msg.GetToken())
	require.NotEmpty(t, exchanged.Msg.GetRefreshToken())

	return &cliSession{
		clients:       newAPIClients(env, exchanged.Msg.GetToken()),
		accessToken:   exchanged.Msg.GetToken(),
		refreshToken:  exchanged.Msg.GetRefreshToken(),
		clientVersion: clientVersion,
		user:          exchanged.Msg.GetUser(),
	}
}

// findCLIConnectedApp locates one scenario's CLI session on the management surface.
func findCLIConnectedApp(ctx context.Context, t *testing.T, clients *apiClients, clientVersion string) *v1pb.ConnectedApp {
	t.Helper()

	response, err := clients.connectedApp.ListConnectedApps(ctx, connect.NewRequest(&v1pb.ListConnectedAppsRequest{PageSize: 1000}))
	require.NoError(t, err)
	for _, app := range response.Msg.GetConnectedApps() {
		if app.GetClientId() == oauth.CLIClientID && app.GetClientVersion() == clientVersion {
			return app
		}
	}
	t.Fatalf("no connected app for CLI session %q", clientVersion)
	return nil
}

// TestCLISessionIsAConnectedAppRealServerIntegration pins what treating a CLI
// login as a connected app buys: it is listed with the device that opened it, and
// revoking it cuts the outstanding access token and the refresh credential
// together.
func TestCLISessionIsAConnectedAppRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedMySQLServiceEnvNoReset(t)
	ctx := context.Background()
	anonymous := newAPIClients(env, "")
	signedIn := newAPIClients(env, env.AdminToken())
	session := openCLISession(ctx, t, env, anonymous, signedIn)

	app := findCLIConnectedApp(ctx, t, session.clients, session.clientVersion)
	require.Equal(t, v1pb.ConnectedApp_CLI, app.GetKind())
	require.Equal(t, oauth.CLIClientID, app.GetClientId())
	require.Equal(t, oauth.CLIClientName, app.GetClientName())
	require.Equal(t, session.clientVersion, app.GetClientVersion())
	require.NotEmpty(t, app.GetRequestIp(), "the page must be able to say where the session was opened")
	require.Equal(t, session.user.GetEmail(), app.GetUserEmail())
	require.Equal(t, v1pb.ConnectedApp_ACTIVE, app.GetState())

	_, err := session.clients.connectedApp.RevokeConnectedApp(ctx, connect.NewRequest(&v1pb.RevokeConnectedAppRequest{Name: app.GetName()}))
	require.NoError(t, err)

	// The access token names its connection, so revoking the connection refuses it
	// immediately on the replica that revoked it.
	_, err = session.clients.user.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "a revoked CLI session's access token must stop working")
	_, err = anonymous.auth.ExchangeRefreshToken(ctx, connect.NewRequest(&v1pb.ExchangeRefreshTokenRequest{RefreshToken: session.refreshToken}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "a revoked CLI session's refresh token must mint nothing")
}

// TestCLISessionRefreshAndPerDeviceLogoutRealServerIntegration pins the rotation
// contract and the per-device logout: the session slides while it is used, a
// replayed token is refused, and signing out on one machine leaves the user's
// other CLI sessions alone.
func TestCLISessionRefreshAndPerDeviceLogoutRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedMySQLServiceEnvNoReset(t)
	ctx := context.Background()
	anonymous := newAPIClients(env, "")
	signedIn := newAPIClients(env, env.AdminToken())

	first := openCLISession(ctx, t, env, anonymous, signedIn)
	second := openCLISession(ctx, t, env, anonymous, signedIn)

	// Rotation consumes the presented token and returns a usable pair.
	rotated, err := anonymous.auth.ExchangeRefreshToken(ctx, connect.NewRequest(&v1pb.ExchangeRefreshTokenRequest{RefreshToken: first.refreshToken}))
	require.NoError(t, err)
	require.NotEqual(t, first.refreshToken, rotated.Msg.GetRefreshToken(), "rotation must not hand back the same credential")
	require.NotEmpty(t, rotated.Msg.GetAccessToken())
	rotatedClients := newAPIClients(env, rotated.Msg.GetAccessToken())
	me, err := rotatedClients.user.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
	require.NoError(t, err)
	require.Equal(t, first.user.GetEmail(), me.Msg.GetEmail())

	// Replaying the consumed token is refused.
	_, err = anonymous.auth.ExchangeRefreshToken(ctx, connect.NewRequest(&v1pb.ExchangeRefreshTokenRequest{RefreshToken: first.refreshToken}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	// The session slides: the replacement rotates too, so a CLI in use does not have
	// to sign in again while it is used.
	slid, err := anonymous.auth.ExchangeRefreshToken(ctx, connect.NewRequest(&v1pb.ExchangeRefreshTokenRequest{RefreshToken: rotated.Msg.GetRefreshToken()}))
	require.NoError(t, err)

	// Logging out here ends this machine's connection, not the user's other one.
	_, err = rotatedClients.auth.Logout(ctx, connect.NewRequest(&v1pb.LogoutRequest{}))
	require.NoError(t, err)

	_, err = anonymous.auth.ExchangeRefreshToken(ctx, connect.NewRequest(&v1pb.ExchangeRefreshTokenRequest{RefreshToken: slid.Msg.GetRefreshToken()}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "logout must burn the session's refresh chain")

	_, err = second.clients.user.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
	require.NoError(t, err, "logging out on one device must not sign the user out of another")

	require.Equal(t, v1pb.ConnectedApp_REVOKED, findCLIConnectedApp(ctx, t, second.clients, first.clientVersion).GetState())
	require.Equal(t, v1pb.ConnectedApp_ACTIVE, findCLIConnectedApp(ctx, t, second.clients, second.clientVersion).GetState())
}
