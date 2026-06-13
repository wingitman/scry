package tasks

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/wingitman/scry/internal/config"
)

//go:embed defaults/*.task.md
var defaultsFS embed.FS

type Task struct {
	Meta   Metadata `json:"meta"`
	Body   string   `json:"body"`
	Source string   `json:"source"`
}

type Metadata struct {
	ID          string   `toml:"id" json:"id"`
	Name        string   `toml:"name" json:"name"`
	Description string   `toml:"description" json:"description"`
	TargetTypes []string `toml:"target_types" json:"target_types"`
	Risk        string   `toml:"risk" json:"risk"`
	Outputs     []string `toml:"outputs" json:"outputs"`
}

func LoadAll(projectRoot string) ([]Task, error) {
	byID := map[string]Task{}

	if err := loadEmbedded(byID); err != nil {
		return nil, err
	}
	if err := loadFromDir(byID, mustUserTasksDir()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectRoot) != "" {
		if err := loadFromDir(byID, filepath.Join(projectRoot, ".scry", "tasks")); err != nil {
			return nil, err
		}
	}

	out := make([]Task, 0, len(byID))
	for _, task := range byID {
		out = append(out, task)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Meta.ID < out[j].Meta.ID })
	return out, nil
}

func Find(all []Task, id string) (Task, bool) {
	id = strings.TrimSpace(id)
	for _, task := range all {
		if task.Meta.ID == id {
			return task, true
		}
	}
	return Task{}, false
}

func SupportsTarget(task Task, targetKind string) bool {
	if len(task.Meta.TargetTypes) == 0 {
		return true
	}
	for _, kind := range task.Meta.TargetTypes {
		if kind == targetKind {
			return true
		}
	}
	return false
}

func UserTasksDir() (string, error) {
	dir, err := config.ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tasks"), nil
}

func EnsureUserEditable(id, projectRoot string) (string, error) {
	loaded, err := LoadAll(projectRoot)
	if err != nil {
		return "", err
	}
	task, ok := Find(loaded, id)
	if !ok {
		return "", fmt.Errorf("unknown task %q", id)
	}

	dir, err := UserTasksDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, task.Meta.ID+".task.md")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	return path, os.WriteFile(path, []byte(Serialize(task)), 0o644)
}

func OpenEditor(path string) error {
	cfg, _ := config.Load()
	cmd, err := EditorCommandWithEditor(path, cfg.Apps.Editor)
	if err != nil {
		return err
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func EditorCommand(path string) (*exec.Cmd, error) {
	return EditorCommandWithEditor(path, "")
}

func EditorCommandWithEditor(path, configuredEditor string) (*exec.Cmd, error) {
	editor := strings.TrimSpace(configuredEditor)
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("VISUAL"))
	}
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		if runtime.GOOS == "windows" {
			editor = "notepad"
		} else {
			editor = "vi"
		}
	}

	parts := strings.Fields(editor)
	if len(parts) == 0 {
		return nil, errors.New("no editor configured")
	}
	return exec.Command(parts[0], append(parts[1:], path)...), nil
}

func Serialize(task Task) string {
	var b strings.Builder
	b.WriteString("+++\n")
	b.WriteString(fmt.Sprintf("id = %q\n", task.Meta.ID))
	b.WriteString(fmt.Sprintf("name = %q\n", task.Meta.Name))
	b.WriteString(fmt.Sprintf("description = %q\n", task.Meta.Description))
	b.WriteString(fmt.Sprintf("target_types = [%s]\n", quoteList(task.Meta.TargetTypes)))
	b.WriteString(fmt.Sprintf("risk = %q\n", task.Meta.Risk))
	b.WriteString(fmt.Sprintf("outputs = [%s]\n", quoteList(task.Meta.Outputs)))
	b.WriteString("+++\n")
	b.WriteString(strings.TrimSpace(task.Body))
	b.WriteString("\n")
	return b.String()
}

func loadEmbedded(byID map[string]Task) error {
	return fs.WalkDir(defaultsFS, "defaults", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".task.md") {
			return nil
		}
		data, err := defaultsFS.ReadFile(path)
		if err != nil {
			return err
		}
		task, err := Parse(string(data), "embedded:"+filepath.Base(path))
		if err != nil {
			return err
		}
		byID[task.Meta.ID] = task
		return nil
	})
}

func loadFromDir(byID map[string]Task, dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".task.md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		task, err := Parse(string(data), path)
		if err != nil {
			return err
		}
		byID[task.Meta.ID] = task
	}
	return nil
}

func Parse(raw, source string) (Task, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(raw, "+++\n") {
		return Task{}, fmt.Errorf("%s: missing TOML front matter", source)
	}
	rest := strings.TrimPrefix(raw, "+++\n")
	idx := strings.Index(rest, "\n+++\n")
	if idx < 0 {
		return Task{}, fmt.Errorf("%s: unterminated TOML front matter", source)
	}

	var meta Metadata
	if _, err := toml.Decode(rest[:idx], &meta); err != nil {
		return Task{}, fmt.Errorf("%s: %w", source, err)
	}
	meta.ID = strings.TrimSpace(meta.ID)
	meta.Name = strings.TrimSpace(meta.Name)
	if meta.ID == "" || meta.Name == "" {
		return Task{}, fmt.Errorf("%s: id and name are required", source)
	}

	body := strings.TrimSpace(rest[idx+6:])
	return Task{Meta: meta, Body: body, Source: source}, nil
}

func quoteList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	return strings.Join(quoted, ", ")
}

func mustUserTasksDir() string {
	dir, err := UserTasksDir()
	if err != nil {
		return ""
	}
	return dir
}
