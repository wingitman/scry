package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Locations []Location `toml:"locations"`
	Apps      Apps       `toml:"apps"`
	Keybinds  Keybinds   `toml:"keybinds"`
	LLM       LLMConfig  `toml:"llm"`
}

type Location struct {
	Name string `toml:"name"`
	Path string `toml:"path"`
}

type LLMConfig struct {
	BaseURL     string `toml:"base_url"`
	Model       string `toml:"model"`
	APIKey      string `toml:"api_key"`
	TimeoutSecs int    `toml:"timeout_secs"`
}

type Apps struct {
	Editor string `toml:"editor"`
}

type Keybinds struct {
	Up          string `toml:"up"`
	Down        string `toml:"down"`
	PageUp      string `toml:"page_up"`
	PageDown    string `toml:"page_down"`
	DetailUp    string `toml:"detail_up"`
	DetailDown  string `toml:"detail_down"`
	Confirm     string `toml:"confirm"`
	Back        string `toml:"back"`
	Quit        string `toml:"quit"`
	NewRun      string `toml:"new_run"`
	Search      string `toml:"search"`
	Reload      string `toml:"reload"`
	OpenReport  string `toml:"open_report"`
	OpenJSON    string `toml:"open_json"`
	OpenTests   string `toml:"open_tests"`
	OpenPrompt  string `toml:"open_prompt"`
	RunTests    string `toml:"run_tests"`
	EditHarness string `toml:"edit_harness"`
	OpenConfig  string `toml:"open_config"`
}

func Load() (Config, error) {
	cfg := Default()

	path, err := ConfigPath()
	if err != nil {
		return cfg, err
	}
	if _, statErr := os.Stat(path); statErr == nil {
		if _, err := toml.DecodeFile(path, &cfg); err != nil {
			return cfg, err
		}
		applyDefaults(&cfg)
		if err := Write(path, cfg); err != nil {
			return cfg, err
		}
	} else if errors.Is(statErr, os.ErrNotExist) {
		legacyPath, legacyErr := LegacyConfigPath()
		if legacyErr == nil {
			if _, legacyStatErr := os.Stat(legacyPath); legacyStatErr == nil {
				if _, err := toml.DecodeFile(legacyPath, &cfg); err != nil {
					return cfg, err
				}
				applyDefaults(&cfg)
				if err := Write(path, cfg); err != nil {
					return cfg, err
				}
			} else if err := Write(path, cfg); err != nil {
				return cfg, err
			}
		} else if err := Write(path, cfg); err != nil {
			return cfg, err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return cfg, statErr
	}

	for i := range cfg.Locations {
		cfg.Locations[i].Path = CleanUserPath(cfg.Locations[i].Path)
	}

	if v := strings.TrimSpace(os.Getenv("SCRY_BASE_URL")); v != "" {
		cfg.LLM.BaseURL = v
	}
	if v := strings.TrimSpace(os.Getenv("SCRY_MODEL")); v != "" {
		cfg.LLM.Model = v
	}
	if v := os.Getenv("SCRY_API_KEY"); v != "" {
		cfg.LLM.APIKey = v
	}
	if cfg.LLM.TimeoutSecs <= 0 {
		cfg.LLM.TimeoutSecs = 120
	}

	return cfg, nil
}

func Default() Config {
	return Config{
		Keybinds: Keybinds{
			Up:          "up",
			Down:        "down",
			PageUp:      "pgup",
			PageDown:    "pgdown",
			DetailUp:    "ctrl+u",
			DetailDown:  "ctrl+d",
			Confirm:     "enter",
			Back:        "esc",
			Quit:        "q",
			NewRun:      "n",
			Search:      "/",
			Reload:      "r",
			OpenReport:  "v",
			OpenJSON:    "j",
			OpenTests:   "t",
			OpenPrompt:  "p",
			RunTests:    "x",
			EditHarness: "e",
			OpenConfig:  "o",
		},
		LLM: LLMConfig{
			BaseURL:     "http://localhost:11434/v1",
			TimeoutSecs: 120,
		},
	}
}

func ConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "delbysoft", "scry"), nil
}

func ConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "delbysoft", "scry.toml"), nil
}

func LegacyConfigPath() (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "scry.toml"), nil
}

func Write(path string, cfg Config) error {
	if path == "" {
		var err error
		path, err = ConfigPath()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(BuildTOML(cfg)), 0o644)
}

