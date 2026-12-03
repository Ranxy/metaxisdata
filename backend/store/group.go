package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// FindGroupMessage is the message for finding groups.
type FindGroupMessage struct {
	Email  *string
	Filter *ListResourceFilter

	Limit  *int
	Offset *int
}

// UpdateGroupMessage is the message to update a group.
type UpdateGroupMessage struct {
	Title       *string
	Description *string
	Payload     *storepb.GroupPayload
}

// GroupMessage is the message for a group.
type GroupMessage struct {
	Email       string
	Title       string
	Description string
	Payload     *storepb.GroupPayload
}

// GetGroup gets a group.
func (s *Store) GetGroup(ctx context.Context, email string) (*GroupMessage, error) {
	if v, ok := s.groupCache.Get(email); ok && !s.cacheDisabled {
		return v, nil
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	groups, err := s.listGroupImpl(ctx, tx, &FindGroupMessage{
		Email: &email,
	})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if len(groups) == 0 {
		return nil, nil
	} else if len(groups) > 1 {
		return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("found %d groups with email %+v, expect 1", len(groups), email)}
	}
	return groups[0], nil
}

// ListGroups list all groups.
func (s *Store) ListGroups(ctx context.Context, find *FindGroupMessage) ([]*GroupMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	groups, err := s.listGroupImpl(ctx, tx, find)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	for _, group := range groups {
		s.groupCache.Add(group.Email, group)
	}
	return groups, nil
}

