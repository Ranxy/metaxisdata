package v1

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// mutatingMethodPrefixes are the verb prefixes a write RPC uses. A method that
// changes durable state belongs in the permanent ledger — especially when the
// change redirects data or rotates a credential — so the annotation is checked
// rather than remembered.
var mutatingMethodPrefixes = []string{"Create", "Update", "Delete", "Unlink", "Set", "Revoke", "Batch"}

// unauditedMutatingMethods is the complete allowlist of writes that deliberately
// stay out of the ledger. Each entry states why, so adding one is a decision
// about the permanent record rather than a convenient omission.
var unauditedMutatingMethods = map[string]string{
	"metaxisdata.v1.UserService.BatchGetUsers":                      "a read whose Batch prefix is not a write",
	"metaxisdata.v1.NotificationService.BatchMarkNotificationsRead": "a self-service inbox operation scoped to the caller, not an administrative action",
	"metaxisdata.v1.NotificationService.DeleteNotification":         "a self-service inbox operation scoped to the caller, not an administrative action",
}

// TestMutatingMethodsAreAudited walks the protobuf registry instead of a list,
// so a new write RPC cannot reach production without either the audit annotation
// or an entry here. It also checks the allowlist for stale entries: a method that
// disappears must be removed from it, and an allowlisted method that gains the
// annotation must lose the exemption.
func TestMutatingMethodsAreAudited(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	protoregistry.GlobalFiles.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		if fd.Package() != "metaxisdata.v1" {
			return true
		}
		for i := range fd.Services().Len() {
			service := fd.Services().Get(i)
			for j := range service.Methods().Len() {
				method := service.Methods().Get(j)
				fullName := string(method.FullName())
				seen[fullName] = true

				if !isMutatingMethod(fullName) {
					continue
				}
				audited := methodAudited(method)
				reason, allowlisted := unauditedMutatingMethods[fullName]
				if allowlisted {
					require.NotEmptyf(t, reason, "allowlist entry for %s must state why it is not audited", fullName)
					require.Falsef(t, audited, "%s now carries the audit annotation; remove it from the allowlist", fullName)
					continue
				}
				require.Truef(t, audited,
					"write RPC %s is not audited; add (metaxisdata.v1.audit) = true or allowlist it with a reason", fullName)
			}
		}
		return true
	})
	require.NotEmpty(t, seen)

	for fullName := range unauditedMutatingMethods {
		require.Truef(t, seen[fullName], "allowlist entry %s no longer exists", fullName)
	}
}

// isMutatingMethod reports whether a method name uses one of the write verbs.
func isMutatingMethod(fullName string) bool {
	name := fullName[strings.LastIndex(fullName, ".")+1:]
	for _, prefix := range mutatingMethodPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// The work-session reads are product reads and must stay out of the permanent
// ledger; only the administrator resume action is audited. The generic
// write-verb walk above cannot see that split, so pin the annotations here.
// The file download is a product read too: auditing it would mint a permanent ledger
// row per download and, worse, invite a response recorder over file bytes. Only the
// administrator recovery action is audited.
func TestQualityAgentSessionReadsAreNotAuditedAndResumeIs(t *testing.T) {
	t.Parallel()

	service := v1pb.File_v1_data_quality_service_proto.Services().ByName("DataQualityService")
	require.NotNil(t, service)
	for _, name := range []string{
		"GetQualityAgentSession",
		"ListQualityAgentSessions",
		"ListQualityAgentSessionMessages",
		"GetQualityAgentActivity",
		"DownloadQualityAgentFile",
	} {
		method := service.Methods().ByName(protoreflect.Name(name))
		require.NotNilf(t, method, "the %s method is missing", name)
		require.Falsef(t, methodAudited(method), "%s must stay a read-baseline RPC", name)
	}
	resume := service.Methods().ByName("ResumeQualityAgentSession")
	require.NotNil(t, resume)
	require.True(t, methodAudited(resume), "resuming a stuck session is an audited administrator action")
}

// The OAuth paths that bind or create durable identities are audited even when
// their method names do not carry a write verb (CompleteOAuth and
// BindOAuthAccountToExisting), and the ExternalAccountService writes carry the
// annotation too. The audit payload must never persist the authorization code,
// the OAuth state, the account-choice token or email claim, or the raw provider
// identity the test outcome reports; that redaction is pinned in audit_test.go.
func TestOAuthIdentityWritesAreAudited(t *testing.T) {
	t.Parallel()

	check := func(file protoreflect.FileDescriptor, serviceName string, methods ...string) {
		t.Helper()
		service := file.Services().ByName(protoreflect.Name(serviceName))
		require.NotNilf(t, service, "the %s service is missing", serviceName)
		for _, name := range methods {
			method := service.Methods().ByName(protoreflect.Name(name))
			require.NotNilf(t, method, "the %s method is missing", name)
			require.Truef(t, methodAudited(method), "%s.%s must be audited", serviceName, name)
		}
	}

	check(v1pb.File_v1_auth_service_proto, "AuthService",
		"CompleteOAuth",
		"BindOAuthAccountToExisting",
		"CreateAccountFromOAuth",
	)
	check(v1pb.File_v1_external_account_service_proto, "ExternalAccountService",
		"UpdateExternalAccount",
		"DeleteExternalAccount",
		"CreateLinkCode",
	)
}
