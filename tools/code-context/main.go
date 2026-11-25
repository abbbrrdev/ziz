package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxMessageBytes = 8 << 20
	maxFileBytes    = 1 << 20
	maxReadLines    = 400
	defaultResults  = 20
)

type server struct {
	root string
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolResult struct {
	Content []map[string]string `json:"content"`
	IsError bool                `json:"isError,omitempty"`
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "code-context: cannot get working directory:", err)
		os.Exit(1)
	}
	if configured := os.Getenv("CODE_CONTEXT_ROOT"); configured != "" {
		root = configured
	}
	root, err = filepath.Abs(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "code-context: invalid root:", err)
		os.Exit(1)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		fmt.Fprintln(os.Stderr, "code-context: root must be an existing directory")
		os.Exit(1)
	}
	if err := (&server{root: root}).serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "code-context:", err)
		os.Exit(1)
	}
}

func (s *server) serve(input *os.File, output *os.File) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64*1024), maxMessageBytes)
	writer := bufio.NewWriter(output)
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			if err := writeResponse(writer, response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}}); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(req.Method, "notifications/") {
			continue
		}
		result, rpcErr := s.handle(req)
		resp := response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
		if err := writeResponse(writer, resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}

func writeResponse(w *bufio.Writer, resp response) error {
	encoded, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	if _, err := w.Write(append(encoded, '\n')); err != nil {
		return err
	}
	return w.Flush()
}

func (s *server) handle(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = "2024-11-05"
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "ziz-code-context", "version": "0.1.0"},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		return s.callTool(req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found"}
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "search_code",
			"description": "Search project source files by keywords. Returns matching paths, line numbers, and short surrounding snippets. Read-only; hidden and sensitive files are excluded.",
			"inputSchema": objectSchema(map[string]any{
				"query": map[string]any{"type": "string", "description": "Words or phrase to find in source files."},
				"path":  map[string]any{"type": "string", "description": "Optional directory or file path relative to the project root."},
				"limit": map[string]any{"type": "integer", "description": "Maximum matches to return (1-50, default 20)."},
			}, []string{"query"}),
		},
		{
			"name":        "list_project_files",
			"description": "List project files, optionally filtering paths by a case-insensitive substring. Hidden, generated, and sensitive files are excluded.",
			"inputSchema": objectSchema(map[string]any{
				"path":  map[string]any{"type": "string", "description": "Optional directory path relative to the project root."},
				"query": map[string]any{"type": "string", "description": "Optional substring to filter file paths."},
				"limit": map[string]any{"type": "integer", "description": "Maximum paths to return (1-500, default 200)."},
			}, nil),
		},
		{
			"name":        "read_project_file",
			"description": "Read a text file from the project by relative path, with optional line bounds. Sensitive files and paths outside the project are blocked.",
			"inputSchema": objectSchema(map[string]any{
				"path":       map[string]any{"type": "string", "description": "File path relative to the project root."},
				"start_line": map[string]any{"type": "integer", "description": "First line to read (1-based, default 1)."},
				"end_line":   map[string]any{"type": "integer", "description": "Last line to read (default start_line + 199; maximum 400 lines)."},
			}, []string{"path"}),
		},
	}
}

func objectSchema(properties map[string]any, required []string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func (s *server) callTool(raw json.RawMessage) (any, *rpcError) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "invalid tool arguments"}
	}
	var result string
	var err error
	switch params.Name {
	case "search_code":
		result, err = s.searchCode(params.Arguments)
	case "list_project_files":
		result, err = s.listFiles(params.Arguments)
	case "read_project_file":
		result, err = s.readFile(params.Arguments)
	default:
		return nil, &rpcError{Code: -32602, Message: "unknown tool"}
	}
	if err != nil {
		return toolResult{Content: []map[string]string{{"type": "text", "text": err.Error()}}, IsError: true}, nil
	}
	return toolResult{Content: []map[string]string{{"type": "text", "text": result}}}, nil
}

