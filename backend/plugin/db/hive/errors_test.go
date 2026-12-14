package hive

import (
	"errors"
	"testing"

	pkgerrors "github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

// fakeServerError is the shape gohive v2 builds for a failed status: an embedded
// error, and the server's message and code in exported fields of a type the
// package does not export. A test in this package cannot reach the real type, so
// the shape is reproduced here; the assertion is about the extraction contract,
// not about the dependency's internals.
type fakeServerError struct {
	error
	Message   string
	ErrorCode int
}

// TestServerErrorReadsTheServerMessage pins that the real message and code are
// recovered from the error's fields rather than from its rendering, which is a
// pointer-address dump.
func TestServerErrorReadsTheServerMessage(t *testing.T) {
	t.Parallel()

	err := fakeServerError{
		error:     errors.New("Error while executing query: TStatus({ErrorCode:0xc0001a2b3c})"),
		Message:   "Error while compiling statement: FAILED: SemanticException [Error 10072]: Database does not exist: gone",
		ErrorCode: 10072,
	}
	code, message, ok := serverError(err)
	require.True(t, ok)
	require.Equal(t, 10072, code)
	require.Contains(t, message, "Database does not exist")
}

// TestServerErrorWalksWrappedErrors pins that a caller wrapping the dependency's
// error does not hide it.
func TestServerErrorWalksWrappedErrors(t *testing.T) {
	t.Parallel()

	inner := fakeServerError{error: errors.New("raw"), Message: "Table not found 'orders'", ErrorCode: errTableNotExist}
	code, message, ok := serverError(pkgerrors.Wrap(inner, "failed to describe"))
	require.True(t, ok)
	require.Equal(t, errTableNotExist, code)
	require.Equal(t, "Table not found 'orders'", message)
}

// TestServerErrorReportsAPlainError pins the fallback: an error that is not the
// dependency's status (a transport failure, a context deadline) carries no server
// code, and says so rather than guessing one.
func TestServerErrorReportsAPlainError(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		nil,
		errors.New("context deadline exceeded"),
		errors.New(""),
	} {
		_, _, ok := serverError(err)
		require.False(t, ok)
	}
}

// TestServerErrorIgnoresAStructWithoutBothFields pins that a change in the
// dependency degrades to "no server error" instead of reading a half-match.
func TestServerErrorIgnoresAStructWithoutBothFields(t *testing.T) {
	t.Parallel()

	type onlyMessage struct {
		error
		Message string
	}
	_, _, ok := serverError(onlyMessage{Message: "x"})
	require.False(t, ok)
}

// TestFormatQueryErrorPrefersTheServerMessage pins what a user reads: the server's
// own sentence, with the statement and code for context, instead of the status
// dump gohive renders.
func TestFormatQueryErrorPrefersTheServerMessage(t *testing.T) {
	t.Parallel()

	err := fakeServerError{error: errors.New("TStatus({ErrorCode:0xc000})"), Message: "Database does not exist: gone", ErrorCode: errDatabaseNotExist}
	formatted := formatQueryError("DESCRIBE DATABASE `gone`", err)
	require.ErrorContains(t, formatted, "Database does not exist: gone")
	require.ErrorContains(t, formatted, "10072")
	require.NotContains(t, formatted.Error(), "TStatus")
}

// TestFormatQueryErrorKeepsTheQueryWithoutAServerMessage pins that a failure the
// server did not describe still names the statement that failed.
func TestFormatQueryErrorKeepsTheQueryWithoutAServerMessage(t *testing.T) {
	t.Parallel()

	formatted := formatQueryError("SHOW TABLES IN `hive_dev`", errors.New("dial tcp: connection refused"))
	require.ErrorContains(t, formatted, "SHOW TABLES IN `hive_dev`")
	require.ErrorContains(t, formatted, "connection refused")
}
