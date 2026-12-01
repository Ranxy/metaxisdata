package report

import (
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/net/html"
)

// ValidateStaticHTML refuses a report document that could run code or replace
// its own view. The report is rendered in a sandboxed iframe whose CSP is
// inherited from the app, so the checks are a product contract ("an HTML report
// is a static document") and an actionable rejection, not the security boundary:
// the iframe and CSP stay the boundary.
//
// The parser is used instead of string matching so text and comments that merely
// mention a tag do not reject a report, while a real node or attribute does.
func ValidateStaticHTML(content []byte) error {
	root, err := html.Parse(strings.NewReader(string(content)))
	if err != nil {
		return errors.Wrap(err, "the report is not valid HTML")
	}
	return walkStaticHTML(root)
}

func walkStaticHTML(node *html.Node) error {
	if node.Type == html.ElementNode {
		switch strings.ToLower(node.Data) {
		case "script":
			return errors.New("HTML reports must be static: remove the <script> element")
		case "iframe", "object", "embed":
			return errors.Errorf("HTML reports must be static: remove the <%s> element", node.Data)
		case "base":
			return errors.New("HTML reports must be static: remove the <base> element")
		case "form":
			return errors.New("HTML reports must be static: remove the <form> element")
		case "meta":
			for _, attr := range node.Attr {
				if strings.EqualFold(attr.Key, "http-equiv") &&
					strings.EqualFold(strings.TrimSpace(attr.Val), "refresh") {
					return errors.New("HTML reports must be static: remove the meta refresh")
				}
			}
		default:
			// A regular document element; its attributes are checked below.
		}
		for _, attr := range node.Attr {
			if isEventHandlerAttribute(attr.Key) {
				return errors.Errorf("HTML reports must be static: remove the %s event handler", attr.Key)
			}
			if isScriptURL(attr.Val) {
				return errors.Errorf("HTML reports must be static: remove the script URL in %s", attr.Key)
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if err := walkStaticHTML(child); err != nil {
			return err
		}
	}
	return nil
}

// isEventHandlerAttribute matches "onclick", "ONLOAD", ... but not a data
// attribute that merely starts with "data-on".
func isEventHandlerAttribute(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "on") && len(name) > 2
}

// isScriptURL refuses the one navigation that could execute in the iframe even
// though inline scripts are blocked: a javascript: URL. A data:text/html URL is
// refused too because it could replace the report view with attacker content.
func isScriptURL(value string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if strings.HasPrefix(trimmed, "javascript:") {
		return true
	}
	return strings.HasPrefix(trimmed, "data:text/html")
}
