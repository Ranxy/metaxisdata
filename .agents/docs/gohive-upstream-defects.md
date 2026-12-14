# Local record: `github.com/beltran/gohive/v2` defects

> **Purpose.** A local record of defects and gaps found in the pinned Hive client while
> adding the Hive driver. Nothing here is to be sent upstream, and the module is not to
> be modified, patched, forked or vendored; the record exists so the driver's workarounds
> are justified in-repo.
>
> Module: `github.com/beltran/gohive/v2 v2.1.0` (`go.mod`). It is the only Hive client
> this repository depends on; it implements `database/sql`, so the shared query, scan and
> test-harness shapes apply to Hive unchanged. Observed against `apache/hive:4.0.1`.

## 1. A failed status renders as pointer addresses

`hiveError` wraps the Thrift `TStatus` for its `Error()` text, and `TStatus`'s string
fields are `*string`, so a `%v` of the struct prints addresses:

```
Error while executing query: TStatus({StatusCode:ERROR_STATUS
  InfoMessages:[Server-side error; please check HS2 logs.]
  SqlState:0x55a1c2 ErrorCode:0x55a1c3 ErrorMessage:0x55a1c4})
```

The server's own message and numeric code are still present in the exported `Message` and
`ErrorCode` fields of that unexported type.

**Downstream workaround.** `backend/plugin/db/hive` reads those two fields reflectively
(`serverError` in `errors.go`) and renders the message itself, for a failed statement and
for a refused session open alike — a test connection is one `Ping`, and it showed the same
dump. That is also what makes `common.NotFound` reachable: a dropped database answers code
10072, and a vanished object answers 10001. A dependency change that removes or renames the
fields degrades to "no server error" — the code keeps compiling and the message falls back
to the raw rendering, so the failure is visible rather than a panic.

## 2. An unrecognized `auth` or `transport` panics

`Config.Auth` and `Config.TransportMode` are validated by a switch over string literals, and
every value outside it reaches `panic` rather than a returned error: `Unrecognized auth` for
a mechanism, `Unrecognized transport mode <value>` for a transport. `KERBEROS` is worse: it
is recognized, and it then panics inside `gosasl`'s GSSAPI stub because that module compiles
the real client only under its `kerberos` build tag. The supported sets differ per transport
— `http` takes `NONE` and `KERBEROS` only, while `binary` also takes `LDAP`, `CUSTOM`,
`NOSASL` and `DIGEST-MD5`.

**Downstream workaround.** `connectionConfig` matches `auth` and `transport` against a closed
allowlist derived from that switch and returns an `unsupportedParameterError` naming the
accepted values, so a data source saved through the API fails a test connection legibly
instead of panicking. The allowlist is per transport, and a mechanism this repository does
not build (`KERBEROS`) is refused with the reason.

## 3. No dial hook, so no SSH tunnel

`Config` carries no dialer, and the dial function lives in an unexported connect
configuration the connector fills from a fixed list of exported fields. A caller cannot
supply a tunnel.

**Downstream workaround.** `connectionConfig` refuses a data source with an SSH host and
says to forward a local port instead, rather than silently connecting directly.

## 4. No client transaction

`Begin`/`BeginTx` answer `driver.ErrSkip`, so `database/sql` fails a transaction. Hive has
no client transaction to model: only ACID tables are transactional, and HiveServer2 4.0
refuses `BEGIN`.

**Downstream workaround.** `db.RunReadOnlyQueryWithoutTransaction` runs a read-only
statement without a transaction for an engine that has none, and the Hive driver uses it
instead of `RunReadOnlyQuery`.

## 5. No bind variables

The driver sends the statement text as written, and HiveQL has no `?` parameter. A caller
that binds arguments gets a server-side syntax error at best.

**Downstream workaround.** `QueryReadOnly` refuses a bound argument with a message that
says why. The data-quality compiler therefore renders a Hive statement with its literals
written into the text (`hiveDialect.Bind` answers the value rather than a placeholder) and
hands the driver an empty argument list; the driver's refusal stays as the guard for a
caller that binds anyway.
