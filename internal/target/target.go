package target

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	KindProject = "project"
	KindFile    = "file"
	KindWebsite = "website"
)

type Info struct {
	Input       string       `json:"input"`
	Kind        string       `json:"kind"`
	DisplayName string       `json:"display_name"`
	Root        string       `json:"root,omitempty"`
	GeneratedAt time.Time    `json:"generated_at"`
	Project     *ProjectInfo `json:"project,omitempty"`
	File        *FileInfo    `json:"file,omitempty"`
	Website     *WebsiteInfo `json:"website,omitempty"`
}

type ProjectInfo struct {
	Root           string            `json:"root"`
	TotalFiles     int               `json:"total_files"`
	TotalDirs      int               `json:"total_dirs"`
	FileSamples    []string          `json:"file_samples"`
	Languages      map[string]int    `json:"languages"`
	Markers        []string          `json:"markers"`
	BuildCommands  []Command         `json:"build_commands"`
	TestCommands   []Command         `json:"test_commands"`
	RunCommands    []Command         `json:"run_commands"`
	PackageScripts map[string]string `json:"package_scripts,omitempty"`
}

type FileInfo struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	Ext       string `json:"ext"`
	Lines     int    `json:"lines"`
	Preview   string `json:"preview"`
}

type WebsiteInfo struct {
	URL         string            `json:"url"`
	Status      string            `json:"status"`
	StatusCode  int               `json:"status_code"`
	ContentType string            `json:"content_type"`
	Title       string            `json:"title"`
	Headers     map[string]string `json:"headers"`
	BodySample  string            `json:"body_sample"`
}

type Command struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Reason  string `json:"reason"`
}

func Resolve(input string) (Info, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		input = "."
	}
	if isWebsite(input) {
		return collectWebsite(input)
	}

	expanded, err := ExpandPath(input)
	if err != nil {
		return Info{}, err
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return Info{}, err
	}
	stat, err := os.Stat(abs)
	if err != nil {
		return Info{}, err
	}
	if stat.IsDir() {
		project, err := collectProject(abs)
		if err != nil {
			return Info{}, err
		}
		return Info{
			Input:       input,
			Kind:        KindProject,
			DisplayName: filepath.Base(abs),
			Root:        abs,
			GeneratedAt: time.Now(),
			Project:     &project,
		}, nil
	}

	file, err := collectFile(abs)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Input:       input,
		Kind:        KindFile,
		DisplayName: filepath.Base(abs),
		Root:        filepath.Dir(abs),
		GeneratedAt: time.Now(),
		File:        &file,
	}, nil
}