func AddLocations(cfg Config, inputs []string) (Config, error) {
	seen := map[string]bool{}
	for _, loc := range cfg.Locations {
		seen[CleanUserPath(loc.Path)] = true
	}
	for _, raw := range inputs {
		path := CleanUserPath(raw)
		if path == "" || seen[path] {
			continue
		}
		name := filepath.Base(path)
		if name == "." || name == string(filepath.Separator) || name == "" {
			name = path
		}
		cfg.Locations = append(cfg.Locations, Location{Name: name, Path: path})
		seen[path] = true
	}
	if err := Write("", cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func BuildTOML(cfg Config) string {
	var b bytes.Buffer
	b.WriteString("# scry configuration file\n")
	b.WriteString("# Stores work locations, run-browser preferences, and LLM settings.\n\n")
	b.WriteString("# Add one block per work root that should be scanned for .scry/runs.\n")
	if len(cfg.Locations) == 0 {
		b.WriteString("# [[locations]]\n")
		b.WriteString("# name = \"Work\"\n")
		b.WriteString("# path = \"~/Work\"\n\n")
	} else {
		for _, loc := range cfg.Locations {
			b.WriteString("[[locations]]\n")
			b.WriteString("name = " + quote(loc.Name) + "\n")
			b.WriteString("path = " + quote(loc.Path) + "\n\n")
		}
	}

	b.WriteString("[llm]\n")
	b.WriteString("base_url = " + quote(cfg.LLM.BaseURL) + "\n")
	b.WriteString("model = " + quote(cfg.LLM.Model) + "\n")
	b.WriteString("api_key = " + quote(cfg.LLM.APIKey) + "\n")
	b.WriteString(fmt.Sprintf("timeout_secs = %d\n", cfg.LLM.TimeoutSecs))
	b.WriteString("\n[apps]\n")
	b.WriteString("editor = " + quote(cfg.Apps.Editor) + "\n")
	b.WriteString("\n[keybinds]\n")
	b.WriteString("up = " + quote(cfg.Keybinds.Up) + "\n")
	b.WriteString("down = " + quote(cfg.Keybinds.Down) + "\n")
	b.WriteString("page_up = " + quote(cfg.Keybinds.PageUp) + "\n")
	b.WriteString("page_down = " + quote(cfg.Keybinds.PageDown) + "\n")
	b.WriteString("detail_up = " + quote(cfg.Keybinds.DetailUp) + "\n")
	b.WriteString("detail_down = " + quote(cfg.Keybinds.DetailDown) + "\n")
	b.WriteString("confirm = " + quote(cfg.Keybinds.Confirm) + "\n")
	b.WriteString("back = " + quote(cfg.Keybinds.Back) + "\n")
	b.WriteString("quit = " + quote(cfg.Keybinds.Quit) + "\n")
	b.WriteString("new_run = " + quote(cfg.Keybinds.NewRun) + "\n")
	b.WriteString("search = " + quote(cfg.Keybinds.Search) + "\n")
	b.WriteString("reload = " + quote(cfg.Keybinds.Reload) + "\n")
	b.WriteString("open_report = " + quote(cfg.Keybinds.OpenReport) + "\n")
	b.WriteString("open_json = " + quote(cfg.Keybinds.OpenJSON) + "\n")
	b.WriteString("open_tests = " + quote(cfg.Keybinds.OpenTests) + "\n")
	b.WriteString("open_prompt = " + quote(cfg.Keybinds.OpenPrompt) + "\n")
	b.WriteString("run_tests = " + quote(cfg.Keybinds.RunTests) + "\n")
	b.WriteString("edit_harness = " + quote(cfg.Keybinds.EditHarness) + "\n")
	b.WriteString("open_config = " + quote(cfg.Keybinds.OpenConfig) + "\n")
	return b.String()
}

func CleanUserPath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.Trim(path, "\"'")
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		home, err := os.UserHomeDir()
		if err == nil {
			if path == "~" {
				path = home
			} else {
				rest := strings.ReplaceAll(path[2:], `\`, "/")
				path = filepath.Join(home, filepath.FromSlash(rest))
			}
		}
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Clean(path)
}

func applyDefaults(cfg *Config) {
	d := Default()
	if cfg.LLM.BaseURL == "" {
		cfg.LLM.BaseURL = d.LLM.BaseURL
	}
	if cfg.LLM.TimeoutSecs <= 0 {
		cfg.LLM.TimeoutSecs = d.LLM.TimeoutSecs
	}
	if cfg.Keybinds.Up == "" {
		cfg.Keybinds.Up = d.Keybinds.Up
	}
	if cfg.Keybinds.Down == "" {
		cfg.Keybinds.Down = d.Keybinds.Down
	}
	if cfg.Keybinds.PageUp == "" {
		cfg.Keybinds.PageUp = d.Keybinds.PageUp
	}
	if cfg.Keybinds.PageDown == "" {
		cfg.Keybinds.PageDown = d.Keybinds.PageDown
	}
	if cfg.Keybinds.DetailUp == "" {
		cfg.Keybinds.DetailUp = d.Keybinds.DetailUp
	}
	if cfg.Keybinds.DetailDown == "" {
		cfg.Keybinds.DetailDown = d.Keybinds.DetailDown
	}
	if cfg.Keybinds.Confirm == "" {
		cfg.Keybinds.Confirm = d.Keybinds.Confirm
	}
	if cfg.Keybinds.Back == "" {
		cfg.Keybinds.Back = d.Keybinds.Back
	}
	if cfg.Keybinds.Quit == "" {
		cfg.Keybinds.Quit = d.Keybinds.Quit
	}
	if cfg.Keybinds.NewRun == "" {
		cfg.Keybinds.NewRun = d.Keybinds.NewRun
	}
	if cfg.Keybinds.Search == "" {
		cfg.Keybinds.Search = d.Keybinds.Search
	}
	if cfg.Keybinds.Reload == "" {
		cfg.Keybinds.Reload = d.Keybinds.Reload
	}
	if cfg.Keybinds.OpenReport == "" {
		cfg.Keybinds.OpenReport = d.Keybinds.OpenReport
	}
	if cfg.Keybinds.OpenJSON == "" {
		cfg.Keybinds.OpenJSON = d.Keybinds.OpenJSON
	}
	if cfg.Keybinds.OpenTests == "" {
		cfg.Keybinds.OpenTests = d.Keybinds.OpenTests
	}
	if cfg.Keybinds.OpenPrompt == "" {
		cfg.Keybinds.OpenPrompt = d.Keybinds.OpenPrompt
	}
	if cfg.Keybinds.RunTests == "" {
		cfg.Keybinds.RunTests = d.Keybinds.RunTests
	}
	if cfg.Keybinds.EditHarness == "" {
		cfg.Keybinds.EditHarness = d.Keybinds.EditHarness
	}
	if cfg.Keybinds.OpenConfig == "" {
		cfg.Keybinds.OpenConfig = d.Keybinds.OpenConfig
	}
}

func quote(s string) string {
	return fmt.Sprintf("%q", s)
}
