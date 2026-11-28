package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
)

func (l *LSPClient) executeTool(rawArgs string) string {
	var args struct {
		Operation string `json:"operation"`
		FilePath  string `json:"filePath"`
		Line      int    `json:"line"`
		Character int    `json:"character"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return fmt.Sprintf("error parsing arguments: %v", err)
	}
	if args.Operation != "goToDefinition" {
		return fmt.Sprintf("error: unsupported LSP operation %q", args.Operation)
	}
	if args.FilePath == "" || args.Line < 1 || args.Character < 1 {
		return "error: filePath is required and line and character must be at least 1"
	}
	result, err := l.goToDefinition(args.FilePath, args.Line-1, args.Character-1)
	if err != nil {
		return fmt.Sprintf("error looking up definition: %v", err)
	}
	return result
}

func (l *LSPClient) goToDefinition(path string, line, character int) (string, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(workingDir, path)
	}
	path = filepath.Clean(path)
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	if err := l.openDocument(path, uri); err != nil {
		return "", err
	}
	response, err := l.Call("request", map[string]any{
		"method": "textDocument/definition",
		"params": map[string]any{
			"textDocument": map[string]string{"uri": uri},
			"position":     map[string]int{"line": line, "character": character},
		},
	})
	if err != nil {
		return "", err
	}
	var location struct {
		URI   string `json:"uri"`
		Range struct {
			Start struct {
				Line      *int `json:"line"`
				Character *int `json:"character"`
			} `json:"start"`
		} `json:"range"`
	}
	if err := json.Unmarshal(response, &location); err != nil {
		return "", fmt.Errorf("decode definition location: %w", err)
	}
	start := location.Range.Start
	if start.Line == nil || start.Character == nil || *start.Line < 0 || *start.Character < 0 {
		return "", errors.New("definition location requires a valid range.start position")
	}
	target, err := url.Parse(location.URI)
	if err != nil || target.Scheme != "file" || (target.Host != "" && target.Host != "localhost") {
		return "", fmt.Errorf("invalid definition file URI %q", location.URI)
	}
	targetPath := filepath.FromSlash(target.Path)
	if !filepath.IsAbs(targetPath) {
		return "", fmt.Errorf("invalid definition file URI %q", location.URI)
	}
	relativePath, err := filepath.Rel(workingDir, targetPath)
	if err != nil {
		return "", fmt.Errorf("resolve definition path: %w", err)
	}
	return fmt.Sprintf("Defined in %s:%d:%d", relativePath, uint(*start.Line)+1, uint(*start.Character)+1), nil
}

func (l *LSPClient) openDocument(path, uri string) error {
	l.documentsMu.Lock()
	defer l.documentsMu.Unlock()
	if _, opened := l.openedDocuments[uri]; opened {
		return nil
	}
	extension := filepath.Ext(path)
	language := l.ExtensionToLanguage[extension]
	if language == "" {
		return fmt.Errorf("unsupported language for extension %q", extension)
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read source document: %w", err)
	}
	_, err = l.Call("notify", map[string]any{
		"method": "textDocument/didOpen",
		"params": map[string]any{"textDocument": map[string]any{
			"uri":        uri,
			"languageId": language,
			"version":    1,
			"text":       string(contents),
		}},
	})
	if err != nil {
		return fmt.Errorf("notify didOpen: %w", err)
	}
	l.openedDocuments[uri] = struct{}{}
	return nil
}
