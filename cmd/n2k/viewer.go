package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Keep a bounded history. Pausing a file stops consumption. Pausing a live
// display freezes its snapshot while the reader continues draining the bus.
const historySize = 2048

type trafficLog struct {
	ctx     context.Context
	offline bool
	mu      sync.Mutex
	resume  chan struct{}
	rows    [historySize]string
	total   int
}

func (log *trafficLog) Write(data []byte) (int, error) {
	line := singleLine(strings.TrimSuffix(string(data), "\n"))
	log.mu.Lock()
	for log.resume != nil {
		wait := log.resume
		log.mu.Unlock()
		select {
		case <-wait:
		case <-log.ctx.Done():
			return 0, log.ctx.Err()
		}
		log.mu.Lock()
	}
	log.rows[log.total%historySize] = line
	log.total++
	log.mu.Unlock()
	return len(data), nil
}

func (log *trafficLog) pause(paused bool) {
	if !log.offline {
		return
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	if paused && log.resume == nil {
		log.resume = make(chan struct{})
	}
	if !paused && log.resume != nil {
		close(log.resume)
		log.resume = nil
	}
}

func (log *trafficLog) snapshot(last int) ([]string, int) {
	log.mu.Lock()
	defer log.mu.Unlock()
	if log.total == last {
		return nil, last
	}
	rows := make([]string, min(historySize, log.total))
	for i := range rows {
		rows[i] = log.rows[(log.total-len(rows)+i)%historySize]
	}
	return rows, log.total
}

func (g *guide) viewTraffic(ctx context.Context, c *wizardConfig, p *executionProgress) error {
	runCtx, cancel := context.WithCancel(ctx)
	log := &trafficLog{ctx: runCtx, offline: c.offline()}
	done := make(chan struct{})
	var runErr error
	worker := *g.app
	worker.out = log
	go func() {
		defer close(done)
		started := time.Now()
		runErr = worker.ExecuteContext(runCtx, c.args())
		p.elapsed = time.Since(started)
	}()
	viewer := newViewer(log, done)
	viewer.source = c.sourceLabel()
	program := tea.NewProgram(viewer, tea.WithContext(ctx), tea.WithInput(g.app.in), tea.WithOutput(g.app.errOut))
	_, err := program.Run()
	select {
	case <-done:
	default:
		p.stopped = true
	}
	cancel()
	<-done
	if err != nil && ctx.Err() == nil {
		return err
	}
	return runErr
}

type refreshTraffic struct{}

func nextFrame() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return refreshTraffic{} })
}

type trafficViewer struct {
	source                                string
	log                                   *trafficLog
	done                                  <-chan struct{}
	rows                                  []string
	visible                               []int
	total, index, width, height           int
	paused, finished, help, details, dark bool
	filter, search, editing               string
	input                                 textinput.Model
	detail                                viewport.Model
}

func newViewer(log *trafficLog, done <-chan struct{}) trafficViewer {
	detail := viewport.New(viewport.WithWidth(76), viewport.WithHeight(19))
	detail.SoftWrap = true
	return trafficViewer{log: log, done: done, width: 80, height: 24, input: textinput.New(), detail: detail, dark: true}
}

func (m trafficViewer) Init() tea.Cmd { return tea.Batch(tea.RequestBackgroundColor, nextFrame()) }

func (m *trafficViewer) refresh() {
	if m.paused && !m.finished {
		return
	}
	rows, total := m.log.snapshot(m.total)
	if rows == nil {
		return
	}
	m.rows, m.total = rows, total
	m.applyFilter()
	if !m.finished {
		m.index = max(0, len(m.visible)-1)
	}
}

func (m *trafficViewer) applyFilter() {
	m.visible = nil
	m.index = 0
	filter := strings.ToLower(m.filter)
	for i, row := range m.rows {
		if filter == "" || strings.Contains(strings.ToLower(row), filter) {
			m.visible = append(m.visible, i)
		}
	}
}

func (m *trafficViewer) find(delta int) bool {
	query := strings.ToLower(m.search)
	for i := 1; i <= len(m.visible); i++ {
		next := (m.index + delta*i + len(m.visible)) % len(m.visible)
		if strings.Contains(strings.ToLower(m.rows[m.visible[next]]), query) {
			m.index = next
			return true
		}
	}
	return false
}

func (m *trafficViewer) setPaused(pause bool) {
	if m.finished {
		return
	}
	m.log.pause(pause)
	m.paused = pause
	if !pause {
		m.refresh()
		m.index = max(0, len(m.visible)-1)
	}
}

