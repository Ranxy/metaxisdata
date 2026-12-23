package store

import (
	"database/sql"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ExternalLinkCodeTTL is how long a provider-level link code stays valid.
const ExternalLinkCodeTTL = 10 * time.Minute

// ExternalLinkCodeAlphabet omits characters that are easy to confuse when a
// person retypes the code from the product page.
const ExternalLinkCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// ExternalLinkCodeLength is the number of characters in a link code. Ten
// characters from a 32-character alphabet carry 50 bits.
const ExternalLinkCodeLength = 10

// Errors the channel bridge and ExternalAccountService distinguish without
// parsing messages.
var (
	ErrExternalLinkCodeInvalid          = errors.New("the link code is not valid")
	ErrExternalLinkCodeExpired          = errors.New("the link code has expired")
	ErrExternalLinkCodeProviderMismatch = errors.New("the link code belongs to another provider")
	ErrExternalIdentityConflict         = errors.New("this external account is already linked to another user")
	// ErrQualityAgentChannelIssuerMismatch means the channel has already frozen
	// an issuer from an earlier authenticated event and this event belongs to a
	// different tenant.
	ErrQualityAgentChannelIssuerMismatch = errors.New("the event belongs to another tenant")
)

// ExternalAccountMessage is one product user's external account. Platform
// identifiers stay server-side and are never exposed by the API.
type ExternalAccountMessage struct {
	ID                 int64
	ResourceID         string
	PrincipalID        int32
	Provider           storepb.ExternalProvider
	Issuer             string
	Subject            string
	DisplayName        string
	Status             storepb.ExternalAccountStatus
	LoginEnabled       bool
	LoginSource        storepb.ExternalLoginSource
	LoginLinkedAt      *time.Time
	RecognitionEnabled bool
	RecognitionSource  storepb.ExternalRecognitionSource
	RecognitionLinkedAt *time.Time
	LinkedBy           *int32
	LinkedAt           time.Time
	RevokedAt          *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	PrincipalName      string
	PrincipalActive    bool
	RecognizedChannels []ExternalAccountChannel
}

// ExternalAccountChannel is one agent channel whose bot recognizes an account.
type ExternalAccountChannel struct {
	ChannelID          int64
	ChannelResourceID  string
	ChannelDisplayName string
	BotName            string
	AgentID            int64
	AgentResourceID    string
	AgentDisplayName   string
}

// ExternalIdentifierMessage is one app- or channel-scoped external identifier.
type ExternalIdentifierMessage struct {
	ID           int64
	AccountID    int64
	AppID        string
	ChannelID    *int64
	AliasKind    string
	Alias        string
	DisplayName  string
	Origin       storepb.ExternalIdentifierOrigin
	Status       storepb.ExternalAccountStatus
	FirstSeenAt  time.Time
	LastSeenAt   time.Time
	RevokedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ExternalLinkCodeMessage is one created provider-level link code.
type ExternalLinkCodeMessage struct {
	ID              int64
	ResourceID      string
	WorkspaceID     string
	PrincipalID     int32
	Provider        storepb.ExternalProvider
	Code            string
	ExpiresAt       time.Time
	UsedAt          *time.Time
	UsedChannelID   *int64
	UsedAccountID   *int64
	SupersededAt    *time.Time
	CreatedAt       time.Time
}

// ExternalIdentityConflictMessage is one stored identity conflict.
type ExternalIdentityConflictMessage struct {
	ID                int64
	Kind              storepb.ExternalIdentityConflictKind
	WorkspaceID       string
	ChannelID         int64
	ChannelResourceID string
	PrincipalID       *int32
	AliasKind         string
	AliasAccountID    int64
	StableAccountID   int64
	Reason            string
	Occurrences       int32
	FirstSeenAt       time.Time
	LastSeenAt        time.Time
	CreatedAt         time.Time
}

const externalAccountColumns = `a.id, a.resource_id, a.principal_id, a.provider,
	a.issuer, a.subject, a.display_name, a.status, a.login_enabled, a.login_source,
	a.login_linked_at, a.recognition_enabled, a.recognition_source,
	a.recognition_linked_at, a.linked_by, a.linked_at, a.revoked_at, a.created_at,
	a.updated_at, COALESCE(p.name, ''),
	(COALESCE(p.deleted, FALSE) = FALSE AND COALESCE(p.type, '') = 'END_USER')`

const externalAccountFrom = `external_account a LEFT JOIN principal p ON p.id = a.principal_id`

func scanExternalAccount(scanner rowScanner) (*ExternalAccountMessage, error) {
	var (
		message         ExternalAccountMessage
		provider        int16
		status          int16
		loginSource     sql.NullInt16
		loginLinkedAt   sql.NullTime
		recognitionSrc  sql.NullInt16
		recognitionAt   sql.NullTime
		linkedBy        sql.NullInt32
		revokedAt       sql.NullTime
	)
	if err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.PrincipalID, &provider,
		&message.Issuer, &message.Subject, &message.DisplayName, &status,
		&message.LoginEnabled, &loginSource, &loginLinkedAt,
		&message.RecognitionEnabled, &recognitionSrc, &recognitionAt,
		&linkedBy, &message.LinkedAt, &revokedAt, &message.CreatedAt,
		&message.UpdatedAt, &message.PrincipalName, &message.PrincipalActive,
	); err != nil {
		return nil, err
	}
	message.Provider = storepb.ExternalProvider(provider)
	message.Status = storepb.ExternalAccountStatus(status)
	if loginSource.Valid {
		message.LoginSource = storepb.ExternalLoginSource(loginSource.Int16)
	}
	if loginLinkedAt.Valid {
		value := loginLinkedAt.Time
		message.LoginLinkedAt = &value
	}
	if recognitionSrc.Valid {
		message.RecognitionSource = storepb.ExternalRecognitionSource(recognitionSrc.Int16)
	}
	if recognitionAt.Valid {
		value := recognitionAt.Time
		message.RecognitionLinkedAt = &value
	}
	if linkedBy.Valid {
		value := linkedBy.Int32
		message.LinkedBy = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		message.RevokedAt = &value
	}
	return &message, nil
}
