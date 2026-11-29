package mssql

import (
	"fmt"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestIsCannotOpenDatabaseError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "typed cannot-open-database",
			err:  mssql.Error{Number: 4060},
			want: true,
		},
		{
			name: "wrapped typed cannot-open-database",
			err:  fmt.Errorf("read schema: %w", mssql.Error{Number: 4060}),
			want: true,
		},
		{
			name: "login message without the typed error",
			err:  errors.New(`mssql: login error: Cannot open database "it_app" that was requested by the login`),
			want: true,
		},
		{
			name: "other login failure",
			err:  errors.New(`mssql: login error: Login failed for user 'sa'`),
			want: false,
		},
		{
			name: "connection failure",
			err:  errors.New("dial tcp 127.0.0.1:1433: connect: connection refused"),
			want: false,
		},
		{
			name: "nil",
			want: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, isCannotOpenDatabaseError(test.err))
		})
	}
}
