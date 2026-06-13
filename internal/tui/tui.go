package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/wingitman/scry/internal/config"
	"github.com/wingitman/scry/internal/runner"
	"github.com/wingitman/scry/internal/runs"
	"github.com/wingitman/scry/internal/tasks"
)

type mode int

const (
	modeLoading mode = iota
	modeOnboarding
	modeBrowser
	modeSearch
	modeNewTarget
	modeNewTask
	modeNewReview
	modeRunning
	modeDone
	modeViewer
	modeError
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))
	accentStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	helpStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	mutedStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	selectedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("15")).Background(lipgloss.Color("25"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	boxStyle      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2)
)

type model struct {
	cfg     config.Config
	keys    resolvedKeys
	mode    mode
	width   int
	height  int
	status  string
	err     error
	loading bool

	runs         []runs.Run
	filtered     []runs.Run
	warnings     []string
	cursor       int
	offset       int
	detailScroll int

	locInput    textinput.Model
	filterInput textinput.Model
	targetInput textinput.Model
	taskList    list.Model
	loadedTasks []tasks.Task
	selected    tasks.Task

	result runner.Result

	viewer       viewport.Model
	viewerTitle  string
	viewerPath   string
	viewerReturn mode

	projectRoot string
}

type resolvedKeys struct {
	up, down, pageUp, pageDown, detailUp, detailDown, confirm, back, quit, newRun, search, reload, openReport, openJSON, openTests, openPrompt, runTests, editHarness, openConfig string
}

func resolveKeys(k config.Keybinds) resolvedKeys {
	return resolvedKeys{
		up:          k.Up,
		down:        k.Down,
		pageUp:      k.PageUp,
		pageDown:    k.PageDown,
		detailUp:    k.DetailUp,
		detailDown:  k.DetailDown,
		confirm:     k.Confirm,
		back:        k.Back,
		quit:        k.Quit,
		newRun:      k.NewRun,
		search:      k.Search,
		reload:      k.Reload,
		openReport:  k.OpenReport,
		openJSON:    k.OpenJSON,
		openTests:   k.OpenTests,
		openPrompt:  k.OpenPrompt,
		runTests:    k.RunTests,
		editHarness: k.EditHarness,
		openConfig:  k.OpenConfig,
	}
}

type taskItem struct{ task tasks.Task }

func (i taskItem) Title() string       { return i.task.Meta.Name }
func (i taskItem) Description() string { return i.task.Meta.Description }
func (i taskItem) FilterValue() string { return i.task.Meta.ID + " " + i.task.Meta.Name }

type scanMsg runs.Result

type runFinishedMsg struct {
	result runner.Result
	err    error
}

type viewerLoadedMsg struct {
	title string
	path  string
	body  string
	err   error
}

type editorClosedMsg struct {
	kind string
	err  error
}

func Run() error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	loaded, err := tasks.LoadAll(cwd)
	if err != nil {
		return err
	}

	m := newModel(cfg, loaded, cwd)
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func newModel(cfg config.Config, loaded []tasks.Task, cwd string) model {
	locInput := textinput.New()
	locInput.Placeholder = "~/Work, ~/Projects"
	locInput.CharLimit = 2048
	locInput.Width = 80
	locInput.Focus()

	filterInput := textinput.New()
	filterInput.Placeholder = "filter: task:security project:scry kind:project ai:true from:2026-06-01"
	filterInput.CharLimit = 1024
	filterInput.Width = 80

	targetInput := textinput.New()
	targetInput.Placeholder = ". or /path/to/project or https://example.com"
	targetInput.SetValue(".")
	targetInput.CharLimit = 4096
	targetInput.Width = 80

	taskList := list.New(taskItems(loaded), list.NewDefaultDelegate(), 80, 20)
	taskList.Title = "Select Task Harness"
	taskList.SetShowStatusBar(false)
	taskList.SetFilteringEnabled(true)
	taskList.Styles.Title = titleStyle

	m := model{
		cfg:          cfg,
		keys:         resolveKeys(cfg.Keybinds),
		locInput:     locInput,
		filterInput:  filterInput,
		targetInput:  targetInput,
		taskList:     taskList,
		loadedTasks:  loaded,
		projectRoot:  cwd,
		viewer:       viewport.New(80, 20),
		viewerReturn: modeBrowser,
	}
	if len(cfg.Locations) == 0 {
		m.mode = modeOnboarding
	} else {
		m.mode = modeLoading
		m.loading = true
	}
	return m
}

