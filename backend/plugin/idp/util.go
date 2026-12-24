// Package idp is the plugin for Identity Provider.
package idp

import (
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// OAuthIdentity is the provider-neutral identity an OAuth sign-in resolves.
// Provider adapters fill the provider-specific parts; the login service turns
// it into the external account key (Provider, Issuer, Subject), the app-scoped
// identifier (AppID, AliasKind, Alias) and the display/claim fields.
type OAuthIdentity struct {
	Provider storepb.ExternalProvider
	Issuer   string
	Subject  string
	AppID    string
	// AliasKind and Alias are the app-scoped identifier (Feishu open_id).
	AliasKind   string
	Alias       string
	DisplayName string
	Email       string
	Phone       string
	Groups      []string
	HasGroups   bool
}

// GetValueWithKey returns the value of the key in the data. The key is a
// dot-separated path, so a nested claim such as "realm_access.roles" resolves.
func GetValueWithKey(data map[string]any, key string) any {
	keys := strings.Split(key, ".")
	value := data[keys[0]]

	if len(keys) > 1 {
		if subData, ok := value.(map[string]any); ok {
			return GetValueWithKey(subData, strings.Join(keys[1:], "."))
		}
		return nil
	}

	return value
}

// GroupValues turns a provider's group claim into a list of group names. It
// reports whether the claim's shape was understood.
//
// A JSON claim carrying groups is normally an array of strings. Some providers
// emit one delimited string instead — the `scope` convention, or a comma-joined
// list — so both are accepted. An unparsable shape is reported as not understood
// rather than as an empty list: an empty list is a provider saying "no groups",
// and acting on that would remove every membership of an account whose provider
// merely changed the claim's type.
//
// That last point is why an array that yielded no name at all — every entry a
// number, or an object such as `{"id":"dev"}` — is reported as not understood too.
// It is a shape this cannot read, not a provider saying the account has no groups.
func GroupValues(claim any) ([]string, bool) {
	switch value := claim.(type) {
	case nil:
		return nil, false
	case []any:
		groups := make([]string, 0, len(value))
		for _, entry := range value {
			if name, ok := entry.(string); ok && name != "" {
				groups = append(groups, name)
			}
		}
		if len(value) > 0 && len(groups) == 0 {
			return nil, false
		}
		return groups, true
	case []string:
		return value, true
	case string:
		return strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\n'
		}), true
	default:
		return nil, false
	}
}
