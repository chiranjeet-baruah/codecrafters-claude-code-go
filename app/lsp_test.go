package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCLILSP(t *testing.T) {
	binary := buildTestCLI(t)
	const args = `{"operation":"goToDefinition","filePath":"checkout.py","line":5,"character":12}`
	const wantSchema = `{
		"type":"function",
		"function":{
			"name":"LSP",
			"description":"Returns the file, line, and character where a symbol is defined.",
			"parameters":{
				"type":"object",
				"properties":{
					"operation":{"type":"string","enum":["goToDefinition"]},
					"filePath":{"type":"string","description":"Absolute path, or a path relative to the agent's current working directory."},
					"line":{"type":"integer","minimum":1,"description":"1-based line number of the symbol."},
					"character":{"type":"integer","minimum":1,"description":"1-based character offset in UTF-16 code units (same as character count for ASCII)."}
				},
				"required":["operation","filePath","line","character"]
			}
		}
	}`
	var schema any
	if err := json.Unmarshal([]byte(wantSchema), &schema); err != nil {
		t.Fatal(err)
	}

	const invalidConfiguration = "error initializing LSP client: LSP configuration requires a nonempty extensionToLanguage map"
	for _, tt := range []struct {
		name                   string
		configurationStatus    int
		configurationBody      string
		wantConnected          bool
		wantConfig, wantModel  int32
		wantStdout, wantStderr string
	}{
		{"connected", http.StatusOK, `{"extensionToLanguage":{".py":"python"}}`, true, 1, 2, "done", "LSP client connected"},
		{"unconfigured", 0, "", false, 0, 1, "done", ""},
		{"configuration rejected", http.StatusBadRequest, "configuration rejected", false, 1, 0, "", "error initializing LSP client: LSP transport: configuration rejected"},
		{"missing language map", http.StatusOK, `{}`, false, 1, 0, "", invalidConfiguration},
		{"null configuration", http.StatusOK, `null`, false, 1, 0, "", invalidConfiguration},
		{"empty language map", http.StatusOK, `{"extensionToLanguage":{}}`, false, 1, 0, "", invalidConfiguration},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var configCalls, modelCalls atomic.Int32
			transport := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/configuration" {
					t.Errorf("unexpected transport request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload == nil || len(payload) != 0 {
					t.Errorf("configuration payload = %v, error = %v, want {}", payload, err)
				}
				configCalls.Add(1)
				if tt.configurationStatus == http.StatusOK {
					fmt.Fprint(w, tt.configurationBody)
				} else {
					http.Error(w, tt.configurationBody, http.StatusBadRequest)
				}
			}))
			defer transport.Close()

			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := modelCalls.Add(1)
				if configCalls.Load() != tt.wantConfig {
					t.Error("model request arrived before LSP configuration was fetched")
				}
				var request struct {
					Tools    []map[string]any `json:"tools"`
					Messages []map[string]any `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode model request: %v", err)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				wantTools := []string{"Read", "Write", "Bash", "Skill"}
				if tt.wantConnected {
					wantTools = append(wantTools, "LSP")
				}
				var names []string
				for _, tool := range request.Tools {
					function, _ := tool["function"].(map[string]any)
					name, _ := function["name"].(string)
					names = append(names, name)
					if name == "LSP" && !reflect.DeepEqual(tool, schema) {
						t.Errorf("LSP schema = %+v, want %s", tool, wantSchema)
					}
				}
				if !reflect.DeepEqual(names, wantTools) {
					t.Errorf("tools = %v, want %v", names, wantTools)
				}
				w.Header().Set("Content-Type", "application/json")
				if call == 1 && tt.wantConnected {
					fmt.Fprint(w, toolResponse("lsp_1", "LSP", args))
					return
				}
				if call == 2 {
					want := map[string]any{"role": "tool", "tool_call_id": "lsp_1", "content": "LSP is not implemented yet"}
					if len(request.Messages) != 3 || !reflect.DeepEqual(request.Messages[2], want) {
						t.Errorf("follow-up messages = %+v, want tool result %+v", request.Messages, want)
					}
				}
				fmt.Fprint(w, chatResponse("done"))
			}))
			defer model.Close()

			command := exec.Command(binary, "-p", "Use LSP goToDefinition on checkout.py at line 5, character 12.")
			command.Dir = t.TempDir()
			command.Env = testCLIEnvironment(model.URL)
			if tt.configurationStatus != 0 {
				command.Env = append(command.Env, "CODECRAFTERS_LSP_URL="+transport.URL)
			}
			var stderr bytes.Buffer
			command.Stderr = &stderr
			stdout, err := command.Output()
			if (err != nil) != (tt.wantModel == 0) || string(stdout) != tt.wantStdout {
				t.Fatalf("stdout = %q, stderr = %q, error = %v", stdout, &stderr, err)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) || (!tt.wantConnected && strings.Contains(stderr.String(), "LSP client connected")) {
				t.Errorf("stderr = %q, want %q", &stderr, tt.wantStderr)
			}
			if configCalls.Load() != tt.wantConfig || modelCalls.Load() != tt.wantModel {
				t.Errorf("configuration calls = %d, model calls = %d, want %d and %d", configCalls.Load(), modelCalls.Load(), tt.wantConfig, tt.wantModel)
			}
		})
	}
}