func taskItems(loaded []tasks.Task) []list.Item {
	items := make([]list.Item, 0, len(loaded))
	for _, task := range loaded {
		items = append(items, taskItem{task: task})
	}
	return items
}

func (m model) Init() tea.Cmd {
	if m.mode == modeLoading {
		return m.scanCmd()
	}
	return textinput.Blink
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.taskList.SetSize(max(20, msg.Width-4), max(8, msg.Height-8))
		m.viewer.Width = max(20, msg.Width-4)
		m.viewer.Height = max(8, msg.Height-6)
		return m, nil
	case scanMsg:
		m.loading = false
		m.runs = msg.Runs
		m.warnings = msg.Warnings
		m.applyFilter()
		m.mode = modeBrowser
		m.status = fmt.Sprintf("scanned %d runs", len(m.runs))
		return m, nil
	case runFinishedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.mode = modeError
			return m, nil
		}
		m.result = msg.result
		m.mode = modeDone
		m.status = "run complete"
		return m, nil
	case viewerLoadedMsg:
		if msg.err != nil {
			m.status = msg.err.Error()
			return m, nil
		}
		m.viewerTitle = msg.title
		m.viewerPath = msg.path
		m.viewer.SetContent(msg.body)
		m.viewer.GotoTop()
		m.mode = modeViewer
		return m, nil
	case editorClosedMsg:
		if msg.err != nil {
			m.status = "editor failed: " + msg.err.Error()
			return m, nil
		}
		if msg.kind == "config" {
			cfg, err := config.Load()
			if err != nil {
				m.status = "config reload failed: " + err.Error()
				return m, nil
			}
			m.cfg = cfg
			m.keys = resolveKeys(cfg.Keybinds)
			m.status = "config edited"
			if len(cfg.Locations) == 0 {
				m.mode = modeOnboarding
				return m, textinput.Blink
			}
			m.mode = modeLoading
			m.loading = true
			return m, m.scanCmd()
		}
		loaded, err := tasks.LoadAll(m.projectRoot)
		if err != nil {
			m.status = "task reload failed: " + err.Error()
			return m, nil
		}
		m.loadedTasks = loaded
		m.taskList.SetItems(taskItems(loaded))
		m.status = "task harness edited"
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m.updateKey(msg)
	}
	if m.mode == modeViewer {
		var cmd tea.Cmd
		m.viewer, cmd = m.viewer.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	switch m.mode {
	case modeOnboarding:
		return m.updateOnboarding(key, msg)
	case modeBrowser:
		return m.updateBrowser(key)
	case modeSearch:
		return m.updateSearch(key, msg)
	case modeNewTarget:
		return m.updateNewTarget(key, msg)
	case modeNewTask:
		return m.updateNewTask(key, msg)
	case modeNewReview:
		return m.updateNewReview(key)
	case modeDone:
		return m.updateDone(key)
	case modeViewer:
		return m.updateViewer(key, msg)
	case modeError:
		return m.updateError(key)
	case modeLoading, modeRunning:
		if keyIs(key, m.keys.quit) {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m model) updateOnboarding(key string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.confirm:
		locations := splitLocations(m.locInput.Value())
		if len(locations) == 0 {
			m.status = "enter at least one work location"
			return m, nil
		}
		cfg, err := config.AddLocations(m.cfg, locations)
		if err != nil {
			m.err = err
			m.mode = modeError
			return m, nil
		}
		m.cfg = cfg
		m.mode = modeLoading
		m.loading = true
		return m, m.scanCmd()
	}
	var cmd tea.Cmd
	m.locInput, cmd = m.locInput.Update(msg)
	return m, cmd
}

func (m model) updateBrowser(key string) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.newRun:
		m.mode = modeNewTarget
		m.targetInput.Focus()
		return m, textinput.Blink
	case m.keys.search:
		m.mode = modeSearch
		m.filterInput.Focus()
		return m, textinput.Blink
	case m.keys.reload:
		m.mode = modeLoading
		m.loading = true
		m.status = "scanning..."
		return m, m.scanCmd()
	case m.keys.openConfig:
		return m, editConfigCmd(m.cfg)
	case m.keys.back:
		if m.filterInput.Value() != "" {
			m.filterInput.SetValue("")
			m.applyFilter()
		}
	case m.keys.up:
		m.move(-1)
	case m.keys.down:
		m.move(1)
	case m.keys.pageUp:
		m.move(-10)
	case m.keys.pageDown:
		m.move(10)
	case m.keys.detailUp:
		m.detailScroll -= max(1, m.contentHeight()/2)
		if m.detailScroll < 0 {
			m.detailScroll = 0
		}
	case m.keys.detailDown:
		m.detailScroll += max(1, m.contentHeight()/2)
	case m.keys.confirm, m.keys.openReport:
		if run := m.selectedRun(); run != nil {
			m.viewerReturn = modeBrowser
			return m, loadFileCmd(run.ReportPath, "report.md")
		}
	case m.keys.openJSON:
		if run := m.selectedRun(); run != nil {
			m.viewerReturn = modeBrowser
			return m, loadFileCmd(run.JSONPath, "report.json")
		}
	case m.keys.openTests:
		if run := m.selectedRun(); run != nil {
			m.viewerReturn = modeBrowser
			return m, loadFileCmd(filepath.Join(run.RunDir, "tests", "README.md"), "tests/README.md")
		}
	case m.keys.openPrompt:
		if run := m.selectedRun(); run != nil {
			m.viewerReturn = modeBrowser
			return m, loadFileCmd(filepath.Join(run.PromptsDir, "user.md"), "prompts/user.md")
		}
	case m.keys.runTests:
		if run := m.selectedRun(); run != nil {
			m.viewerReturn = modeBrowser
			m.status = "running generated tests..."
			return m, runTestsCmd(*run)
		}
	case m.keys.editHarness:
		if run := m.selectedRun(); run != nil {
			return m, editTaskCmd(run.Data.Task.ID, m.projectRoot, m.cfg.Apps.Editor)
		}
	}
	return m, nil
}

