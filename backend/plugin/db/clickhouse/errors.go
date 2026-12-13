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

// exceptionCodeFrame is the only place a server exception code may be read from
// text. The HTTP transport writes a failed request as
// `[HTTP <status>] response body: "<body>"` (executeRequest in conn_http.go),
// and the server's body opens with `Code: <n>. DB::Exception: ...`.
//
// The whole frame is the anchor rather than `Code: ` alone because the driver
// quotes the executed query into its own errors (util.FormatErrorWithQuery),
// and a query text or an object name can itself contain `Code: 390.`; reading
// that as the server's answer would turn a transport failure into "the object
// was dropped" and delete its mirrored metadata. %q escapes the quotes inside
// the quoted query, so the query text cannot forge the frame either.
const exceptionCodeFrame = `response body: "Code: `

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

// codeFromMessage reads the exception code out of the HTTP transport's error
// text, or 0 when the text states none. Only the body's opening frame counts
// (see exceptionCodeFrame): it holds the code of the exception that ended the
// request, while a later `Code: ` in the body or in the driver's own wrapping
// is part of the message rather than a second answer.
func codeFromMessage(message string) int32 {
	_, rest, found := strings.Cut(message, exceptionCodeFrame)
	if !found {
		return 0
	}
	end := 0
	for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
		end++
	}
	// The period closes the body's opening number; without one the text quotes
	// a code-shaped number rather than stating a code.
	if end == 0 || end >= len(rest) || rest[end] != '.' {
		return 0
	}
	code, err := strconv.ParseInt(rest[:end], 10, 32)
	if err != nil {
		return 0
	}
	return int32(code)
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
