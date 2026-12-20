package dataquality

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
)

// The codes are persisted and mapped to localized text, so each classification is
// pinned independently of the driver that produced it.
func TestClassifyErrorCodes(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "bad data keeps its own code",
			err:  badData("the query result has no %q column", "total_rows"),
			want: ErrCodeBadData,
		},
		{
			name: "no read-only data source",
			err:  fmt.Errorf("instance %q: %w", "instances/ins1", dbfactory.ErrNoReadOnlyDataSource),
			want: ErrCodeNoReadOnly,
		},
		{
			name: "deadline exceeded",
			err:  fmt.Errorf("query failed: %w", context.DeadlineExceeded),
			want: ErrCodeTimeout,
		},
		{
			name: "context canceled",
			err:  context.Canceled,
			want: ErrCodeTimeout,
		},
		{
			name: "postgres invalid password",
			err:  &pgconn.PgError{Code: "28P01", Message: "password authentication failed"},
			want: ErrCodeAuth,
		},
		{
			name: "postgres invalid authorization",
			err:  &pgconn.PgError{Code: "28000"},
			want: ErrCodeAuth,
		},
		{
			name: "postgres insufficient privilege",
			err:  &pgconn.PgError{Code: "42501"},
			want: ErrCodePermission,
		},
		{
			name: "postgres missing database",
			err:  &pgconn.PgError{Code: "3D000"},
			want: ErrCodeConnection,
		},
		{
			name: "postgres connection failure",
			err:  &pgconn.PgError{Code: "08006"},
			want: ErrCodeConnection,
		},
		{
			name: "postgres too many connections",
			err:  &pgconn.PgError{Code: "53300"},
			want: ErrCodeConnection,
		},
		{
			name: "postgres statement timeout",
			err:  &pgconn.PgError{Code: "57014"},
			want: ErrCodeTimeout,
		},
		{
			name: "postgres out of memory",
			err:  &pgconn.PgError{Code: "53200"},
			want: ErrCodeLimitExceeded,
		},
		{
			name: "mysql access denied",
			err:  &mysql.MySQLError{Number: 1045, Message: "Access denied"},
			want: ErrCodeAuth,
		},
		{
			name: "mysql database access denied",
			err:  &mysql.MySQLError{Number: 1044},
			want: ErrCodePermission,
		},
		{
			name: "mysql table access denied",
			err:  &mysql.MySQLError{Number: 1142},
			want: ErrCodePermission,
		},
		{
			name: "mysql cannot connect",
			err:  &mysql.MySQLError{Number: 2003},
			want: ErrCodeConnection,
		},
		{
			name: "mysql server gone",
			err:  &mysql.MySQLError{Number: 2006},
			want: ErrCodeConnection,
		},
		{
			name: "mysql max execution time",
			err:  &mysql.MySQLError{Number: 3024},
			want: ErrCodeTimeout,
		},
		{
			name: "sql server login failed",
			err:  mssql.Error{Number: 18456, Message: "Login failed for user"},
			want: ErrCodeAuth,
		},
		{
			name: "sql server permission denied",
			err:  mssql.Error{Number: 229},
			want: ErrCodePermission,
		},
		{
			name: "sql server cannot open database",
			err:  mssql.Error{Number: 4060},
			want: ErrCodeConnection,
		},
		{
			name: "sql server lock timeout",
			err:  mssql.Error{Number: 1222},
			want: ErrCodeTimeout,
		},
		{
			name: "clickhouse unknown user",
			err:  &clickhouse.Exception{Code: 192, Name: "UNKNOWN_USER", Message: "user dq does not exist"},
			want: ErrCodeAuth,
		},
		{
			name: "clickhouse access denied",
			err:  &clickhouse.Exception{Code: 497, Name: "ACCESS_DENIED", Message: "dq: Not enough privileges"},
			want: ErrCodePermission,
		},
		{
			name: "clickhouse timeout exceeded",
			err:  &clickhouse.Exception{Code: 159, Name: "TIMEOUT_EXCEEDED", Message: "Timeout exceeded"},
			want: ErrCodeTimeout,
		},
		{
			name: "clickhouse memory limit exceeded",
			err:  &clickhouse.Exception{Code: 241, Name: "MEMORY_LIMIT_EXCEEDED", Message: "Memory limit exceeded"},
			want: ErrCodeLimitExceeded,
		},
		{
			name: "clickhouse cannot parse number",
			err:  &clickhouse.Exception{Code: 72, Name: "CANNOT_PARSE_NUMBER", Message: "Cannot parse number"},
			want: ErrCodeBadValue,
		},
		{
			name: "clickhouse syntax error",
			err:  &clickhouse.Exception{Code: 62, Name: "SYNTAX_ERROR", Message: "Syntax error"},
			want: ErrCodeSQLSyntax,
		},
		{
			name: "wrapped clickhouse exception",
			err:  fmt.Errorf("execute rule 7: %w", &clickhouse.Exception{Code: 516, Name: "AUTHENTICATION_FAILED"}),
			want: ErrCodeAuth,
		},
		{
			name: "clickhouse http memory limit",
			err:  errors.New(`[HTTP 500] response body: "Code: 241. DB::Exception: Memory limit exceeded (MEMORY_LIMIT_EXCEEDED)"`),
			want: ErrCodeLimitExceeded,
		},
		{
			// The body's opening frame is the server's answer even when its message
			// quotes another code.
			name: "clickhouse http syntax error quoting another code",
			err:  errors.New(`[HTTP 500] response body: "Code: 62. DB::Exception: Syntax error near 'Code: 497.' (SYNTAX_ERROR)"`),
			want: ErrCodeSQLSyntax,
		},
		{
			// A server code decides before the text heuristics do, so a word inside
			// the exception message cannot reclassify it.
			name: "clickhouse server code beats a timeout word in the message",
			err:  errors.New(`[HTTP 500] response body: "Code: 62. DB::Exception: Syntax error near 'timeout' (SYNTAX_ERROR)"`),
			want: ErrCodeSQLSyntax,
		},
		{
			// The frame anchors on the start of the body: an exception message that
			// quotes a code is not the server's answer.
			name: "clickhouse code inside the body message is not a server code",
			err:  errors.New(`[HTTP 500] response body: "DB::Exception: Syntax error near 'Code: 62.' (SYNTAX_ERROR)"`),
			want: ErrCodeExecution,
		},
		{
			// The driver quotes the executed query into its own errors, so a query
			// text carrying a code must not be read as the server's answer.
			name: "clickhouse code quoted in the query text is not a server code",
			err:  errors.New(`failed to execute query "SELECT 'Code: 497.'": column "amount" does not exist`),
			want: ErrCodeExecution,
		},
		{
			name: "clickhouse code without a closing period is not a server code",
			err:  errors.New(`[HTTP 500] response body: "Code: 497 DB::Exception: column does not exist"`),
			want: ErrCodeExecution,
		},
		{
			// An unverified code falls through to the text heuristics.
			name: "clickhouse unknown native code falls through to text",
			err:  &clickhouse.Exception{Code: 999, Message: "read timed out"},
			want: ErrCodeTimeout,
		},
		{
			name: "clickhouse unknown http code falls through to text",
			err:  errors.New(`[HTTP 500] response body: "Code: 999. DB::Exception: connection refused"`),
			want: ErrCodeConnection,
		},
		{
			name: "clickhouse unknown native code with no text marker is execution",
			err:  &clickhouse.Exception{Code: 999, Message: "something odd"},
			want: ErrCodeExecution,
		},
		{
			name: "clickhouse unknown http code with no text marker is execution",
			err:  errors.New(`[HTTP 500] response body: "Code: 999. DB::Exception: something odd"`),
			want: ErrCodeExecution,
		},
		{
			name: "dial failure in text",
			err:  errors.New("dial tcp 10.0.0.1:3306: connect: connection refused"),
			want: ErrCodeConnection,
		},
		{
			name: "io timeout in text",
			err:  errors.New("read tcp 10.0.0.1:3306: i/o timeout"),
			want: ErrCodeTimeout,
		},
		{
			name: "access denied in text",
			err:  errors.New("Access denied for user 'dq'@'%'"),
			want: ErrCodeAuth,
		},
		{
			name: "permission denied in text",
			err:  errors.New("permission denied for table orders"),
			want: ErrCodePermission,
		},
		{
			name: "unclassified driver error",
			err:  errors.New("column \"amount\" does not exist"),
			want: ErrCodeExecution,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, message := ClassifyError(test.err)
			require.Equal(t, test.want, code)
			require.NotEmpty(t, message)
		})
	}
}

