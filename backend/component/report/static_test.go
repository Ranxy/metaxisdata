package report

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateStaticHTMLAcceptsASelfContainedReport(t *testing.T) {
	t.Parallel()

	doc := `<!doctype html><html><head><style>body { color: #333; }</style></head>
<body><h1>Report</h1><p>All good.</p><svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg></body></html>`
	require.NoError(t, ValidateStaticHTML([]byte(doc)))
}

func TestValidateStaticHTMLRejectsExecutableOrViewReplacingContent(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		doc  string
		want string
	}{
		{name: "script element", doc: `<p>hi</p><script>alert(1)</script>`, want: "remove the <script> element"},
		{name: "uppercase script", doc: `<P>hi</P><SCRIPT>alert(1)</SCRIPT>`, want: "remove the <script> element"},
		{name: "event handler", doc: `<p onclick="alert(1)">hi</p>`, want: "remove the onclick event handler"},
		{name: "svg onload", doc: `<svg onload="alert(1)"><rect/></svg>`, want: "remove the onload event handler"},
		{name: "iframe", doc: `<iframe src="https://example.com"></iframe>`, want: "remove the <iframe> element"},
		{name: "object", doc: `<object data="x"></object>`, want: "remove the <object> element"},
		{name: "embed", doc: `<embed src="x">`, want: "remove the <embed> element"},
		{name: "base", doc: `<base href="https://example.com/">`, want: "remove the <base> element"},
		{name: "form", doc: `<form action="/x"><input></form>`, want: "remove the <form> element"},
		{name: "meta refresh", doc: `<meta http-equiv="refresh" content="0;url=https://example.com">`, want: "remove the meta refresh"},
		{name: "javascript link", doc: `<a href="javascript:alert(1)">x</a>`, want: "script URL"},
		{name: "data html link", doc: `<a href="data:text/html,<script>alert(1)</script>">x</a>`, want: "script URL"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateStaticHTML([]byte(testCase.doc))
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestValidateStaticHTMLIgnoresTagsMentionedInTextAndComments(t *testing.T) {
	t.Parallel()

	doc := `<p>The tag &lt;script&gt; is mentioned here.</p><!-- <script>alert(1)</script> -->` +
		`<pre>&lt;iframe&gt;</pre>`
	require.NoError(t, ValidateStaticHTML([]byte(doc)))
}