func (m model) updateSearch(key string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.confirm, m.keys.back:
		m.filterInput.Blur()
		m.mode = modeBrowser
		return m, nil
	case m.keys.quit:
		return m, tea.Quit
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.applyFilter()
	return m, cmd
}

func (m model) updateNewTarget(key string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.back:
		m.mode = modeBrowser
		m.targetInput.Blur()
		return m, nil
	case m.keys.confirm:
		if strings.TrimSpace(m.targetInput.Value()) != "" {
			m.mode = modeNewTask
			m.targetInput.Blur()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.targetInput, cmd = m.targetInput.Update(msg)
	return m, cmd
}

func (m model) updateNewTask(key string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.back:
		m.mode = modeNewTarget
		m.targetInput.Focus()
		return m, textinput.Blink
	case m.keys.confirm:
		if item, ok := m.taskList.SelectedItem().(taskItem); ok {
			m.selected = item.task
			m.mode = modeNewReview
		}
		return m, nil
	case m.keys.editHarness:
		if item, ok := m.taskList.SelectedItem().(taskItem); ok {
			return m, editTaskCmd(item.task.Meta.ID, m.projectRoot, m.cfg.Apps.Editor)
		}
	}
	var cmd tea.Cmd
	m.taskList, cmd = m.taskList.Update(msg)
	return m, cmd
}

func (m model) updateNewReview(key string) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.back:
		m.mode = modeNewTask
	case m.keys.reload, m.keys.confirm:
		m.mode = modeRunning
		m.loading = true
		return m, runTaskCmd(m.targetInput.Value(), m.selected.Meta.ID)
	}
	return m, nil
}

func (m model) updateDone(key string) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case "b", m.keys.back:
		m.mode = modeLoading
		m.loading = true
		return m, m.scanCmd()
	case m.keys.newRun:
		m.mode = modeNewTarget
		m.targetInput.Focus()
		return m, textinput.Blink
	case m.keys.confirm, m.keys.openReport:
		m.viewerReturn = modeDone
		return m, loadFileCmd(m.result.ReportPath, "report.md")
	case m.keys.openJSON:
		m.viewerReturn = modeDone
		return m, loadFileCmd(m.result.JSONPath, "report.json")
	case m.keys.openTests:
		m.viewerReturn = modeDone
		return m, loadFileCmd(filepath.Join(m.result.RunDir, "tests", "README.md"), "tests/README.md")
	case m.keys.openPrompt:
		m.viewerReturn = modeDone
		return m, loadFileCmd(filepath.Join(m.result.RunDir, "prompts", "user.md"), "prompts/user.md")
	case m.keys.runTests:
		m.viewerReturn = modeDone
		return m, runTestsPathCmd(m.result.RunDir, m.result.RunTestsPath)
	case m.keys.openConfig:
		return m, editConfigCmd(m.cfg)
	}
	return m, nil
}