// The verified ClickHouse server exception codes are an outside spec: the engine
// defines them, so each code is pinned by number to the class it maps to. The
// HTTP body frame reaches the same mapping through TestClassifyErrorCodes.
func TestClassifyErrorClickHouseExceptionCodes(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		code int32
		want string
	}{
		// Auth.
		{name: "UNKNOWN_USER", code: 192, want: ErrCodeAuth},
		{name: "WRONG_PASSWORD", code: 193, want: ErrCodeAuth},
		{name: "REQUIRED_PASSWORD", code: 194, want: ErrCodeAuth},
		{name: "AUTHENTICATION_FAILED", code: 516, want: ErrCodeAuth},
		// Permission.
		{name: "DATABASE_ACCESS_DENIED", code: 291, want: ErrCodePermission},
		{name: "PATH_ACCESS_DENIED", code: 481, want: ErrCodePermission},
		{name: "DICTIONARY_ACCESS_DENIED", code: 482, want: ErrCodePermission},
		{name: "ACCESS_DENIED", code: 497, want: ErrCodePermission},
		{name: "RESOURCE_ACCESS_DENIED", code: 673, want: ErrCodePermission},
		// Timeout.
		{name: "TIMEOUT_EXCEEDED", code: 159, want: ErrCodeTimeout},
		{name: "SOCKET_TIMEOUT", code: 209, want: ErrCodeTimeout},
		{name: "QUERY_WAS_CANCELLED", code: 394, want: ErrCodeTimeout},
		// Limit.
		{name: "TOO_MANY_ROWS", code: 158, want: ErrCodeLimitExceeded},
		{name: "TOO_MANY_SIMULTANEOUS_QUERIES", code: 202, want: ErrCodeLimitExceeded},
		{name: "MEMORY_LIMIT_EXCEEDED", code: 241, want: ErrCodeLimitExceeded},
		{name: "TOO_MANY_BYTES", code: 307, want: ErrCodeLimitExceeded},
		{name: "RECEIVED_ERROR_TOO_MANY_REQUESTS", code: 364, want: ErrCodeLimitExceeded},
		{name: "TOO_MANY_ROWS_OR_BYTES", code: 396, want: ErrCodeLimitExceeded},
		// Bad value.
		{name: "CANNOT_PARSE_TEXT", code: 6, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_INPUT_ASSERTION_FAILED", code: 27, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_DATE", code: 38, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_DATETIME", code: 41, want: ErrCodeBadValue},
		{name: "ILLEGAL_TYPE_OF_ARGUMENT", code: 43, want: ErrCodeBadValue},
		{name: "TYPE_MISMATCH", code: 53, want: ErrCodeBadValue},
		{name: "ARGUMENT_OUT_OF_BOUND", code: 69, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_NUMBER", code: 72, want: ErrCodeBadValue},
		{name: "VALUE_IS_OUT_OF_RANGE_OF_DATA_TYPE", code: 321, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_UUID", code: 376, want: ErrCodeBadValue},
		{name: "DECIMAL_OVERFLOW", code: 407, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_DOMAIN_VALUE_FROM_STRING", code: 441, want: ErrCodeBadValue},
		{name: "CANNOT_PARSE_BOOL", code: 467, want: ErrCodeBadValue},
		// Syntax.
		{name: "SYNTAX_ERROR", code: 62, want: ErrCodeSQLSyntax},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, message := ClassifyError(&clickhouse.Exception{Code: test.code})
			require.Equal(t, test.want, code)
			require.NotEmpty(t, message)
		})
	}
}

// A classification survives wrapping: the driver error reaches the classifier
// through the layers that add context.
func TestClassifyErrorUnwraps(t *testing.T) {
	t.Parallel()

	wrapped := fmt.Errorf("execute rule 7: %w", fmt.Errorf("query: %w", &pgconn.PgError{Code: "42501"}))
	code, _ := ClassifyError(wrapped)
	require.Equal(t, ErrCodePermission, code)

	wrapped = fmt.Errorf("execute rule 9: %w", &clickhouse.Exception{Code: 497})
	code, _ = ClassifyError(wrapped)
	require.Equal(t, ErrCodePermission, code)
}

// A classified failure reports a fixed message: the driver's text can echo a
// connection string, and a classified code is enough for the UI.
func TestClassifyErrorDoesNotEchoClassifiedDriverText(t *testing.T) {
	t.Parallel()

	code, message := ClassifyError(&pgconn.PgError{
		Code:    "28P01",
		Message: "password authentication failed for user \"dq\" (password=hunter2)",
	})
	require.Equal(t, ErrCodeAuth, code)
	require.NotContains(t, message, "hunter2")
	require.NotContains(t, message, "password=")
	require.Equal(t, classMessage(ErrCodeAuth), message)
}

// BAD_VALUE is the one classified code that keeps the engine's text: the text names
// the literal the engine refused, and that literal is the only pointer to the field
// to fix. The sample that motivated the class stored EXECUTION with
// `invalid input syntax for type timestamp with time zone: "now - 1 day"`.
func TestClassifyErrorKeepsTheBadValueLiteral(t *testing.T) {
	t.Parallel()

	code, message := ClassifyError(&pgconn.PgError{
		Code:    "22007",
		Message: `invalid input syntax for type timestamp with time zone: "now - 1 day"`,
	})
	require.Equal(t, ErrCodeBadValue, code)
	assert.Contains(t, message, classMessage(ErrCodeBadValue))
	assert.Contains(t, message, `"now - 1 day"`)
}

// The MySQL, SQL Server and ClickHouse spellings of the same mistake classify
// the same way.
func TestClassifyErrorBadValueAcrossEngines(t *testing.T) {
	t.Parallel()

	code, _ := ClassifyError(&mysql.MySQLError{Number: 1366, Message: "Incorrect datetime value"})
	assert.Equal(t, ErrCodeBadValue, code)

	code, _ = ClassifyError(mssql.Error{Number: 241, Message: "Conversion failed when converting date and/or time from character string."})
	assert.Equal(t, ErrCodeBadValue, code)

	code, _ = ClassifyError(&clickhouse.Exception{Code: 72, Name: "CANNOT_PARSE_NUMBER", Message: "Cannot parse number"})
	assert.Equal(t, ErrCodeBadValue, code)

	code, _ = ClassifyError(errors.New(`[HTTP 500] response body: "Code: 41. DB::Exception: Cannot parse datetime (CANNOT_PARSE_DATETIME)"`))
	assert.Equal(t, ErrCodeBadValue, code)
}

// BAD_VALUE keeps the ClickHouse engine text like any other engine: the text
// names the literal the engine refused, which is the pointer to the field to fix.
func TestClassifyErrorKeepsTheClickHouseBadValueLiteral(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
	}{
		{
			name: "native exception",
			err:  &clickhouse.Exception{Code: 72, Name: "CANNOT_PARSE_NUMBER", Message: `Cannot parse number: 'now - 1 day'`},
		},
		{
			name: "http body frame",
			err:  errors.New(`[HTTP 500] response body: "Code: 41. DB::Exception: Cannot parse datetime: 'now - 1 day' (CANNOT_PARSE_DATETIME)"`),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, message := ClassifyError(test.err)
			require.Equal(t, ErrCodeBadValue, code)
			assert.Contains(t, message, classMessage(ErrCodeBadValue))
			assert.Contains(t, message, `now - 1 day`)
		})
	}
}