func (s *server) searchCode(args map[string]any) (string, error) {
	query := strings.TrimSpace(stringArg(args, "query"))
	if query == "" {
		return "", errors.New("query is required")
	}
	terms := strings.Fields(strings.ToLower(query))
	limit := intArg(args, "limit", defaultResults)
	if limit < 1 || limit > 50 {
		return "", errors.New("limit must be between 1 and 50")
	}
	base, err := s.resolvePath(stringArg(args, "path"), true)
	if err != nil {
		return "", err
	}
	type match struct {
		path  string
		line  int
		text  string
		score int
	}
	matches := make([]match, 0, limit)
	err = filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			if path != base && excludedDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || sensitivePath(path) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() > maxFileBytes || !isLikelyText(path) {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil || bytes.IndexByte(content, 0) >= 0 {
			return nil
		}
		lines := strings.Split(string(content), "\n")
		for i, line := range lines {
			lower := strings.ToLower(line)
			score := 0
			for _, term := range terms {
				if strings.Contains(lower, term) {
					score++
				}
			}
			if score == 0 {
				continue
			}
			rel, _ := filepath.Rel(s.root, path)
			matches = append(matches, match{path: filepath.ToSlash(rel), line: i + 1, text: strings.TrimSpace(line), score: score})
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "No matches found.", nil
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].path != matches[j].path {
			return matches[i].path < matches[j].path
		}
		return matches[i].line < matches[j].line
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Matches for %q in %s:\n", query, filepath.Base(s.root))
	for _, item := range matches {
		line := item.text
		if len(line) > 300 {
			line = line[:300] + "…"
		}
		fmt.Fprintf(&out, "- %s:%d: %s\n", item.path, item.line, line)
	}
	return strings.TrimSpace(out.String()), nil
}

func (s *server) listFiles(args map[string]any) (string, error) {
	base, err := s.resolvePath(stringArg(args, "path"), true)
	if err != nil {
		return "", err
	}
	limit := intArg(args, "limit", 200)
	if limit < 1 || limit > 500 {
		return "", errors.New("limit must be between 1 and 500")
	}
	filter := strings.ToLower(strings.TrimSpace(stringArg(args, "query")))
	paths := make([]string, 0, limit)
	err = filepath.WalkDir(base, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if entry.IsDir() {
			if path != base && excludedDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || sensitivePath(path) || !isLikelyText(path) {
			return nil
		}
		rel, _ := filepath.Rel(s.root, path)
		rel = filepath.ToSlash(rel)
		if filter == "" || strings.Contains(strings.ToLower(rel), filter) {
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	if len(paths) > limit {
		paths = paths[:limit]
	}
	if len(paths) == 0 {
		return "No files found.", nil
	}
	return strings.Join(paths, "\n"), nil
}

func (s *server) readFile(args map[string]any) (string, error) {
	path, err := s.resolvePath(stringArg(args, "path"), false)
	if err != nil {
		return "", err
	}
	if sensitivePath(path) || !isLikelyText(path) {
		return "", errors.New("file type or path is blocked")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("file not found")
	}
	if info.Size() > maxFileBytes {
		return "", errors.New("file is larger than 1 MiB")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(content, 0) >= 0 {
		return "", errors.New("binary files cannot be read")
	}
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	start := intArg(args, "start_line", 1)
	end := intArg(args, "end_line", start+199)
	if start < 1 || end < start || end-start+1 > maxReadLines {
		return "", fmt.Errorf("line range must contain 1-%d lines and start at 1 or later", maxReadLines)
	}
	if start > len(lines) {
		return "", errors.New("start_line is past end of file")
	}
	if end > len(lines) {
		end = len(lines)
	}
	rel, _ := filepath.Rel(s.root, path)
	var out strings.Builder
	fmt.Fprintf(&out, "%s (lines %d-%d):\n", filepath.ToSlash(rel), start, end)
	for i := start - 1; i < end; i++ {
		fmt.Fprintf(&out, "%d: %s\n", i+1, lines[i])
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func (s *server) resolvePath(relative string, allowRoot bool) (string, error) {
	if filepath.IsAbs(relative) {
		return "", errors.New("use a relative path inside the project")
	}
	clean := filepath.Clean(relative)
	if clean == "." || clean == "" {
		if allowRoot {
			return s.root, nil
		}
		return "", errors.New("path is required")
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes the project root")
	}
	full := filepath.Join(s.root, clean)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", errors.New("path not found")
	}
	rel, err := filepath.Rel(s.root, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path escapes the project root")
	}
	return resolved, nil
}

func excludedDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "dist", "build", "target", "coverage", "Pods", ".next", ".venv", "venv", "bin":
		return true
	default:
		return false
	}
}

func sensitivePath(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(base))
	if strings.HasPrefix(base, ".env") || base == "credentials" || strings.HasPrefix(base, "credentials.") || strings.HasPrefix(base, "service-account") {
		return true
	}
	switch ext {
	case ".pem", ".key", ".p12", ".pfx", ".crt", ".cer", ".der":
		return true
	}
	switch base {
	case "id_rsa", "id_ed25519", "known_hosts", "authorized_keys":
		return true
	}
	return false
}

func isLikelyText(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go", ".mod", ".sum", ".md", ".txt", ".rst", ".yaml", ".yml", ".toml", ".json", ".jsonc", ".xml", ".html", ".css", ".scss", ".js", ".jsx", ".ts", ".tsx", ".py", ".rb", ".rs", ".c", ".h", ".cc", ".cpp", ".swift", ".kt", ".java", ".sh", ".bash", ".zsh", ".sql", ".graphql", ".proto", ".vue", ".svelte", ".dart", ".ex", ".exs", ".lock", ".ini", ".conf", ".properties", ".gradle", ".make", ".mk", ".dockerfile", ".gitignore", ".editorconfig":
		return true
	}
	name := strings.ToLower(filepath.Base(path))
	return name == "makefile" || name == "dockerfile" || name == "justfile" || name == "license" || name == "readme" || name == "claude.md" || name == "agents.md"
}

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return value
}

func intArg(args map[string]any, key string, fallback int) int {
	value, ok := args[key].(float64)
	if !ok {
		return fallback
	}
	return int(value)
}
