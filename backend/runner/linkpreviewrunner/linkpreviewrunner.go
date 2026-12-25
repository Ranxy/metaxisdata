// Package linkpreviewrunner owns the workspace-level Feishu link-preview
// integration: one long connection per enabled Feishu identity provider that
// has link previews switched on, the batch_update refresher for stored preview
// tokens, and retention cleanup.
//
// It is independent of the quality-agent channel runner. An app that also
// serves an Agent channel is refused: one app must not hold two websocket
// clients, because Feishu delivers each callback to only one of them.
package linkpreviewrunner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	defaultTick             = 2 * time.Second
	defaultCleanupInterval  = time.Hour
	defaultRetention        = 30 * 24 * time.Hour
	defaultRefreshBatchRows = 20
	defaultRefreshPace      = 250 * time.Millisecond
	connectionRetryDelay    = 30 * time.Second
	refreshCallTimeout      = 10 * time.Second
	// maxRefreshTokens and maxRefreshViewers are the documented batch_update
	// bounds: 1-10 preview tokens and 0-100 open_ids per request.
	maxRefreshTokens  = 10
	maxRefreshViewers = 100
)

// feishuIdentifierPattern catches the app-scoped identifiers Feishu includes in
// some error messages. They must not reach logs or the stored refresh error.
var feishuIdentifierPattern = regexp.MustCompile(`\b(?:ou|on|om|oc)_[A-Za-z0-9_-]+\b`)

func redactFeishuIDs(text string) string {
	return feishuIdentifierPattern.ReplaceAllString(text, "[redacted]")
}

type connectionOpener func(ctx context.Context, cfg feishu.Config, handler feishu.PreviewHandler) error

type refreshUpdater interface {
	BatchUpdateURLPreview(ctx context.Context, previewTokens, openIDs []string) error
}

type clientFactory func(cfg feishu.Config) refreshUpdater

// Runner owns the preview connections and refresh work. Run is the only entry
// point; callers should not call reconcile or refresh directly.
type Runner struct {
	stores  *store.Store
	service *linkpreview.Service
	metrics *metrics.Metrics
	status  *linkpreview.StatusBoard

	now              func() time.Time
	tick             time.Duration
	cleanupInterval  time.Duration
	retention        time.Duration
	refreshBatchRows int
	refreshPace      time.Duration
	openConnection   connectionOpener
	newClient        clientFactory
	mu               sync.Mutex
	connections      map[string]*previewConnection
	retry            map[string]retryState
	clients          map[string]cachedClient
	problemMu        sync.Mutex
	problems         map[string]string
	refreshing       atomic.Bool
	wg               sync.WaitGroup
}

type previewConnection struct {
	fingerprint string
	cancel      context.CancelFunc
}

type retryState struct {
	fingerprint string
	until       time.Time
}

type cachedClient struct {
	fingerprint string
	updater     refreshUpdater
}

type previewApp struct {
	idpResourceID string
	appID         string
	appSecret     string
	baseDomain    string
	fingerprint   string
}

// NewRunner builds the link-preview runner. status is optional and receives the
// connection state shown by the settings page.
func NewRunner(stores *store.Store, service *linkpreview.Service, m *metrics.Metrics, status *linkpreview.StatusBoard) *Runner {
	return &Runner{
		stores:           stores,
		service:          service,
		metrics:          m,
		status:           status,
		now:              func() time.Time { return time.Now().UTC() },
		tick:             defaultTick,
		cleanupInterval:  defaultCleanupInterval,
		retention:        defaultRetention,
		refreshBatchRows: defaultRefreshBatchRows,
		refreshPace:      defaultRefreshPace,
		openConnection:   feishu.RunPreviewConnection,
		newClient:        func(cfg feishu.Config) refreshUpdater { return feishu.NewClient(cfg) },
		connections:      map[string]*previewConnection{},
		retry:            map[string]retryState{},
		clients:          map[string]cachedClient{},
		problems:         map[string]string{},
	}
}

// Name identifies the runner in logs and runner metrics.
func (*Runner) Name() string { return "feishu-link-preview" }

