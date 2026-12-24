package state

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"sync"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// OAuth sign-in pending bounds. A started flow and an account choice are both
// single-use browser-bound capabilities and deliberately short-lived.
const (
	// OAuthFlowTTL is how long a started OAuth authorization-code flow stays
	// completable.
	OAuthFlowTTL = 10 * time.Minute
	// OAuthChoiceTTL is how long the account choice page's pending identity stays
	// answerable.
	OAuthChoiceTTL = 15 * time.Minute
	// oauthFlowCapacity bounds the in-flight flows held in memory. The anonymous
	// StartOAuth budget admits at most (ceil(OAuthFlowTTL/throttleWindow)+1) ×
	// oauthStartGlobalLimit = 11 × 300 = 3300 flows while one is still usable, so
	// this ceiling leaves room for the signed-in CONNECT and TEST flows too.
	oauthFlowCapacity = 8192
	// oauthChoiceCapacity bounds the pending choices. A choice comes from a
	// completed provider callback, which needs a flow this server issued, so the
	// flow ceiling bounds it as well; this is only a backstop.
	oauthChoiceCapacity = 8192
)

// OAuthIntent says what a started OAuth flow should do on completion.
type OAuthIntent string

const (
	// OAuthIntentLogin signs in, auto-claims by email, or asks for a choice.
	OAuthIntentLogin OAuthIntent = "LOGIN"
	// OAuthIntentConnect attaches the external account to the signed-in caller.
	OAuthIntentConnect OAuthIntent = "CONNECT"
	// OAuthIntentTest reports the resolved identity without changing any account.
	OAuthIntentTest OAuthIntent = "TEST"
)

// OAuth pending lifecycle errors.
var (
	// ErrOAuthFlowNotFound means the state is unknown, already consumed or
	// evicted.
	ErrOAuthFlowNotFound = errors.New("oauth flow not found")
	// ErrOAuthFlowExpired means the flow is past its lifetime.
	ErrOAuthFlowExpired = errors.New("oauth flow expired")
	// ErrOAuthFlowBrowserMismatch means the oauth_flow cookie does not match the
	// browser that started the flow.
	ErrOAuthFlowBrowserMismatch = errors.New("oauth flow does not belong to this browser")
	// ErrOAuthChoiceNotFound means the choice token is unknown, already consumed
	// or evicted.
	ErrOAuthChoiceNotFound = errors.New("oauth account choice not found")
	// ErrOAuthChoiceExpired means the choice is past its lifetime.
	ErrOAuthChoiceExpired = errors.New("oauth account choice expired")
	// ErrOAuthChoiceBrowserMismatch means the oauth_choice cookie does not match
	// the browser that completed the provider callback.
	ErrOAuthChoiceBrowserMismatch = errors.New("oauth account choice does not belong to this browser")
)