func ExpandPath(input string) (string, error) {
	if input == "~" {
		return os.UserHomeDir()
	}
	if strings.HasPrefix(input, "~/") || strings.HasPrefix(input, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		rest := strings.ReplaceAll(input[2:], `\`, "/")
		return filepath.Join(home, filepath.FromSlash(rest)), nil
	}
	return input, nil
}

func (i Info) SummaryJSON() string {
	data, err := json.MarshalIndent(i, "", "  ")
	if err != nil {
		return fmt.Sprintf("{\"error\":%q}", err.Error())
	}
	return string(data)
}

func collectWebsite(rawURL string) (Info, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return Info{}, err
	}
	req.Header.Set("User-Agent", "scry/0.1 passive target collector")
	resp, err := client.Do(req)
	if err != nil {
		return Info{}, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return Info{}, err
	}
	headers := map[string]string{}
	for k, values := range resp.Header {
		headers[k] = strings.Join(values, "; ")
	}
	body := string(data)
	u, _ := url.Parse(rawURL)
	return Info{
		Input:       rawURL,
		Kind:        KindWebsite,
		DisplayName: u.Hostname(),
		GeneratedAt: time.Now(),
		Website: &WebsiteInfo{
			URL:         rawURL,
			Status:      resp.Status,
			StatusCode:  resp.StatusCode,
			ContentType: resp.Header.Get("Content-Type"),
			Title:       extractTitle(body),
			Headers:     headers,
			BodySample:  trimForReport(stripWhitespace(body), 2000),
		},
	}, nil
}

func collectFile(path string) (FileInfo, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return FileInfo{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return FileInfo{}, err
	}
	text := string(data)
	return FileInfo{
		Path:      path,
		SizeBytes: stat.Size(),
		Ext:       filepath.Ext(path),
		Lines:     countLines(text),
		Preview:   trimForReport(text, 4000),
	}, nil
}

func collectProject(root string) (ProjectInfo, error) {
	info := ProjectInfo{
		Root:      root,
		Languages: map[string]int{},
	}

	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			if shouldSkipDir(entry.Name()) {
				return filepath.SkipDir
			}
			info.TotalDirs++
			return nil
		}
		if info.TotalFiles >= 5000 {
			return errors.New("file scan limit reached")
		}
		info.TotalFiles++
		rel, relErr := filepath.Rel(root, path)
		if relErr == nil && len(info.FileSamples) < 120 {
			info.FileSamples = append(info.FileSamples, rel)
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != "" {
			info.Languages[languageName(ext)]++
		}
		return nil
	})
	if err != nil && err.Error() != "file scan limit reached" {
		return info, err
	}

	info.Markers = detectMarkers(root)
	info.PackageScripts = readPackageScripts(root)
	info.BuildCommands = detectBuildCommands(root, info.PackageScripts)
	info.TestCommands = detectTestCommands(root, info.PackageScripts)
	info.RunCommands = detectRunCommands(root, info.PackageScripts)
	sort.Strings(info.Markers)
	return info, nil
}

func isWebsite(input string) bool {
	u, err := url.Parse(input)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func shouldSkipDir(name string) bool {
	switch name {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "dist", "build", "target", "bin", "obj", ".scry", ".lup", ".godot", ".next", ".nuxt", "coverage", ".venv", "venv", "__pycache__":
		return true
	default:
		return strings.HasPrefix(name, ".cache")
	}
}

func detectMarkers(root string) []string {
	markers := []string{}
	for _, name := range []string{"go.mod", "package.json", "pyproject.toml", "requirements.txt", "Cargo.toml", "Makefile", "Dockerfile", "docker-compose.yml", "compose.yml", "pom.xml", "build.gradle", "deno.json"} {
		if exists(filepath.Join(root, name)) {
			markers = append(markers, name)
		}
	}
	for _, pattern := range []string{"*.sln", "*.csproj", "*.fsproj"} {
		matches, _ := filepath.Glob(filepath.Join(root, pattern))
		for _, match := range matches {
			markers = append(markers, filepath.Base(match))
		}
	}
	return markers
}

func detectBuildCommands(root string, scripts map[string]string) []Command {
	cmds := []Command{}
	if exists(filepath.Join(root, "go.mod")) {
		cmds = append(cmds, Command{Name: "Go build", Command: "go build ./...", Reason: "go.mod found"})
	}
	if _, ok := scripts["build"]; ok {
		cmds = append(cmds, Command{Name: "npm build", Command: "npm run build", Reason: "package.json build script found"})
	}
	if exists(filepath.Join(root, "Cargo.toml")) {
		cmds = append(cmds, Command{Name: "Cargo build", Command: "cargo build", Reason: "Cargo.toml found"})
	}
	if hasGlob(root, "*.sln") || hasGlob(root, "*.csproj") || hasGlob(root, "*.fsproj") {
		cmds = append(cmds, Command{Name: ".NET build", Command: "dotnet build", Reason: ".NET project or solution file found"})
	}
	if exists(filepath.Join(root, "Makefile")) {
		cmds = append(cmds, Command{Name: "Make build", Command: "make build", Reason: "Makefile found"})
	}
	return cmds
}

func detectTestCommands(root string, scripts map[string]string) []Command {
	cmds := []Command{}
	if exists(filepath.Join(root, "go.mod")) {
		cmds = append(cmds, Command{Name: "Go tests", Command: "go test ./...", Reason: "go.mod found"})
	}
	if _, ok := scripts["test"]; ok {
		cmds = append(cmds, Command{Name: "npm test", Command: "npm test", Reason: "package.json test script found"})
	}
	if exists(filepath.Join(root, "Cargo.toml")) {
		cmds = append(cmds, Command{Name: "Cargo tests", Command: "cargo test", Reason: "Cargo.toml found"})
	}
	if hasGlob(root, "*.sln") || hasGlob(root, "*.csproj") || hasGlob(root, "*.fsproj") {
		cmds = append(cmds, Command{Name: ".NET tests", Command: "dotnet test", Reason: ".NET project or solution file found"})
	}
	if exists(filepath.Join(root, "pyproject.toml")) || exists(filepath.Join(root, "pytest.ini")) || exists(filepath.Join(root, "tests")) {
		cmds = append(cmds, Command{Name: "Python tests", Command: "python -m pytest", Reason: "Python project or tests directory found"})
	}
	if exists(filepath.Join(root, "Makefile")) {
		cmds = append(cmds, Command{Name: "Make test", Command: "make test", Reason: "Makefile found"})
	}
	return cmds
}

func detectRunCommands(root string, scripts map[string]string) []Command {
	cmds := []Command{}
	if exists(filepath.Join(root, "go.mod")) {
		cmds = append(cmds, detectGoRunCommands(root)...)
	}
	for _, script := range []string{"dev", "start"} {
		if _, ok := scripts[script]; ok {
			cmds = append(cmds, Command{Name: "npm " + script, Command: "npm run " + script, Reason: "package.json " + script + " script found"})
		}
	}
	if exists(filepath.Join(root, "Cargo.toml")) {
		cmds = append(cmds, Command{Name: "Cargo run", Command: "cargo run", Reason: "Cargo.toml found"})
	}
	if hasGlob(root, "*.csproj") || hasGlob(root, "*.fsproj") {
		cmds = append(cmds, Command{Name: ".NET run", Command: "dotnet run", Reason: ".NET project file found"})
	}
	if exists(filepath.Join(root, "main.py")) {
		cmds = append(cmds, Command{Name: "Python main", Command: "python main.py", Reason: "main.py found"})
	}
	return cmds
}

func detectGoRunCommands(root string) []Command {
	cmds := []Command{}
	if dirHasPackageMain(root) {
		cmds = append(cmds, Command{Name: "Go run", Command: "go run .", Reason: "root package main found"})
	}

	cmdRoot := filepath.Join(root, "cmd")
	entries, err := os.ReadDir(cmdRoot)
	if err != nil {
		return cmds
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(cmdRoot, entry.Name())
		if dirHasPackageMain(path) {
			cmds = append(cmds, Command{Name: "Go run " + entry.Name(), Command: "go run ./cmd/" + entry.Name(), Reason: "cmd/" + entry.Name() + " package main found"})
		}
	}
	return cmds
}

func dirHasPackageMain(dir string) bool {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, match := range matches {
		data, err := os.ReadFile(match)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "package main") {
			return true
		}
	}
	return false
}

func readPackageScripts(root string) map[string]string {
	path := filepath.Join(root, "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var parsed struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	return parsed.Scripts
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hasGlob(root, pattern string) bool {
	matches, _ := filepath.Glob(filepath.Join(root, pattern))
	return len(matches) > 0
}

func languageName(ext string) string {
	switch ext {
	case ".go":
		return "Go"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".jsx":
		return "JavaScript JSX"
	case ".py":
		return "Python"
	case ".rs":
		return "Rust"
	case ".cs":
		return "C#"
	case ".lua":
		return "Lua"
	case ".java":
		return "Java"
	case ".php":
		return "PHP"
	case ".rb":
		return "Ruby"
	case ".sh", ".bash", ".zsh":
		return "Shell"
	case ".html", ".css", ".scss", ".sass":
		return strings.TrimPrefix(strings.ToUpper(ext), ".")
	case ".md":
		return "Markdown"
	case ".mod":
		return "Go Module"
	case ".sum":
		return "Go Checksum"
	case ".toml", ".yaml", ".yml", ".json", ".xml":
		return strings.TrimPrefix(strings.ToUpper(ext), ".")
	default:
		return ext
	}
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func extractTitle(body string) string {
	match := titleRe.FindStringSubmatch(body)
	if len(match) < 2 {
		return ""
	}
	return html.UnescapeString(stripWhitespace(match[1]))
}

func stripWhitespace(value string) string {
	fields := strings.Fields(value)
	return strings.Join(fields, " ")
}

func trimForReport(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n...[truncated]"
}

func countLines(value string) int {
	if value == "" {
		return 0
	}
	return strings.Count(value, "\n") + 1
}