// Run drives connection reconciliation, refresh work and retention until ctx is
// done, then closes every preview connection.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.tick)
	defer ticker.Stop()
	var lastCleanup time.Time
	r.reconcile(ctx)
	r.startRefresh(ctx)
	for {
		select {
		case <-ctx.Done():
			r.stopAllConnections()
			return
		case <-ticker.C:
			r.reconcile(ctx)
			r.startRefresh(ctx)
			if now := r.now(); lastCleanup.IsZero() || now.Sub(lastCleanup) >= r.cleanupInterval {
				r.cleanup(ctx)
				lastCleanup = r.now()
			}
		}
	}
}

// startRefresh runs the refresh pass beside reconcile. A slow batch_update (or
// slow result recording) must not delay cancellation of a connection whose app
// was just disabled or replaced. Only one refresh pass runs at a time; ticks
// that arrive while it is busy are skipped and picked up by the next tick.
func (r *Runner) startRefresh(ctx context.Context) {
	if !r.refreshing.CompareAndSwap(false, true) {
		return
	}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer r.refreshing.Store(false)
		r.refreshOnce(ctx)
	}()
}

// reconcile opens a connection for every usable preview app, restarts one whose
// credentials changed, and cancels connections whose app was disabled or
// removed. An unusable external URL or an app already used by an Agent channel
// stops the corresponding connection rather than leaving a client that would
// steal callbacks.
func (r *Runner) reconcile(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	apps, err := r.loadPreviewApps(ctx)
	if err != nil {
		slog.Warn("failed to load Feishu link preview apps", log.WithError(err))
		return
	}
	allowed := r.allowedApps(ctx, apps)

	r.mu.Lock()
	defer r.mu.Unlock()
	for key, conn := range r.connections {
		if _, ok := allowed[key]; ok {
			continue
		}
		conn.cancel()
		delete(r.connections, key)
		r.setConnection(key, false, "")
	}
	for key := range r.retry {
		if _, ok := allowed[key]; !ok {
			delete(r.retry, key)
			r.setConnection(key, false, "")
		}
	}
	for key, app := range allowed {
		if conn, ok := r.connections[key]; ok {
			if conn.fingerprint == app.fingerprint {
				continue
			}
			// The app id, secret or base domain changed: replace the connection.
			conn.cancel()
			delete(r.connections, key)
			r.setConnection(key, false, "")
		}
		if retry, ok := r.retry[key]; ok && retry.fingerprint == app.fingerprint && r.now().Before(retry.until) {
			continue
		}
		delete(r.retry, key)
		connCtx, cancel := context.WithCancel(ctx)
		conn := &previewConnection{fingerprint: app.fingerprint, cancel: cancel}
		r.connections[key] = conn
		r.wg.Add(1)
		go r.runConnection(connCtx, key, conn, app)
	}
}

// allowedApps filters preview apps down to those that can safely own a
// connection: a resolvable external URL and no Agent channel using the same app.
func (r *Runner) allowedApps(ctx context.Context, apps []previewApp) map[string]previewApp {
	allowed := make(map[string]previewApp, len(apps))
	if len(apps) == 0 {
		return allowed
	}
	setting, err := r.stores.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		slog.Warn("failed to read the workspace external URL for link previews", log.WithError(err))
		return allowed
	}
	if _, err := linkpreview.ValidatePreviewExternalURL(setting.GetExternalUrl()); err != nil {
		if r.noteProblem("external_url", err.Error()) {
			slog.Warn("the workspace external URL cannot carry link previews; preview connections are stopped", log.WithError(err))
		}
		return allowed
	}
	r.clearProblem("external_url")
	workspaceID, err := r.stores.GetWorkspaceID(ctx)
	if err != nil {
		slog.Warn("failed to read the workspace for link previews", log.WithError(err))
		return allowed
	}
	channels, err := r.stores.ListQualityAgentChannels(ctx, workspaceID)
	if err != nil {
		slog.Warn("failed to check Agent channel apps for link previews", log.WithError(err))
		return allowed
	}
	channelApps := make(map[string]bool, len(channels))
	for _, channel := range channels {
		if channel != nil && channel.AppID != "" {
			channelApps[channel.AppID] = true
		}
	}
	for _, app := range apps {
		key := "channel:" + app.appID
		if channelApps[app.appID] {
			if r.noteProblem(key, app.idpResourceID) {
				slog.Warn("a Feishu app configured as an Agent channel cannot also serve link previews",
					slog.String("app_id", app.appID), slog.String("idp", app.idpResourceID))
			}
			continue
		}
		r.clearProblem(key)
		allowed[app.idpResourceID] = app
	}
	return allowed
}

