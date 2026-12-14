package hive

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/Ranxy/metaxisdata/backend/plugin/db/util"
)

// Hive's own error codes, from ErrorMsg in Hive's
// common/src/java/org/apache/hadoop/hive/ql/ErrorMsg.java.
const (
	// errDatabaseNotExist is what DESCRIBE DATABASE and SHOW TABLES answer for a
	// database that was dropped while it was being synced.
	errDatabaseNotExist = 10072
	// errTableNotExist is what a statement answers for an object that vanished
	// between the listing and the per-object read.
	errTableNotExist = 10001
)

// serverError recovers the error Hive itself reported: its numeric code and the
// message it sent.
//
// gohive v2 builds the error from the Thrift status struct, whose string fields are
// pointers and print as addresses, so err.Error() carries no message a user can
// read. The message and the code do survive in the exported Message and ErrorCode
// fields of the unexported type gohive builds; reading them reflectively is the
// only route to them until the dependency exposes the status. A wrapped error is
// walked down, and a change in the dependency degrades to "no server error" rather
// than to a panic.
func serverError(err error) (code int, message string, ok bool) {
	for err != nil {
		value := reflect.ValueOf(err)
		if value.Kind() == reflect.Struct {
			messageField := value.FieldByName("Message")
			codeField := value.FieldByName("ErrorCode")
			if messageField.Kind() == reflect.String && codeField.Kind() == reflect.Int {
				return int(codeField.Int()), messageField.String(), true
			}
		}
		err = errors.Unwrap(err)
	}
	return 0, "", false
}

// serverStatusError is a failure rendered from Hive's own status rather than from
// gohive's rendering of it. The dependency's error stays in the chain, so the
// numeric code a caller classifies on — a dropped database against a vanished
// object, or an object the account may not describe — is still reachable after the
// failure was made readable.
type serverStatusError struct {
	// operation names what failed, such as `execute query "SHOW TABLES IN ..."`.
	operation string
	code      int
	message   string
	cause     error
}

func (e *serverStatusError) Error() string {
	return fmt.Sprintf("failed to %s (error %d): %s", e.operation, e.code, e.message)
}

// Unwrap keeps gohive's error reachable for serverError.
func (e *serverStatusError) Unwrap() error {
	return e.cause
}

// formatQueryError renders a failed statement together with the server's own
// message when gohive kept one, instead of gohive's rendering of the status.
func formatQueryError(query string, err error) error {
	if code, message, ok := serverError(err); ok && message != "" {
		return &serverStatusError{
			operation: fmt.Sprintf("execute query %q", query),
			code:      code,
			message:   message,
			cause:     err,
		}
	}
	return util.FormatErrorWithQuery(err, query)
}

// formatConnectError renders a refused session open the same way formatQueryError
// renders a failed statement. Opening a session is the first thing a caller does — a
// test connection is one Ping — and the status gohive renders on a refused open is
// the same pointer-address dump, which would leave a data source that cannot reach
// its database with nothing a user can act on.
func formatConnectError(err error) error {
	if code, message, ok := serverError(err); ok && message != "" {
		return &serverStatusError{
			operation: "connect to HiveServer2",
			code:      code,
			message:   message,
			cause:     err,
		}
	}
	return err
}