func (m model) updateViewer(key string, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.back, m.keys.quit:
		m.mode = m.viewerReturn
		return m, nil
	}
	var cmd tea.Cmd
	m.viewer, cmd = m.viewer.Update(msg)
	return m, cmd
}

func (m model) updateError(key string) (tea.Model, tea.Cmd) {
	switch key {
	case m.keys.quit:
		return m, tea.Quit
	case m.keys.back, "b":
		if len(m.runs) > 0 || len(m.cfg.Locations) > 0 {
			m.mode = modeBrowser
		} else {
			m.mode = modeOnboarding
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.width == 0 {
		return "Loading..."
	}
	var b strings.Builder
	b.WriteString(m.header())
	b.WriteString("\n")
	switch m.mode {
	case modeOnboarding:
		b.WriteString(m.viewOnboarding())
	case modeLoading:
		b.WriteString("\n  " + mutedStyle.Render("scanning configured work locations...") + "\n")
	case modeBrowser:
		b.WriteString(m.viewBrowser(false))
	case modeSearch:
		b.WriteString(m.viewBrowser(true))
	case modeNewTarget:
		b.WriteString(m.viewNewTarget())
	case modeNewTask:
		b.WriteString("\n" + m.taskList.View() + "\n" + helpStyle.Render(renderKey(m.keys.confirm)+" select  "+renderKey(m.keys.editHarness)+" edit harness  "+renderKey(m.keys.back)+" back  "+renderKey(m.keys.quit)+" quit"))
	case modeNewReview:
		b.WriteString(m.viewNewReview())
	case modeRunning:
		b.WriteString("\n  " + mutedStyle.Render("scry is investigating...") + "\n")
	case modeDone:
		b.WriteString(m.viewDone())
	case modeViewer:
		b.WriteString(m.viewViewer())
	case modeError:
		b.WriteString(m.viewError())
	}
	return b.String()
}

func (m model) header() string {
	left := titleStyle.Render("scry")
	if m.loading {
		left += mutedStyle.Render("  scanning")
	} else {
		left += mutedStyle.Render(fmt.Sprintf("  %d runs", len(m.runs)))
	}
	if m.filterInput.Value() != "" {
		left += " " + accentStyle.Render("[filter]")
	}
	brand := accentStyle.Render("delby") + titleStyle.Render("soft")
	pad := m.width - lipgloss.Width(left) - lipgloss.Width(brand) - 1
	if pad < 1 {
		pad = 1
	}
	rule := mutedStyle.Render(strings.Repeat("─", max(1, m.width)))
	return left + strings.Repeat(" ", pad) + brand + "\n" + rule
}

func (m model) viewOnboarding() string {
	lines := []string{
		"",
		"  " + titleStyle.Render("Choose Work Locations"),
		"",
		"  scry indexes generated investigation runs across your projects.",
		"  Enter one or more roots separated by commas.",
		"",
		"  Example: " + mutedStyle.Render("~/Work, ~/Projects"),
		"",
		"  " + accentStyle.Render("locations") + " " + m.locInput.View(),
		"",
		"  " + helpStyle.Render(renderKey(m.keys.confirm)+" save and scan  "+renderKey(m.keys.quit)+" quit"),
	}
	if m.status != "" {
		lines = append(lines, "", "  "+errorStyle.Render(m.status))
	}
	return strings.Join(lines, "\n")
}

func (m model) viewBrowser(searching bool) string {
	listW := min(max(38, m.width/3), max(38, m.width-40))
	detailW := max(20, m.width-listW-1)
	height := m.contentHeight()
	left := m.renderRunList(listW, height)
	right := m.renderRunDetail(detailW, height)
	var b strings.Builder
	for i := 0; i < height; i++ {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		b.WriteString(padRight(l, listW))
		b.WriteString(mutedStyle.Render("│"))
		b.WriteString(truncate(r, detailW))
		b.WriteString("\n")
	}
	b.WriteString(mutedStyle.Render(strings.Repeat("─", max(1, m.width))) + "\n")
	if searching {
		b.WriteString(accentStyle.Render(m.keys.search) + " " + m.filterInput.View() + "\n")
		if summary := runs.Summary(m.filterInput.Value()); summary != "" {
			b.WriteString("  " + mutedStyle.Render("parsed: "+summary) + "\n")
		}
	}
	b.WriteString(m.statusLine())
	return b.String()
}

func (m model) renderRunList(width, height int) []string {
	lines := []string{titleStyle.Render(fmt.Sprintf("  Runs (%d/%d)", len(m.filtered), len(m.runs)))}
	if len(m.filtered) == 0 {
		lines = append(lines, mutedStyle.Render("  no matching runs"))
		return padLines(lines, height)
	}
	start := m.offset
	end := min(len(m.filtered), start+height-1)
	for i := start; i < end; i++ {
		run := m.filtered[i]
		cursor := "  "
		style := lipgloss.NewStyle()
		if i == m.cursor {
			cursor = "▶ "
			style = selectedStyle
		}
		date := run.Data.GeneratedAt.Format("Jan02")
		label := fmt.Sprintf("%s%-13s %-12s %s", cursor, truncate(run.Data.Task.ID, 13), truncate(run.ProjectName(), 12), date)
		lines = append(lines, style.Render(truncate(label, width)))
	}
	return padLines(lines, height)
}

func (m model) renderRunDetail(width, height int) []string {
	all := m.renderRunDetailLines(width)
	maxScroll := len(all) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.detailScroll > maxScroll {
		m.detailScroll = maxScroll
	}
	start := min(m.detailScroll, len(all))
	end := min(len(all), start+height)
	return padLines(all[start:end], height)
}

func (m model) renderRunDetailLines(width int) []string {
	run := m.selectedRun()
	if run == nil {
		return []string{mutedStyle.Render("  Select a run")}
	}
	data := run.Data
	ai := "ai:false"
	if data.LLMUsed {
		ai = "ai:true"
	}
	lines := []string{
		"  " + titleStyle.Render(truncate(run.Title(), width-2)),
		"  " + mutedStyle.Render(fmt.Sprintf("%s  %s  %s", data.GeneratedAt.Format(time.RFC1123), data.Target.Kind, ai)),
		"  " + mutedStyle.Render(fmt.Sprintf("location:%s  project:%s", run.LocationName, run.ProjectName())),
		"  " + mutedStyle.Render(data.Target.Input),
		"  " + mutedStyle.Render(run.RunDir),
		"",
		"  " + accentStyle.Render("Summary"),
	}
	lines = appendWrapped(lines, data.Summary, width, "  ")
	lines = append(lines, "", "  "+accentStyle.Render("Findings"))
	if len(data.Findings) == 0 {
		lines = append(lines, "  "+mutedStyle.Render("none"))
	} else {
		for _, finding := range data.Findings {
			lines = append(lines, fmt.Sprintf("  - %s [%s] %s", truncate(finding.Title, width-18), finding.Severity, finding.ProofStatus))
		}
	}
	lines = append(lines, "", "  "+accentStyle.Render("Artifacts"))
	for _, artifact := range data.Artifacts {
		lines = append(lines, "  - "+artifact.Path+"  "+mutedStyle.Render(artifact.Command))
	}
	if len(run.Warnings) > 0 {
		lines = append(lines, "", "  "+errorStyle.Render("Warnings"))
		lines = append(lines, run.Warnings...)
	}
	return lines
}

func (m model) viewNewTarget() string {
	content := strings.Join([]string{
		titleStyle.Render("New Scry Run"),
		"Point scry at a project directory, single file, or website.",
		"",
		m.targetInput.View(),
		"",
		helpStyle.Render(renderKey(m.keys.confirm) + " continue  " + renderKey(m.keys.back) + " browser  " + renderKey(m.keys.quit) + " quit"),
	}, "\n")
	return "\n" + center(m.width, max(10, m.height-3), boxStyle.Render(content))
}

func (m model) viewNewReview() string {
	content := strings.Join([]string{
		titleStyle.Render("Review Run"),
		fmt.Sprintf("Target: %s", m.targetInput.Value()),
		fmt.Sprintf("Task:   %s (%s)", m.selected.Meta.Name, m.selected.Meta.ID),
		fmt.Sprintf("Source: %s", m.selected.Source),
		"",
		"Scry will collect target context, generate report artifacts, and call the configured LLM if SCRY_MODEL is set.",
		"",
		helpStyle.Render(renderKey(m.keys.reload) + "/" + renderKey(m.keys.confirm) + " run  " + renderKey(m.keys.back) + " back  " + renderKey(m.keys.quit) + " quit"),
	}, "\n")
	return "\n" + center(m.width, max(10, m.height-3), boxStyle.Render(content))
}

func (m model) viewDone() string {
	ai := "skipped"
	if m.result.LLMUsed {
		ai = "used configured LLM"
	} else if m.result.LLMSkippedReason != "" {
		ai = "skipped: " + m.result.LLMSkippedReason
	}
	content := strings.Join([]string{
		titleStyle.Render("Run Complete"),
		fmt.Sprintf("Report: %s", m.result.ReportPath),
		fmt.Sprintf("JSON:   %s", m.result.JSONPath),
		fmt.Sprintf("Tests:  %s", m.result.RunTestsPath),
		fmt.Sprintf("AI:     %s", ai),
		"",
		helpStyle.Render(renderKey(m.keys.openReport) + " report  " + renderKey(m.keys.openJSON) + " json  " + renderKey(m.keys.openTests) + " tests  " + renderKey(m.keys.openPrompt) + " prompt  " + renderKey(m.keys.runTests) + " run tests  " + renderKey(m.keys.openConfig) + " config  b browser  " + renderKey(m.keys.newRun) + " new  " + renderKey(m.keys.quit) + " quit"),
	}, "\n")
	return "\n" + center(m.width, max(10, m.height-3), boxStyle.Render(content))
}

func (m model) viewViewer() string {
	var b strings.Builder
	b.WriteString("  " + titleStyle.Render(m.viewerTitle) + "  " + mutedStyle.Render(m.viewerPath) + "\n")
	b.WriteString(m.viewer.View())
	b.WriteString("\n" + helpStyle.Render(renderKey(m.keys.back)+"/"+renderKey(m.keys.quit)+" back  "+renderKey(m.keys.up)+"/"+renderKey(m.keys.down)+"/"+renderKey(m.keys.pageUp)+"/"+renderKey(m.keys.pageDown)+" scroll"))
	return b.String()
}

func (m model) viewError() string {
	message := "unknown error"
	if m.err != nil {
		message = m.err.Error()
	}
	content := strings.Join([]string{
		titleStyle.Render("Run Failed"),
		errorStyle.Render(message),
		"",
		helpStyle.Render(renderKey(m.keys.back) + " back  " + renderKey(m.keys.quit) + " quit"),
	}, "\n")
	return "\n" + center(m.width, max(10, m.height-3), boxStyle.Render(content))
}

func (m model) statusLine() string {
	parts := []string{
		renderKey(m.keys.newRun) + " new",
		renderKey(m.keys.search) + " filter",
		renderKey(m.keys.reload) + " rescan",
		renderKey(m.keys.openReport) + " report",
		renderKey(m.keys.openJSON) + " json",
		renderKey(m.keys.openTests) + " tests",
		renderKey(m.keys.openPrompt) + " prompt",
		renderKey(m.keys.runTests) + " run-tests",
		renderKey(m.keys.editHarness) + " edit harness",
		renderKey(m.keys.openConfig) + " config",
		renderKey(m.keys.quit) + " quit",
	}
	line := helpStyle.Render(strings.Join(parts, "  "))
	if m.status != "" {
		line += "\n" + mutedStyle.Render("  "+m.status)
	}
	if len(m.warnings) > 0 {
		line += "\n" + errorStyle.Render(fmt.Sprintf("  %d scan warnings", len(m.warnings)))
	}
	return line
}

func (m *model) applyFilter() {
	m.filtered = runs.Filter(m.runs, m.filterInput.Value())
	if m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.offset > m.cursor {
		m.offset = m.cursor
	}
	m.ensureCursorVisible()
}

func (m *model) move(delta int) {
	if len(m.filtered) == 0 {
		return
	}
	m.cursor += delta
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.filtered) {
		m.cursor = len(m.filtered) - 1
	}
	m.detailScroll = 0
	m.ensureCursorVisible()
}

func (m *model) ensureCursorVisible() {
	height := max(1, m.contentHeight()-1)
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+height {
		m.offset = m.cursor - height + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m model) selectedRun() *runs.Run {
	if len(m.filtered) == 0 || m.cursor < 0 || m.cursor >= len(m.filtered) {
		return nil
	}
	return &m.filtered[m.cursor]
}

func (m model) contentHeight() int {
	height := m.height - 5
	if m.mode == modeSearch {
		height -= 2
	}
	return max(6, height)
}

func (m model) scanCmd() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		return scanMsg(runs.Scan(context.Background(), cfg))
	}
}