func (r *Runner) runConnection(ctx context.Context, key string, conn *previewConnection, app previewApp) {
	defer r.wg.Done()
	defer r.connectionExited(key, conn)
	r.setConnectionIfCurrent(key, conn, false, "")
	handler := func(handlerCtx context.Context, req feishu.PreviewRequest) feishu.PreviewResponse {
		if req.AppID != app.appID {
			return feishu.PreviewResponse{Title: "Metaxisdata", I18nTitle: map[string]string{"zh_cn": "Metaxisdata", "en_us": "Metaxisdata"}}
		}
		response := r.service.Handle(handlerCtx, linkpreview.Request{
			AppID:             req.AppID,
			TenantKey:         req.TenantKey,
			OperatorOpenID:    req.OperatorOpenID,
			OperatorTenantKey: req.OperatorTenantKey,
			URL:               req.URL,
			Host:              req.Host,
			PreviewToken:      req.PreviewToken,
			OpenMessageID:     req.OpenMessageID,
			OpenChatID:        req.OpenChatID,
		})
		return feishu.PreviewResponse{Title: response.Title, I18nTitle: response.I18nTitle}
	}
	cfg := feishu.Config{
		AppID:      app.appID,
		AppSecret:  app.appSecret,
		BaseDomain: app.baseDomain,
		OnReady: func() {
			if !r.setConnectionIfCurrent(key, conn, true, "") {
				return
			}
			slog.Info("the Feishu link preview connection is ready", slog.String("idp", key), slog.String("app_id", app.appID))
		},
		OnError: func(err error) {
			message := redactFeishuIDs(err.Error())
			if !r.setConnectionIfCurrent(key, conn, false, message) {
				return
			}
			slog.Warn("the Feishu link preview connection reported an error", slog.String("idp", key), slog.String("app_id", app.appID), slog.String("error", message))
		},
	}
	if err := r.openConnection(ctx, cfg, handler); err != nil && ctx.Err() == nil {
		message := redactFeishuIDs(err.Error())
		if r.setConnectionIfCurrent(key, conn, false, message) {
			slog.Warn("the Feishu link preview connection stopped", slog.String("idp", key), slog.String("app_id", app.appID), slog.String("error", message))
		}
	}
}

func (r *Runner) connectionExited(key string, conn *previewConnection) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connections[key] != conn {
		return
	}
	delete(r.connections, key)
	r.retry[key] = retryState{fingerprint: conn.fingerprint, until: r.now().Add(connectionRetryDelay)}
	if r.status != nil {
		r.status.Disconnect(key, r.now())
	}
}

// setConnection mirrors a connection transition onto the optional status board.
func (r *Runner) setConnection(key string, connected bool, errText string) {
	if r.status != nil {
		r.status.SetConnection(key, connected, errText, r.now())
	}
}

// setConnectionIfCurrent atomically checks that conn is still installed and
// records its transition. A callback from a connection that was replaced must
// not overwrite the new connection's status.
func (r *Runner) setConnectionIfCurrent(key string, conn *previewConnection, connected bool, errText string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connections[key] != conn {
		return false
	}
	r.setConnection(key, connected, errText)
	return true
}

func (r *Runner) stopAllConnections() {
	r.mu.Lock()
	for key, conn := range r.connections {
		conn.cancel()
		delete(r.connections, key)
		r.setConnection(key, false, "")
	}
	r.mu.Unlock()
	r.wg.Wait()
}

