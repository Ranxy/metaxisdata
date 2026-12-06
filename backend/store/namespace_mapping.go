package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// NamespaceMappingMessage is the store representation of a namespace mapping.
type NamespaceMappingMessage struct {
	ID                 int64
	Namespace          string
	InstanceResourceID string
	DatabaseName       string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// FindNamespaceMappingMessage is the query filter for namespace mappings.
type FindNamespaceMappingMessage struct {
	ID        *int64
	Namespace *string
	Limit     *int
	Offset    *int
}

// CreateNamespaceMapping creates a new namespace mapping.
func (s *Store) CreateNamespaceMapping(ctx context.Context, msg *NamespaceMappingMessage) (*NamespaceMappingMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	var result NamespaceMappingMessage
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO namespace_mapping (namespace, instance_resource_id, database_name)
		VALUES ($1, $2, $3)
		RETURNING id, namespace, instance_resource_id, database_name, created_at, updated_at
	`, msg.Namespace, msg.InstanceResourceID, msg.DatabaseName).Scan(
		&result.ID, &result.Namespace, &result.InstanceResourceID, &result.DatabaseName,
		&result.CreatedAt, &result.UpdatedAt,
	); err != nil {
		return nil, errors.Wrap(err, "failed to create namespace mapping")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}
	return &result, nil
}

// GetNamespaceMapping returns a single namespace mapping.
func (s *Store) GetNamespaceMapping(ctx context.Context, find *FindNamespaceMappingMessage) (*NamespaceMappingMessage, error) {
	list, err := s.ListNamespaceMapping(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	if len(list) > 1 {
		return nil, common.Errorf(common.Conflict, "found %d namespace mappings with filter %+v, expect 1", len(list), find)
	}
	return list[0], nil
}

// ListNamespaceMapping returns namespace mappings matching the filter.
func (s *Store) ListNamespaceMapping(ctx context.Context, find *FindNamespaceMappingMessage) ([]*NamespaceMappingMessage, error) {
	if err := requireFind(find, "namespace mapping"); err != nil {
		return nil, err
	}
	where, args := []string{"TRUE"}, []any{}
	if find.ID != nil {
		where, args = append(where, fmt.Sprintf("id = $%d", len(args)+1)), append(args, *find.ID)
	}
	if find.Namespace != nil {
		where, args = append(where, fmt.Sprintf("namespace = $%d", len(args)+1)), append(args, *find.Namespace)
	}

	query := `
		SELECT id, namespace, instance_resource_id, database_name, created_at, updated_at
		FROM namespace_mapping
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY id ASC`
	if find.Limit != nil {
		query += fmt.Sprintf(" LIMIT %d", max(*find.Limit, 0))
	}
	if find.Offset != nil {
		query += fmt.Sprintf(" OFFSET %d", max(*find.Offset, 0))
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query namespace mappings")
	}
	defer rows.Close()

	var result []*NamespaceMappingMessage
	for rows.Next() {
		var msg NamespaceMappingMessage
		if err := rows.Scan(
			&msg.ID, &msg.Namespace, &msg.InstanceResourceID, &msg.DatabaseName,
			&msg.CreatedAt, &msg.UpdatedAt,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan namespace mapping")
		}
		result = append(result, &msg)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "rows iteration error")
	}
	return result, nil
}

// UpdateNamespaceMapping updates an existing namespace mapping.
//
// updateMask lists the proto field paths to write. An empty mask keeps the
// fields a proto3 caller cannot mark as absent: namespace and
// instance_resource_id are skipped when empty, while database_name is always
// written so it can be cleared.
func (s *Store) UpdateNamespaceMapping(ctx context.Context, id int64, msg *NamespaceMappingMessage, updateMask []string) (*NamespaceMappingMessage, error) {
	if len(updateMask) == 0 {
		if msg.Namespace != "" {
			updateMask = append(updateMask, "namespace")
		}
		if msg.InstanceResourceID != "" {
			updateMask = append(updateMask, "instance_resource_id")
		}
		updateMask = append(updateMask, "database_name")
	}

	sets, args := []string{}, []any{}
	for _, path := range updateMask {
		switch path {
		case "namespace":
			sets, args = append(sets, fmt.Sprintf("namespace = $%d", len(args)+1)), append(args, msg.Namespace)
		case "instance_resource_id":
			sets, args = append(sets, fmt.Sprintf("instance_resource_id = $%d", len(args)+1)), append(args, msg.InstanceResourceID)
		case "database_name":
			sets, args = append(sets, fmt.Sprintf("database_name = $%d", len(args)+1)), append(args, msg.DatabaseName)
		default:
			return nil, errors.Errorf("unsupported namespace mapping update mask %q", path)
		}
	}
	sets = append(sets, "updated_at = NOW()")

	args = append(args, id)

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	var result NamespaceMappingMessage
	if err := tx.QueryRowContext(ctx, `
		UPDATE namespace_mapping
		SET `+strings.Join(sets, ", ")+`
		WHERE id = $`+fmt.Sprintf("%d", len(args))+`
		RETURNING id, namespace, instance_resource_id, database_name, created_at, updated_at
	`, args...).Scan(
		&result.ID, &result.Namespace, &result.InstanceResourceID, &result.DatabaseName,
		&result.CreatedAt, &result.UpdatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, common.Errorf(common.NotFound, "namespace mapping %d not found", id)
		}
		return nil, errors.Wrap(err, "failed to update namespace mapping")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}
	return &result, nil
}

// DeleteNamespaceMapping deletes a namespace mapping by ID.
func (s *Store) DeleteNamespaceMapping(ctx context.Context, id int64) error {
	result, err := s.GetDB().ExecContext(ctx, `DELETE FROM namespace_mapping WHERE id = $1`, id)
	if err != nil {
		return errors.Wrap(err, "failed to delete namespace mapping")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "failed to get rows affected")
	}
	if n == 0 {
		return common.Errorf(common.NotFound, "namespace mapping %d not found", id)
	}
	return nil
}
