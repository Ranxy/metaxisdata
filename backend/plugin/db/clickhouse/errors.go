package clickhouse

import (
	"errors"
	"strconv"
	"strings"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// The server exception codes this driver classifies. The wording of an
// exception is not stable across releases, so a code is the discriminator; the
// frame the server puts around it (`Code: <n>.`) is, which is what lets the
// code be read out of a transport that returns the body as plain text.
const (
	// unknownDatabase is UNKNOWN_DATABASE: the named database does not exist.
	unknownDatabase int32 = 81
	// unknownTable is UNKNOWN_TABLE: the object is gone.
	unknownTable int32 = 60
	// cannotGetCreateTableQuery is what SHOW CREATE raises for an object that was
	// dropped after it was listed.
	cannotGetCreateTableQuery int32 = 390
	// accessDenied is ACCESS_DENIED: the account may not read the object. A
	// system table such as system.parts or system.data_skipping_indices needs an
	// explicit GRANT SELECT ON system.<table>; an account holding only the user
	// database's rows gets this code for them.
	accessDenied int32 = 497
)

// exceptionCodePrefix opens the body the server writes for a failed request,
// `Code: 81. DB::Exception: ...`. The HTTP transport keeps that body verbatim in
// its error message (executeRequest in conn_http.go), so the code has to be
// read back out of the text.
const exceptionCodePrefix = "Code: "

// engineErrorCode returns the server exception code carried by err, or 0 when
// err states none.
//
// The native transport returns the code as a *clickhouse.Exception; the HTTP
// transport returns a plain error whose message embeds the response body
// (`[HTTP 404] response body: "Code: 81. ..."`) and carries no exception type,
// so the code is read from the message too. Without that path a database or
// object the server reports as dropped over HTTP reads as an ordinary failure,
// and the caller cannot mirror the deletion.
func engineErrorCode(err error) int32 {
	if err == nil {
		return 0
	}
	var engineError *clickhouse.Exception
	if errors.As(err, &engineError) {
		return engineError.Code
	}
	return codeFromMessage(err.Error())
}

// codeFromMessage reads the first exception code stated in message, or 0.
//
// The anchor is `Code: <digits>.`, period included: a message that quotes a
// number or reproduces part of a query (`SELECT 'Code: 81'`) states no code,
// and reading one there would classify an unrelated failure as a missing
// object.
func codeFromMessage(message string) int32 {
	for {
		_, rest, found := strings.Cut(message, exceptionCodePrefix)
		if !found {
			return 0
		}
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end > 0 && end < len(rest) && rest[end] == '.' {
			if code, err := strconv.ParseInt(rest[:end], 10, 32); err == nil {
				return int32(code)
			}
		}
		message = rest
	}
}

// objectGone reports whether err means the object no longer exists, which a
// definition read reports as "this engine has no definition for it" rather than
// as a failure.
func objectGone(err error) bool {
	switch engineErrorCode(err) {
	case unknownTable, cannotGetCreateTableQuery:
		return true
	default:
		return false
	}
}

// permissionDenied reports whether err means the account may not read the
// object. Unlike a missing object, this is a deployment's grant to fix, so the
// sync reports it where an operator looks rather than only in the debug log.
func permissionDenied(err error) bool {
	return engineErrorCode(err) == accessDenied
}

// databaseNotExistError turns "the database is gone" into the not-found shape
// SyncDBSchema's contract requires, so a caller mirroring the target's inventory
// can tell a dropped database from a permission or connectivity failure. Every
// other error is returned unchanged.
func databaseNotExistError(databaseName string, err error) error {
	if err == nil {
		return nil
	}
	if engineErrorCode(err) == unknownDatabase {
		return common.Errorf(common.NotFound, "database %q not found", databaseName)
	}
	return err
}