// loadPreviewApps returns every enabled Feishu identity provider with link
// previews switched on, one entry per App ID. The credentials come from the
// idp read path, which decrypts them for the login flow.
func (r *Runner) loadPreviewApps(ctx context.Context) ([]previewApp, error) {
	idps, err := r.stores.ListIdentityProviders(ctx, nil)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(idps))
	apps := make([]previewApp, 0, len(idps))
	for _, idp := range idps {
		if idp == nil || idp.Type != storepb.IdentityProviderType_FEISHU {
			continue
		}
		cfg := idp.Config.GetFeishuConfig()
		if cfg == nil || !cfg.GetLinkPreviewEnabled() {
			continue
		}
		appID := strings.TrimSpace(cfg.GetAppId())
		secret := strings.TrimSpace(cfg.GetAppSecret())
		if appID == "" || secret == "" {
			slog.Warn("a Feishu identity provider enables link previews without an app id or secret", slog.String("idp", idp.ResourceID))
			continue
		}
		if seen[appID] {
			slog.Warn("more than one Feishu identity provider enables link previews for the same app; using the first",
				slog.String("app_id", appID), slog.String("idp", idp.ResourceID))
			continue
		}
		seen[appID] = true
		baseDomain := strings.TrimRight(strings.TrimSpace(cfg.GetBaseDomain()), "/")
		apps = append(apps, previewApp{
			idpResourceID: idp.ResourceID,
			appID:         appID,
			appSecret:     secret,
			baseDomain:    baseDomain,
			fingerprint:   previewFingerprint(appID, secret, baseDomain),
		})
	}
	return apps, nil
}

func previewFingerprint(appID, secret, baseDomain string) string {
	sum := sha256.Sum256([]byte(appID + "\x00" + secret + "\x00" + baseDomain))
	return hex.EncodeToString(sum[:])
}

// noteProblem reports whether a repeated configuration problem should be logged
// again. It keeps a bad external URL or an App ID conflict from warning every
// tick while the operator fixes the configuration.
func (r *Runner) noteProblem(key, detail string) bool {
	r.problemMu.Lock()
	defer r.problemMu.Unlock()
	if r.problems == nil {
		r.problems = map[string]string{}
	}
	if r.problems[key] == detail {
		return false
	}
	r.problems[key] = detail
	return true
}

func (r *Runner) clearProblem(key string) {
	r.problemMu.Lock()
	defer r.problemMu.Unlock()
	delete(r.problems, key)
}

func (r *Runner) cleanup(ctx context.Context) {
	cutoff := r.now().Add(-r.retention)
	removed, err := r.stores.DeleteExpiredFeishuLinkPreviews(ctx, cutoff)
	if err != nil {
		slog.Warn("failed to clean expired Feishu link preview tokens", log.WithError(err))
		return
	}
	if removed > 0 {
		slog.Info("cleaned expired Feishu link preview tokens", slog.Int64("removed", removed))
	}
}

// refreshOnce processes one batch of due refresh requests. It groups tokens per
// app, packs at most ten tokens and one hundred distinct viewers into a
// batch_update call, and paces calls below the API's five-per-second limit.
func (r *Runner) refreshOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	now := r.now()
	due, err := r.stores.ListDueFeishuLinkPreviews(ctx, now, r.refreshBatchRows)
	if err != nil {
		slog.Warn("failed to list due Feishu link preview refreshes", log.WithError(err))
		return
	}
	if len(due) == 0 {
		return
	}
	apps, err := r.loadPreviewApps(ctx)
	if err != nil {
		slog.Warn("failed to load Feishu link preview apps for refresh", log.WithError(err))
		return
	}
	// Only apps that could own a preview connection refresh: an invalid
	// external URL or a channel conflict would send viewers to a callback
	// nobody answers. Their requests stay due and run when the app is usable
	// again.
	byAppID := make(map[string]previewApp, len(apps))
	for _, app := range r.allowedApps(ctx, apps) {
		byAppID[app.appID] = app
	}
	groups := make(map[string][]*store.DueFeishuLinkPreview)
	order := make([]string, 0)
	for _, row := range due {
		if row == nil {
			continue
		}
		if _, ok := groups[row.AppID]; !ok {
			order = append(order, row.AppID)
		}
		groups[row.AppID] = append(groups[row.AppID], row)
	}
	for _, appID := range order {
		rows := groups[appID]
		app, ok := byAppID[appID]
		if !ok {
			for _, row := range rows {
				r.recordRefresh(ctx, row, now, "the Feishu preview app is not enabled for link previews", "skipped")
			}
			continue
		}
		updater, err := r.refreshClient(app)
		if err != nil {
			for _, row := range rows {
				r.recordRefresh(ctx, row, now, "the Feishu preview client is not configured", "failed")
			}
			continue
		}
		planned := make([]*store.DueFeishuLinkPreview, 0, len(rows))
		for _, row := range rows {
			if len(row.Viewers) == 0 {
				r.recordRefresh(ctx, row, now, "", "skipped")
				continue
			}
			planned = append(planned, row)
		}
		for _, batch := range planRefreshBatches(planned) {
			if ctx.Err() != nil {
				return
			}
			// The attempt time must be taken when the call starts, not when the
			// tick began: several batches and paced sleeps can separate the two.
			// A success uses the start time for the race guard; a failure uses the
			// completion time so the retry backoff counts from the failure.
			attemptedAt := r.now()
			callCtx, cancel := context.WithTimeout(ctx, refreshCallTimeout)
			err := updater.BatchUpdateURLPreview(callCtx, batch.tokens, batch.openIDs)
			cancel()
			timestamp := attemptedAt
			if err != nil {
				timestamp = r.now()
				message := redactFeishuIDs(err.Error())
				slog.Warn("failed to refresh Feishu link previews",
					slog.String("app_id", appID), slog.Int("tokens", len(batch.tokens)), slog.String("error", message))
				for _, row := range batch.rows {
					r.recordRefresh(ctx, row, timestamp, message, "failed")
				}
			} else {
				for _, row := range batch.rows {
					r.recordRefresh(ctx, row, timestamp, "", "refreshed")
				}
			}
			if r.refreshPace > 0 {
				if err := sleepContext(ctx, r.refreshPace); err != nil {
					return
				}
			}
		}
	}
}