func runTaskCmd(target, taskID string) tea.Cmd {
	return func() tea.Msg {
		result, err := runner.Run(context.Background(), runner.Options{Target: target, TaskID: taskID})
		return runFinishedMsg{result: result, err: err}
	}
}

func loadFileCmd(path, title string) tea.Cmd {
	return func() tea.Msg {
		data, err := os.ReadFile(path)
		return viewerLoadedMsg{title: title, path: path, body: string(data), err: err}
	}
}

func runTestsCmd(run runs.Run) tea.Cmd {
	return runTestsPathCmd(run.RunDir, run.TestsPath)
}

func runTestsPathCmd(runDir, scriptPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "bash", scriptPath)
		cmd.Dir = runDir
		output, err := cmd.CombinedOutput()
		body := string(output)
		if err != nil {
			body += "\nerror: " + err.Error() + "\n"
		}
		return viewerLoadedMsg{title: "run-tests.sh", path: scriptPath, body: body, err: nil}
	}
}

func editTaskCmd(taskID, projectRoot, editor string) tea.Cmd {
	path, err := tasks.EnsureUserEditable(taskID, projectRoot)
	if err != nil {
		return func() tea.Msg { return editorClosedMsg{kind: "task", err: err} }
	}
	cmd, err := tasks.EditorCommandWithEditor(path, editor)
	if err != nil {
		return func() tea.Msg { return editorClosedMsg{kind: "task", err: err} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorClosedMsg{kind: "task", err: err}
	})
}

