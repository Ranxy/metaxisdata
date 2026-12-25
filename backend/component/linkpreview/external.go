// Package linkpreview resolves Metaxisdata product links into the Feishu
// link-preview inline response. It owns URL parsing, viewer resolution,
// resource authorization and the neutral preview text; the Feishu transport and
// response rendering live beside the Feishu adapter.
package linkpreview

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ValidatePreviewExternalURL returns the parsed workspace external URL when it
// can carry link previews: an HTTPS origin with a DNS hostname that has a
// top-level domain. Feishu cannot register an IP address, localhost or a bare
// hostname as a URL rule, so previews stay off until the workspace URL is one
// that can be matched. A base path is allowed; credentials, queries and
// fragments are not.
func ValidatePreviewExternalURL(raw string) (*url.URL, error) {
	if strings.ContainsAny(raw, "\r\n\t") {
		return nil, errors.New("the workspace external URL contains control characters")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("the workspace external URL is not configured")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("the workspace external URL is not a valid URL")
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return nil, errors.New("link previews require an HTTPS external URL")
	}
	if parsed.User != nil {
		return nil, errors.New("the workspace external URL must not carry credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("the workspace external URL must not carry a query or fragment")
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return nil, errors.New("the workspace external URL has no host")
	}
	if net.ParseIP(host) != nil {
		return nil, errors.New("link previews require a DNS hostname, not an IP address")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, errors.New("link previews require a public DNS hostname, not localhost")
	}
	if !strings.Contains(host, ".") {
		return nil, errors.New("link previews require a hostname with a top-level domain")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		if !strings.HasPrefix(parsed.Path, "/") {
			return nil, errors.New("the workspace external URL path must be absolute")
		}
		for _, segment := range strings.Split(parsed.Path, "/") {
			if segment == ".." {
				return nil, errors.New("the workspace external URL path must not contain parent segments")
			}
		}
	}
	return parsed, nil
}