func (*Store) listGroupImpl(ctx context.Context, q Queryer, find *FindGroupMessage) ([]*GroupMessage, error) {
	where, args := []string{"TRUE"}, []any{}
	if filter := find.Filter; filter != nil {
		where = append(where, filter.Where)
		args = append(args, filter.Args...)
	}
	if v := find.Email; v != nil {
		where, args = append(where, fmt.Sprintf("email = $%d", len(args)+1)), append(args, *v)
	}

	query := `
	SELECT
		user_group.email,
		user_group.name,
		user_group.description,
		user_group.payload
	FROM user_group WHERE ` + strings.Join(where, " AND ") + ` ORDER BY email`
	if v := find.Limit; v != nil {
		args = append(args, max(*v, 0))
		query += fmt.Sprintf(" LIMIT $%d", len(args))
	}
	if v := find.Offset; v != nil {
		args = append(args, max(*v, 0))
		query += fmt.Sprintf(" OFFSET $%d", len(args))
	}

	var groups []*GroupMessage
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var group GroupMessage
		var payload []byte
		if err := rows.Scan(
			&group.Email,
			&group.Title,
			&group.Description,
			&payload,
		); err != nil {
			return nil, err
		}
		groupPayload := storepb.GroupPayload{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(payload, &groupPayload); err != nil {
			return nil, err
		}
		group.Payload = &groupPayload
		groups = append(groups, &group)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return groups, nil
}

// UpdateGroup updates a group.
func (s *Store) UpdateGroup(ctx context.Context, email string, patch *UpdateGroupMessage) (*GroupMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	set, args := []string{}, []any{}

	if v := patch.Title; v != nil {
		set, args = append(set, fmt.Sprintf("name = $%d", len(args)+1)), append(args, *v)
	}
	if v := patch.Description; v != nil {
		set, args = append(set, fmt.Sprintf("description = $%d", len(args)+1)), append(args, *v)
	}
	if v := patch.Payload; v != nil {
		payload, err := protojson.Marshal(v)
		if err != nil {
			return nil, err
		}
		set, args = append(set, fmt.Sprintf("payload = $%d", len(args)+1)), append(args, payload)
	}
	args = append(args, email)

	var group GroupMessage
	var payload []byte

	if err := tx.QueryRowContext(ctx, fmt.Sprintf(`
		UPDATE user_group
		SET %s
		WHERE email = $%d
		RETURNING
			email,
			name,
			description,
			payload
		`, strings.Join(set, ", "), len(set)+1), args...).Scan(
		&group.Email,
		&group.Title,
		&group.Description,
		&payload,
	); err != nil {
		return nil, err
	}

	groupPayload := storepb.GroupPayload{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(payload, &groupPayload); err != nil {
		return nil, err
	}
	group.Payload = &groupPayload

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}

	s.groupCache.Add(group.Email, &group)
	s.bumpAuthorizationGeneration()
	return &group, nil
}

// GetGroupByName resolves a group resource name (`groups/{email}`). It backs
// IAM binding validation and member expansion.
func (s *Store) GetGroupByName(ctx context.Context, name string) (*GroupMessage, error) {
	email, err := common.GetGroupEmail(name)
	if err != nil {
		return nil, err
	}
	return s.GetGroup(ctx, email)
}

// CreateGroup creates a group. The email is the primary key, so a duplicate is
// reported as a conflict rather than an internal error.
func (s *Store) CreateGroup(ctx context.Context, group *GroupMessage) (*GroupMessage, error) {
	payload, err := protojson.Marshal(group.Payload)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal group payload")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO user_group (email, name, description, payload)
		VALUES ($1, $2, $3, $4)
	`,
		group.Email,
		group.Title,
		group.Description,
		payload,
	); err != nil {
		if isUniqueViolation(err) {
			return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("group %q already exists", group.Email)}
		}
		return nil, err
	}
	s.groupCache.Add(group.Email, group)
	s.bumpAuthorizationGeneration()
	return group, nil
}

// lockGroupForBinding takes a shared row lock on a group a policy or grant write
// is about to name, and refuses a group that no longer exists. The group delete
// holds FOR UPDATE while it reads the references, so the two serialize: either
// the binding commits first (the delete sees it) or the delete commits first and
// this write fails instead of storing a reference nothing can resolve.
func lockGroupForBinding(ctx context.Context, tx *sql.Tx, email string) error {
	var lockedEmail string
	if err := tx.QueryRowContext(ctx,
		`SELECT email FROM user_group WHERE email = $1 FOR SHARE`, email).Scan(&lockedEmail); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return common.Errorf(common.Invalid, "group %q no longer exists; reload and try again", email)
		}
		return errors.Wrap(err, "failed to lock the group")
	}
	return nil
}

// GroupDeleteGuard reports what still names a group when a delete refuses.
type GroupDeleteGuard struct {
	// PolicyNames are the policy resources whose IAM bindings name the group.
	PolicyNames []string
	// GrantScopes are the scopes whose iam_grant row names the group.
	GrantScopes []string
	// ReportShares counts the reports shared with the group.
	ReportShares int64
}

// DeleteGroupGuarded deletes a group only when nothing still names it: no IAM
// policy binding, no scoped grant and no report share. The check and the delete
// are one transaction: the group row is locked FOR UPDATE and every reference is
// read under that lock, while the writers that can create one -- the workspace
// policy, grant creation and ReplaceReportShares -- take FOR SHARE on the group
// rows they bind. Either the reference commits first (this delete sees it and
// refuses) or it waits for this lock and then fails because the group is gone.
// Without the lock a check-then-delete could pass its reads and still race an
// incoming binding, leaving a grant or share that names a deleted group (and
// resurrecting it when the email is re-created).
//
// It reports whether a row was deleted and what blocked it otherwise; deleted
// false with an empty guard means the group does not exist.
func (s *Store) DeleteGroupGuarded(ctx context.Context, email string) (deleted bool, guard GroupDeleteGuard, err error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to begin the group delete")
	}
	defer func() { _ = tx.Rollback() }()

	var lockedEmail string
	if err := tx.QueryRowContext(ctx,
		`SELECT email FROM user_group WHERE email = $1 FOR UPDATE`, email).Scan(&lockedEmail); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, GroupDeleteGuard{}, nil
		}
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to lock the group")
	}
	member := common.FormatGroupEmail(email)
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM report_share WHERE member = $1`, member).Scan(&guard.ReportShares); err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to count the group report shares")
	}
	policies, err := policiesUsingMember(ctx, tx, member)
	if err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to read the policies using the group")
	}
	for _, policy := range policies {
		guard.PolicyNames = append(guard.PolicyNames, policy.Resource)
	}
	guard.GrantScopes, err = grantScopes(ctx, tx,
		`SELECT resource_type, resource_id FROM iam_grant WHERE member = $1 ORDER BY id`, member)
	if err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to read the grants using the group")
	}
	if len(guard.PolicyNames) > 0 || len(guard.GrantScopes) > 0 || guard.ReportShares > 0 {
		return false, guard, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_group WHERE email = $1`, email); err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to delete the group")
	}
	if err := tx.Commit(); err != nil {
		return false, GroupDeleteGuard{}, errors.Wrap(err, "failed to commit the group delete")
	}
	s.groupCache.Remove(email)
	s.bumpAuthorizationGeneration()
	return true, GroupDeleteGuard{}, nil
}