func editConfigCmd(cfg config.Config) tea.Cmd {
	path, err := config.ConfigPath()
	if err != nil {
		return func() tea.Msg { return editorClosedMsg{kind: "config", err: err} }
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			if writeErr := config.Write(path, cfg); writeErr != nil {
				return func() tea.Msg { return editorClosedMsg{kind: "config", err: writeErr} }
			}
		} else {
			return func() tea.Msg { return editorClosedMsg{kind: "config", err: err} }
		}
	}
	cmd, err := tasks.EditorCommandWithEditor(path, cfg.Apps.Editor)
	if err != nil {
		return func() tea.Msg { return editorClosedMsg{kind: "config", err: err} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorClosedMsg{kind: "config", err: err}
	})
}

func splitLocations(value string) []string {
	value = strings.ReplaceAll(value, "\n", ",")
	parts := strings.Split(value, ",")
	out := []string{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func center(width, height int, content string) string {
	if width <= 0 || height <= 0 {
		return content
	}
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content)
}

func appendWrapped(lines []string, text string, width int, prefix string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return append(lines, prefix+mutedStyle.Render("none"))
	}
	lineWidth := max(20, width-lipgloss.Width(prefix)-2)
	words := strings.Fields(text)
	current := ""
	for _, word := range words {
		if len(current)+1+len(word) > lineWidth {
			lines = append(lines, prefix+current)
			current = word
		} else if current == "" {
			current = word
		} else {
			current += " " + word
		}
	}
	if current != "" {
		lines = append(lines, prefix+current)
	}
	return lines
}

func padLines(lines []string, height int) []string {
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		return lines[:height]
	}
	return lines
}

func padRight(value string, width int) string {
	padding := width - lipgloss.Width(value)
	if padding <= 0 {
		return truncate(value, width)
	}
	return value + strings.Repeat(" ", padding)
}

func truncate(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	runes := []rune(value)
	if width <= 1 {
		return string(runes[:min(len(runes), width)])
	}
	for lipgloss.Width(string(runes))+1 > width && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func keyIs(key string, bindings ...string) bool {
	for _, binding := range bindings {
		if binding != "" && key == binding {
			return true
		}
	}
	return false
}

func renderKey(key string) string {
	if key == "" {
		return "<?>"
	}
	return key
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