// A non-BAD_VALUE ClickHouse failure reports the generic message: the HTTP body
// carries the server's text, which can echo a connection string.
func TestClassifyErrorHidesClickHouseDriverText(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "native exception",
			err:  &clickhouse.Exception{Code: 193, Name: "WRONG_PASSWORD", Message: "password=hunter2"},
			want: ErrCodeAuth,
		},
		{
			name: "http body frame",
			err:  errors.New(`[HTTP 516] response body: "Code: 516. DB::Exception: Authentication failed for user 'dq' (password=hunter2) (AUTHENTICATION_FAILED)"`),
			want: ErrCodeAuth,
		},
		{
			name: "syntax error",
			err:  errors.New(`[HTTP 500] response body: "Code: 62. DB::Exception: Syntax error near 'hunter2' (SYNTAX_ERROR)"`),
			want: ErrCodeSQLSyntax,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, message := ClassifyError(test.err)
			require.Equal(t, test.want, code)
			require.NotContains(t, message, "hunter2")
			require.Equal(t, classMessage(test.want), message)
		})
	}
}

// An unclassified error keeps its text because it is the only explanation, but a
// DSN password and a password=… fragment are replaced first.
func TestClassifyErrorSanitizesUnclassifiedText(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		err     error
		secrets []string
		want    string
	}{
		{
			name:    "password assignment",
			err:     errors.New(`driver rejected the statement: host=db user=dq password=hunter2 database=shop`),
			secrets: []string{"hunter2"},
			want:    "password=***",
		},
		{
			name:    "dsn credentials",
			err:     errors.New("parse failed for postgres://dq:hunter2@db:5432/shop?sslmode=disable"),
			secrets: []string{"hunter2"},
			want:    "dq:***@",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			code, message := ClassifyError(test.err)
			require.Equal(t, ErrCodeExecution, code)
			for _, secret := range test.secrets {
				require.NotContains(t, message, secret)
			}
			require.Contains(t, message, test.want)
		})
	}
}

// The stored message is bounded so one verbose driver error cannot grow the row.
func TestClassifyErrorTruncatesTheMessage(t *testing.T) {
	t.Parallel()

	_, message := ClassifyError(errors.New(strings.Repeat("é", maxErrorMessageBytes)))
	require.LessOrEqual(t, len(message), maxErrorMessageBytes)
	require.True(t, utf8.ValidString(message))
	require.NotEmpty(t, message)
}