// hashBrowserSecret returns the SHA-256 hex digest a browser-bound secret is
// stored and compared by. The secret is a high-entropy random string, so a
// digest is enough; the plaintext lives only in the browser's HttpOnly cookie.
func hashBrowserSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func browserSecretMatches(expectedHash, secret string) bool {
	if expectedHash == "" || secret == "" {
		return false
	}
	actual := []byte(hashBrowserSecret(secret))
	expected := []byte(expectedHash)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// OAuthFlow is one started authorization-code flow. It keeps the PKCE verifier
// and the redirect target server-side; the browser only carries the opaque state
// back from the provider and the HttpOnly cookie binds the callback to it.
type OAuthFlow struct {
	State         string
	IDPResourceID string
	Provider      storepb.ExternalProvider
	Intent        OAuthIntent
	// PrincipalID is the signed-in caller a CONNECT or TEST flow belongs to;
	// zero for an anonymous LOGIN.
	PrincipalID  int32
	Redirect     string
	CodeVerifier string
	// BrowserSecretHash is the digest of the secret carried in the oauth_flow
	// cookie.
	BrowserSecretHash string
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

// OAuthFlowInput starts one flow. The state and browser secret are assigned by
// the store.
type OAuthFlowInput struct {
	IDPResourceID string
	Provider      storepb.ExternalProvider
	Intent        OAuthIntent
	PrincipalID   int32
	Redirect      string
	CodeVerifier  string
}

// OAuthFlowStore holds in-flight OAuth flows. Like every other cache in this
// package it is process-local, so a deployment with several replicas must pin a
// browser's sign-in to a single replica (or front them with sticky routing).
type OAuthFlowStore struct {
	mu    sync.Mutex
	flows map[string]*OAuthFlow
}

func newOAuthFlowStore() *OAuthFlowStore {
	return &OAuthFlowStore{flows: map[string]*OAuthFlow{}}
}

// Create stores a new flow and returns the record plus the browser secret to
// put in the oauth_flow cookie. A state that collides with a live flow is
// redrawn, so the returned state is always fresh.
func (s *OAuthFlowStore) Create(input OAuthFlowInput, now time.Time) (OAuthFlow, string, error) {
	if input.IDPResourceID == "" {
		return OAuthFlow{}, "", errors.New("an oauth flow needs an identity provider")
	}
	browserSecret, err := randomCode()
	if err != nil {
		return OAuthFlow{}, "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for range codeAttempts {
		state, err := randomCode()
		if err != nil {
			return OAuthFlow{}, "", err
		}
		if _, ok := s.flows[state]; ok {
			continue
		}

		s.pruneLocked(now)

		flow := &OAuthFlow{
			State:             state,
			IDPResourceID:     input.IDPResourceID,
			Provider:          input.Provider,
			Intent:            input.Intent,
			PrincipalID:       input.PrincipalID,
			Redirect:          input.Redirect,
			CodeVerifier:      input.CodeVerifier,
			BrowserSecretHash: hashBrowserSecret(browserSecret),
			CreatedAt:         now,
			ExpiresAt:         now.Add(OAuthFlowTTL),
		}
		s.flows[state] = flow
		return *flow, browserSecret, nil
	}
	return OAuthFlow{}, "", errors.New("failed to allocate a unique oauth state")
}

// Consume validates a callback's state and browser cookie and removes the flow:
// a state completes exactly once. A wrong browser is refused without consuming
// the flow, so an attacker who forwards a callback URL cannot cancel the
// legitimate browser's sign-in.
func (s *OAuthFlowStore) Consume(state, browserSecret string, now time.Time) (OAuthFlow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	flow, ok := s.flows[state]
	if !ok {
		return OAuthFlow{}, ErrOAuthFlowNotFound
	}
	if !now.Before(flow.ExpiresAt) {
		delete(s.flows, state)
		return OAuthFlow{}, ErrOAuthFlowExpired
	}
	if !browserSecretMatches(flow.BrowserSecretHash, browserSecret) {
		return OAuthFlow{}, ErrOAuthFlowBrowserMismatch
	}
	answer := *flow
	delete(s.flows, state)
	return answer, nil
}

// pruneLocked drops expired flows and, when the store is still at its capacity,
// the oldest one. Only Create grows the store, so dropping one entry per call
// holds the ceiling.
func (s *OAuthFlowStore) pruneLocked(now time.Time) {
	for state, flow := range s.flows {
		if !now.Before(flow.ExpiresAt) {
			delete(s.flows, state)
		}
	}
	if len(s.flows) < oauthFlowCapacity {
		return
	}

	var oldest *OAuthFlow
	for _, flow := range s.flows {
		if oldest == nil || flow.CreatedAt.Before(oldest.CreatedAt) {
			oldest = flow
		}
	}
	if oldest != nil {
		delete(s.flows, oldest.State)
	}
}

// OAuthChoiceIdentity is the resolved external identity waiting for the visitor
// to bind it to an existing account or create a new one. It carries everything
// the choice RPCs need, so they do not have to replay the provider's user info.
type OAuthChoiceIdentity struct {
	Provider    storepb.ExternalProvider
	Issuer      string
	Subject     string
	AppID       string
	AliasKind   string
	Alias       string
	DisplayName string
	Email       string
	Phone       string
	Groups      []string
	HasGroups   bool
}

// OAuthChoice is a pending account choice. The token is carried in the choice
// page URL and the browser-bound secret in the HttpOnly oauth_choice cookie;
// both are required.
type OAuthChoice struct {
	Token             string
	ProviderTitle     string
	Identity          OAuthChoiceIdentity
	Redirect          string
	BrowserSecretHash string
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

// OAuthChoiceInput creates one pending choice. The token and browser secret are
// assigned by the store.
type OAuthChoiceInput struct {
	ProviderTitle string
	Identity      OAuthChoiceIdentity
	Redirect      string
}

// OAuthChoiceStore holds pending account choices. It shares the process-local
// and single-replica caveats of OAuthFlowStore.
type OAuthChoiceStore struct {
	mu      sync.Mutex
	choices map[string]*OAuthChoice
}

func newOAuthChoiceStore() *OAuthChoiceStore {
	return &OAuthChoiceStore{choices: map[string]*OAuthChoice{}}
}

// Create stores a pending choice and returns the record plus the browser secret
// for the oauth_choice cookie.
func (s *OAuthChoiceStore) Create(input OAuthChoiceInput, now time.Time) (OAuthChoice, string, error) {
	browserSecret, err := randomCode()
	if err != nil {
		return OAuthChoice{}, "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for range codeAttempts {
		token, err := randomCode()
		if err != nil {
			return OAuthChoice{}, "", err
		}
		if _, ok := s.choices[token]; ok {
			continue
		}

		s.pruneLocked(now)

		choice := &OAuthChoice{
			Token:             token,
			ProviderTitle:     input.ProviderTitle,
			Identity:          cloneOAuthChoiceIdentity(input.Identity),
			Redirect:          input.Redirect,
			BrowserSecretHash: hashBrowserSecret(browserSecret),
			CreatedAt:         now,
			ExpiresAt:         now.Add(OAuthChoiceTTL),
		}
		s.choices[token] = choice
		return cloneOAuthChoice(*choice), browserSecret, nil
	}
	return OAuthChoice{}, "", errors.New("failed to allocate a unique oauth account choice token")
}

// Get returns a pending choice without consuming it, so the choice and bind
// pages can render what is about to be bound. A wrong browser or an expired
// choice is refused.
func (s *OAuthChoiceStore) Get(token, browserSecret string, now time.Time) (OAuthChoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	choice, ok := s.choices[token]
	if !ok {
		return OAuthChoice{}, ErrOAuthChoiceNotFound
	}
	if !now.Before(choice.ExpiresAt) {
		delete(s.choices, token)
		return OAuthChoice{}, ErrOAuthChoiceExpired
	}
	if !browserSecretMatches(choice.BrowserSecretHash, browserSecret) {
		return OAuthChoice{}, ErrOAuthChoiceBrowserMismatch
	}
	return cloneOAuthChoice(*choice), nil
}

// Take validates a choice and removes it atomically: binding or creating an
// account claims the choice exactly once. A wrong browser is refused without
// consuming the choice. A caller whose subsequent store write fails may put the
// claimed choice back with Restore so it stays retryable.
func (s *OAuthChoiceStore) Take(token, browserSecret string, now time.Time) (OAuthChoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	choice, ok := s.choices[token]
	if !ok {
		return OAuthChoice{}, ErrOAuthChoiceNotFound
	}
	if !now.Before(choice.ExpiresAt) {
		delete(s.choices, token)
		return OAuthChoice{}, ErrOAuthChoiceExpired
	}
	if !browserSecretMatches(choice.BrowserSecretHash, browserSecret) {
		return OAuthChoice{}, ErrOAuthChoiceBrowserMismatch
	}
	answer := cloneOAuthChoice(*choice)
	delete(s.choices, token)
	return answer, nil
}

// Restore puts a claimed choice back after a failed bind or create so the
// browser can retry. It never revives an expired choice or overwrites a live
// one.
func (s *OAuthChoiceStore) Restore(choice OAuthChoice, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if choice.Token == "" || !now.Before(choice.ExpiresAt) {
		return
	}
	if _, ok := s.choices[choice.Token]; ok {
		return
	}
	restored := cloneOAuthChoice(choice)
	s.choices[restored.Token] = &restored
}

// Cancel discards a pending choice if the browser matches. A mismatch is
// reported like an unknown token, so the cancel call cannot probe whether a
// token exists.
func (s *OAuthChoiceStore) Cancel(token, browserSecret string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	choice, ok := s.choices[token]
	if !ok {
		return ErrOAuthChoiceNotFound
	}
	if !now.Before(choice.ExpiresAt) {
		delete(s.choices, token)
		return ErrOAuthChoiceExpired
	}
	if !browserSecretMatches(choice.BrowserSecretHash, browserSecret) {
		return ErrOAuthChoiceNotFound
	}
	delete(s.choices, token)
	return nil
}

func cloneOAuthChoiceIdentity(identity OAuthChoiceIdentity) OAuthChoiceIdentity {
	if identity.Groups != nil {
		identity.Groups = append([]string(nil), identity.Groups...)
	}
	return identity
}

func cloneOAuthChoice(choice OAuthChoice) OAuthChoice {
	choice.Identity = cloneOAuthChoiceIdentity(choice.Identity)
	return choice
}

func (s *OAuthChoiceStore) pruneLocked(now time.Time) {
	for token, choice := range s.choices {
		if !now.Before(choice.ExpiresAt) {
			delete(s.choices, token)
		}
	}
	if len(s.choices) < oauthChoiceCapacity {
		return
	}

	var oldest *OAuthChoice
	for _, choice := range s.choices {
		if oldest == nil || choice.CreatedAt.Before(oldest.CreatedAt) {
			oldest = choice
		}
	}
	if oldest != nil {
		delete(s.choices, oldest.Token)
	}
}