func (m trafficViewer) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, v.Width), max(1, v.Height)
		m.detail.SetWidth(max(1, m.width-4))
		m.detail.SetHeight(max(1, m.height-4))
		m.input.SetWidth(max(1, m.width-14))
		return m, nil
	case tea.BackgroundColorMsg:
		m.dark = v.IsDark()
		m.input.SetStyles(textinput.DefaultStyles(m.dark))
		return m, nil
	case refreshTraffic:
		select {
		case <-m.done:
			// A fast file can finish between the last refresh and a pause.
			// Keep its last batch available, even after the ticker stops.
			position := 0
			if m.paused {
				position = m.index
			}
			m.finished = true
			m.paused = false
			m.refresh()
			m.index = max(0, min(position, len(m.visible)-1))
			if m.total == 0 {
				return m, tea.Quit
			}
			return m, nil
		default:
			m.refresh()
			return m, nextFrame()
		}
	case tea.KeyPressMsg:
		key := v.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.editing != "" {
			switch key {
			case "esc":
				m.editing = ""
			case "enter":
				if m.editing == "Filter" {
					m.filter = m.input.Value()
					m.search = ""
					m.applyFilter()
				} else {
					m.search = m.input.Value()
					if m.search != "" {
						m.find(1)
					}
				}
				m.editing = ""
			default:
				var cmd tea.Cmd
				m.input, cmd = m.input.Update(msg)
				return m, cmd
			}
			return m, nil
		}
		if m.help {
			m.help = false
			return m, nil
		}
		if m.details {
			if key == "esc" || key == "enter" || key == "q" {
				m.details = false
				return m, nil
			}
			m.detail, _ = m.detail.Update(msg)
			return m, nil
		}
		switch key {
		case "esc":
			switch {
			case m.search != "":
				m.search = ""
			case m.filter != "":
				m.filter = ""
				m.applyFilter()
			default:
				return m, tea.Quit
			}
		case "q":
			return m, tea.Quit
		case "?":
			m.help = true
		case "space", " ":
			m.setPaused(!m.paused)
		case "enter":
			if len(m.visible) > 0 {
				m.setPaused(true)
				m.details = true
				m.detail.SetContent(m.rows[m.visible[m.index]])
				m.detail.GotoTop()
			}
		case "/", "f":
			if key == "/" {
				m.setPaused(true)
			}
			m.editing = "Search"
			m.input.SetValue(m.search)
			if key == "f" {
				m.editing = "Filter"
				m.input.SetValue(m.filter)
			}
			m.input.Prompt = m.editing + "  "
			m.input.CursorEnd()
			return m, m.input.Focus()
		case "n", "N":
			if m.search != "" {
				m.setPaused(true)
				if key == "n" {
					m.find(1)
				} else {
					m.find(-1)
				}
			}
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end", "g", "G":
			m.setPaused(true)
			switch key {
			case "up", "k":
				m.index--
			case "down", "j":
				m.index++
			case "pgup":
				m.index -= max(1, m.height-4)
			case "pgdown":
				m.index += max(1, m.height-4)
			case "home", "g":
				m.index = 0
			case "end", "G":
				m.index = len(m.visible) - 1
			}
			m.index = max(0, min(m.index, len(m.visible)-1))
		}
	}
	if m.editing != "" {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m trafficViewer) View() tea.View {
	w, h := m.width-4, m.height-4
	if w < 26 || h < 6 {
		v := tea.NewView(ansi.Truncate("Resize to 30×10.", m.width, "…") + "\n" + ansi.Truncate("q stops this run.", m.width, "…"))
		v.AltScreen = true
		return v
	}
	style := accent(m.dark)
	state := "Following"
	if m.paused {
		state = "Paused"
	}
	if m.finished {
		state = "Finished"
	}
	header := fmt.Sprintf("%s · %d messages", state, m.total)
	if m.total > historySize {
		header += fmt.Sprintf(" · last %d shown", historySize)
	}
	if m.source != "" && m.width >= 55 {
		header += " · " + m.source
	}
	status := "↑↓ scroll   enter details   / search   f filter   ? help   q close"
	if !m.finished {
		status = "space pause/resume   ↑↓ scroll   / search   f filter   ? help   q stop"
	}
	if m.width < 74 {
		status = "↑↓  / find  f filter  ?  q"
	}
	info := ""
	if m.filter != "" {
		info = fmt.Sprintf("Filter %q  ·  %d shown  ·  esc clear", m.filter, len(m.visible))
	}
	if m.search != "" {
		info = fmt.Sprintf("Find %q  ·  n/N next/previous  ·  esc clear", m.search)
		if len(m.visible) == 0 || !strings.Contains(strings.ToLower(m.rows[m.visible[m.index]]), strings.ToLower(m.search)) {
			probe := m
			if probe.find(1) {
				info = "Press n to jump to the next match or Esc to clear."
			} else {
				info = "No matches. Esc clears the search."
			}
		}
	}
	var rows []string
	switch {
	case m.help:
		rows = []string{"Space   pause / resume", "↑↓      move by message", "PgUp/Dn move by page", "Enter   inspect a message", "/       find, n/N next/prev", "f       filter shown rows", "Esc     clear or exit", "q       stop and return"}
		status = "Any key returns"
	case m.details:
		rows = strings.Split(m.detail.View(), "\n")
		status = "↑↓ scroll   esc back"
	case len(m.visible) == 0:
		if m.filter != "" {
			rows = []string{"No matches. Esc clears."}
		} else {
			rows = []string{"Waiting for messages…"}
		}
	default:
		start := min(max(0, m.index-h/2), max(0, len(m.visible)-h))
		for i := start; i < min(start+h, len(m.visible)); i++ {
			line := ansi.Truncate(m.rows[m.visible[i]], w-2, "…")
			if i == m.index {
				line = style.Render("> " + line)
			} else {
				line = "  " + line
			}
			rows = append(rows, line)
		}
	}
	if m.editing != "" {
		info = m.input.View()
		status = "enter apply   esc cancel"
	}
	lines := []string{style.Render(ansi.Truncate(header, w, "…"))}
	lines = append(lines, rows[:min(h, len(rows))]...)
	for len(lines) < h+1 {
		lines = append(lines, "")
	}
	lines = append(lines, info, status)
	for i, line := range lines {
		lines[i] = "  " + ansi.Truncate(line, m.width-3, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}