// refreshClient returns a cached Feishu client for one app. It is keyed by App
// ID and the credential fingerprint, so a changed secret builds a new client
// and a removed app's old client is never reused for a different secret.
func (r *Runner) refreshClient(app previewApp) (refreshUpdater, error) {
	r.mu.Lock()
	cached, ok := r.clients[app.appID]
	r.mu.Unlock()
	if ok && cached.fingerprint == app.fingerprint && cached.updater != nil {
		return cached.updater, nil
	}
	if r.newClient == nil {
		return nil, errors.New("the Feishu preview client factory is not configured")
	}
	updater := r.newClient(feishu.Config{
		AppID:      app.appID,
		AppSecret:  app.appSecret,
		BaseDomain: app.baseDomain,
	})
	if updater == nil {
		return nil, errors.New("the Feishu preview client factory returned nil")
	}
	r.mu.Lock()
	r.clients[app.appID] = cachedClient{fingerprint: app.fingerprint, updater: updater}
	r.mu.Unlock()
	return updater, nil
}

func (r *Runner) recordRefresh(ctx context.Context, row *store.DueFeishuLinkPreview, attemptedAt time.Time, refreshErr, outcome string) {
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := r.stores.RecordFeishuLinkPreviewRefresh(recordCtx, row.ID, attemptedAt, refreshErr); err != nil {
		slog.Warn("failed to record a Feishu link preview refresh result", log.WithError(err))
	}
	if r.metrics != nil {
		r.metrics.ObserveFeishuLinkPreviewRefresh(outcome)
	}
}

type refreshBatch struct {
	rows    []*store.DueFeishuLinkPreview
	tokens  []string
	openIDs []string
}

// planRefreshBatches packs due rows into batch_update calls. A batch never
// exceeds ten tokens or one hundred distinct open_ids; the union is deliberately
// explicit so a group never refreshes every member by omission.
func planRefreshBatches(rows []*store.DueFeishuLinkPreview) []refreshBatch {
	batches := make([]refreshBatch, 0)
	current := refreshBatch{}
	viewers := make(map[string]struct{})
	flush := func() {
		if len(current.rows) == 0 {
			return
		}
		current.openIDs = make([]string, 0, len(viewers))
		for id := range viewers {
			current.openIDs = append(current.openIDs, id)
		}
		slices.Sort(current.openIDs)
		batches = append(batches, current)
		current = refreshBatch{}
		viewers = make(map[string]struct{})
	}
	for _, row := range rows {
		if row == nil || len(row.Viewers) == 0 {
			continue
		}
		added := 0
		for _, id := range row.Viewers {
			if _, ok := viewers[id]; !ok {
				added++
			}
		}
		if len(current.rows) > 0 && (len(current.rows) >= maxRefreshTokens || len(viewers)+added > maxRefreshViewers) {
			flush()
		}
		current.rows = append(current.rows, row)
		current.tokens = append(current.tokens, row.Token)
		for _, id := range row.Viewers {
			if len(viewers) >= maxRefreshViewers {
				break
			}
			viewers[id] = struct{}{}
		}
	}
	flush()
	return batches
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
