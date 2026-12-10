package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGeneratedBodiesAreFresh regenerates the StarRocks bodies from the Doris
// source files and compares them with the files on disk. It is what replaced the
// copy detector: drift can no longer be reported after the fact, because the
// generated files cannot be edited into disagreement in the first place.
func TestGeneratedBodiesAreFresh(t *testing.T) {
	t.Parallel()

	outputs, err := Generate("..")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want := len(dialects) * len(sources)
	if len(outputs) != want {
		t.Fatalf("generated %d files, want one per dialect and source file (%d)", len(outputs), want)
	}
	for _, output := range outputs {
		existing, err := os.ReadFile(output.Path)
		if err != nil {
			t.Fatalf("read %s: %v", output.Path, err)
		}
		if !bytes.Equal(existing, output.Content) {
			t.Errorf("%s is stale; run %s", output.Path, generator)
		}
	}
}

// TestGeneratedBodiesCopyTheSourceVerbatim proves every generated file carries
// its Doris body byte for byte. That is what "one dialect cannot change alone"
// means here, and it is the property a formatter would silently break.
func TestGeneratedBodiesCopyTheSourceVerbatim(t *testing.T) {
	t.Parallel()

	for _, source := range sources {
		src, err := os.ReadFile(filepath.Join("..", source.source))
		if err != nil {
			t.Fatalf("read %s: %v", source.source, err)
		}
		body, err := Split(src, source.source)
		if err != nil {
			t.Fatalf("split %s: %v", source.source, err)
		}
		for _, d := range dialects {
			generated, err := os.ReadFile(filepath.Join("..", "..", d.name, source.generated))
			if err != nil {
				t.Fatalf("read generated %s: %v", source.generated, err)
			}
			if !bytes.Contains(generated, body) {
				t.Errorf("%s does not contain the %s body byte for byte", filepath.Join(d.name, source.generated), source.source)
			}
		}
	}
}

// TestSplitRejectsMalformedSource pins the two ways a source file can stop
// carrying a usable seam, and that the split drops the blank line between the
// sentinel and the body.
func TestSplitRejectsMalformedSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "no sentinel",
			src:  "package doris\n\nfunc f() {}\n",
			want: "exactly once",
		},
		{
			name: "sentinel twice",
			src:  "package doris\n\n" + Sentinel + "\n\na\n\n" + Sentinel + "\n\nb\n",
			want: "exactly once",
		},
		{
			name: "nothing below the sentinel",
			src:  "package doris\n\n" + Sentinel + "\n",
			want: "nothing below the sentinel",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if _, err := Split([]byte(test.src), "analyzer.go"); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Split error = %v, want one containing %q", err, test.want)
			}
		})
	}

	body, err := Split([]byte("package doris\n\nconst a = 1\n\n"+Sentinel+"\n\nfunc f() {}\n"), "analyzer.go")
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if got, want := string(body), "func f() {}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

// TestSeamSelfCheck keeps the generation-time check honest: a dialect header
// that stops declaring a hook, or a body that stops using one, has to fail
// generation rather than compile into a dialect that quietly ignores a variation
// point.
func TestSeamSelfCheck(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, headerFile)
	write := func(content string) {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write header: %v", err)
		}
	}

	write("package starrocks\n\nfunc newRootScope() {}\n")
	err := checkSeam(dir, map[string]bool{"registeredEngine": true})
	if err == nil || !strings.Contains(err.Error(), "does not declare registeredEngine") {
		t.Fatalf("checkSeam error = %v, want one naming the undeclared constant", err)
	}

	referenced := map[string]bool{}
	var complete strings.Builder
	_, _ = complete.WriteString("package starrocks\n\n")
	for _, name := range seamIdentifiers {
		referenced[name] = true
		_, _ = fmt.Fprintf(&complete, "func %s() {}\n", name)
	}
	write(complete.String())
	if err := checkSeam(dir, referenced); err != nil {
		t.Fatalf("checkSeam on a complete header: %v", err)
	}

	delete(referenced, "groupedQuery")
	err = checkSeam(dir, referenced)
	if err == nil || !strings.Contains(err.Error(), "no longer use groupedQuery") {
		t.Fatalf("checkSeam error = %v, want one naming the unused hook", err)
	}
}
