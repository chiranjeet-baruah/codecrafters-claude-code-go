package local

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type lspTestTransport func(*http.Request) (*http.Response, error)

func (transport lspTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestLSPDocumentOpenRetry(t *testing.T) {
	t.Chdir(t.TempDir())
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	const filename = "cart notes#%.py"
	if err := os.WriteFile(filename, []byte("total()\n"), 0644); err != nil {
		t.Fatal(err)
	}
	rootURI := (&url.URL{Scheme: "file", Path: dir}).String()
	sourceURI := rootURI + "/cart%20notes%23%25.py"
	definition := fmt.Sprintf(`{"uri":%q,"range":{"start":{"line":0,"character":4}}}`, rootURI+"/prices%20today.py")
	exchanges := []struct {
		path   string
		status int
		body   string
	}{
		{"/notify", http.StatusBadRequest, "could not open document"},
		{"/notify", http.StatusOK, ""},
		{"/request", http.StatusOK, "null"},
		{"/request", http.StatusOK, definition},
		{"/request", http.StatusOK, definition},
	}
	var calls int
	transport := lspTestTransport(func(r *http.Request) (*http.Response, error) {
		if calls >= len(exchanges) {
			t.Fatalf("unexpected LSP request %s", r.URL.Path)
		}
		exchange := exchanges[calls]
		calls++
		var payload struct {
			Params struct {
				TextDocument struct{ URI string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != exchange.path || payload.Params.TextDocument.URI != sourceURI {
			t.Fatalf("exchange %d = %s %s, want %s %s", calls, r.URL.Path, payload.Params.TextDocument.URI, exchange.path, sourceURI)
		}
		return &http.Response{StatusCode: exchange.status, Body: io.NopCloser(strings.NewReader(exchange.body))}, nil
	})
	runner := ToolRunner{LSP: &LSPClient{
		url:                 "http://lsp.test",
		client:              &http.Client{Transport: transport},
		ExtensionToLanguage: map[string]string{".py": "python"},
		openedDocuments:     make(map[string]struct{}),
	}}
	for _, lookup := range []struct{ path, want string }{
		{filename, "error looking up definition: notify didOpen: LSP transport: could not open document"},
		{filename, "error looking up definition: definition location requires a valid range.start position"},
		{filepath.Join(dir, filename), "Defined in prices today.py:1:5"},
		{"./" + filename, "Defined in prices today.py:1:5"},
	} {
		args := fmt.Sprintf(`{"operation":"goToDefinition","filePath":%q,"line":1,"character":1}`, lookup.path)
		if got := runner.Execute("LSP", args); got != lookup.want {
			t.Fatalf("lookup %q = %q, want %q", lookup.path, got, lookup.want)
		}
	}
	if calls != len(exchanges) {
		t.Errorf("LSP calls = %d, want %d", calls, len(exchanges))
	}
}

func TestLSPInvalidToolArguments(t *testing.T) {
	runner := ToolRunner{LSP: &LSPClient{}}
	for _, test := range []struct{ args, want string }{
		{`{`, "error parsing arguments:"},
		{`{"operation":"hover"}`, "error: unsupported LSP operation"},
		{`{"operation":"goToDefinition","line":1,"character":1}`, "error: filePath is required"},
		{`{"operation":"goToDefinition","filePath":"checkout.py","line":0,"character":1}`, "error: filePath is required"},
		{`{"operation":"goToDefinition","filePath":"checkout.py","line":1,"character":-1}`, "error: filePath is required"},
	} {
		if got := runner.Execute("LSP", test.args); !strings.HasPrefix(got, test.want) {
			t.Errorf("Execute(LSP, %q) = %q, want prefix %q", test.args, got, test.want)
		}
	}
}
