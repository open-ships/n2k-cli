package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sahilm/fuzzy"
)

// Both terminal presentations ask the same question before the wizard decides
// which question comes next. No renderer has to skip hidden fields.
type guide struct {
	app   *cli
	ctx   context.Context
	lines *bufio.Reader
}

type choice struct {
	value, label, detail string
}

func option(value, label string) choice { return choice{value: value, label: label} }

type question struct {
	command                  []string
	title, hint, help, value string
	options                  []choice // nil means a text field
	validate                 func(string) error
	complete                 func(string) []string
	menu                     bool
}

var (
	errBack   = errors.New("previous question")
	errCancel = errors.New("leave workflow")
	errQuit   = errors.New("exit n2k")
)

func (g *guide) ask(q question) (string, error) {
	if err := g.ctx.Err(); err != nil {
		return "", err
	}
	if g.lines != nil {
		return g.askLine(q)
	}
	program := tea.NewProgram(newPrompt(q), tea.WithContext(g.ctx), tea.WithInput(g.app.in), tea.WithOutput(g.app.errOut))
	final, err := program.Run()
	if err != nil {
		return "", err
	}
	model := final.(promptModel)
	return model.answer, model.err
}

func (q question) matches(query string) []choice {
	if query == "" {
		return q.options
	}
	labels := make([]string, len(q.options))
	for i, item := range q.options {
		labels[i] = item.label
		if q.menu {
			labels[i] += " " + item.value + " " + item.detail
		}
	}
	var matches []choice
	for _, match := range fuzzy.Find(query, labels) {
		matches = append(matches, q.options[match.Index])
	}
	return matches
}

func selectedIndex(options []choice, value string) int {
	for i, item := range options {
		if item.value == value {
			return i
		}
	}
	return 0
}

// Use one buffered reader for the session. Recreating it for each field loses
// any answers a screen reader or a pipe sent ahead of the current prompt.
func (g *guide) askLine(q question) (string, error) {
	out := g.app.errOut
	_, _ = fmt.Fprintln(out, "\n"+q.title)
	if q.hint != "" {
		_, _ = fmt.Fprintln(out, q.hint)
	}
	if len(q.command) > 0 {
		_, _ = fmt.Fprintln(out, singleLine(renderCommandPreview(q.command)))
	}
	options := q.options
	for {
		search := len(options) > 15
		switch {
		case search:
			_, _ = fmt.Fprint(out, "Enter a name or number to narrow the list: ")
		case len(options) > 0:
			for i, item := range options {
				label := item.label
				if item.detail != "" {
					label += " — " + item.detail
				}
				_, _ = fmt.Fprintf(out, "%d. %s\n", i+1, label)
			}
			_, _ = fmt.Fprintf(out, "Choose 1–%d [%d]: ", len(options), selectedIndex(options, q.value)+1)
		case q.value != "":
			_, _ = fmt.Fprintf(out, "Enter a value [%s]: ", q.value)
		default:
			_, _ = fmt.Fprint(out, "> ")
		}
		line, err := g.lines.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if err != nil && len(line) == 0 {
			return "", errQuit
		}
		line = strings.TrimSpace(line)
		switch line {
		case ":quit", "\x03":
			return "", errQuit
		case ":cancel", "\x1b":
			return "", errCancel
		case ":back", "\x1b[Z":
			if len(options) < len(q.options) {
				options = q.options
				continue
			}
			return "", errBack
		case "?":
			if q.menu {
				_, _ = fmt.Fprintln(out, "Choose 1, then 2 to try the built-in sample. Use :back, :cancel or :quit to navigate.")
			} else {
				_, _ = fmt.Fprintln(out, q.instructions())
			}
			continue
		}
		if q.menu && line == "q" {
			return "", errQuit
		}
		if search {
			options = q.matches(line)
			if len(options) == 1 {
				return options[0].value, nil
			}
			if len(options) == 0 || len(options) > 15 {
				_, _ = fmt.Fprintln(out, "Try a more specific name or number.")
				options = q.options
			}
			continue
		}
		if len(options) > 0 {
			if line == "" {
				return options[selectedIndex(options, q.value)].value, nil
			}
			if i, err := strconv.Atoi(line); err == nil && i > 0 && i <= len(options) {
				return options[i-1].value, nil
			}
			_, _ = fmt.Fprintln(out, "Enter a number from the list.")
			continue
		}
		switch line {
		case "":
			line = q.value
		case ":clear":
			line = ""
		}
		if q.validate != nil {
			if err := q.validate(line); err != nil {
				_, _ = fmt.Fprintln(out, err)
				continue
			}
		}
		return line, nil
	}
}

func (q question) instructions() string {
	if q.help != "" {
		return q.help
	}
	if q.hint != "" {
		return q.hint
	}
	return "Choose an option to continue. You can change settings before running."
}

type promptModel struct {
	q                            question
	input                        textinput.Model
	items                        []choice
	index, width, height, scroll int
	search, help, dark, done     bool
	answer, problem              string
	err                          error
}

func newPrompt(q question) promptModel {
	input := textinput.New()
	input.SetWidth(72)
	if q.options == nil {
		input.SetValue(q.value)
		input.Focus()
	} else {
		input.Prompt = "/ "
	}
	return promptModel{q: q, items: q.options, index: selectedIndex(q.options, q.value), input: input, width: 80, height: 24, dark: true}
}

func (m promptModel) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m promptModel) finish(value string, err error) (tea.Model, tea.Cmd) {
	m.answer, m.err, m.done = value, err, true
	return m, tea.Quit
}

func (m promptModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(1, v.Width), max(1, v.Height)
		m.input.SetWidth(max(1, m.width-8))
		m.scroll = 0
		return m, nil
	case tea.BackgroundColorMsg:
		m.dark = v.IsDark()
		m.input.SetStyles(textinput.DefaultStyles(m.dark))
		return m, nil
	case tea.KeyPressMsg:
		key := v.String()
		switch key {
		case "ctrl+c":
			return m.finish("", errCancel)
		case "esc":
			switch {
			case m.help:
				m.help, m.scroll = false, 0
			case m.search:
				m.search = false
				m.input.Reset()
				m.items, m.index = m.q.options, selectedIndex(m.q.options, m.q.value)
			default:
				return m.finish("", errCancel)
			}
			return m, nil
		case "shift+tab":
			if !m.q.menu {
				return m.finish("", errBack)
			}
		case "?", "f1":
			m.help, m.scroll = !m.help, 0
			return m, nil
		case "pgdown", "pgup":
			if maxScroll := m.maxScroll(); maxScroll > 0 {
				delta := max(1, m.height-8)
				if key == "pgup" {
					delta = -delta
				}
				m.scroll = min(maxScroll, max(0, m.scroll+delta))
				return m, nil
			}
		}
		if m.width < 30 || m.height < 10 {
			if key == "q" {
				return m.finish("", errQuit)
			}
			return m, nil
		}
		if m.help && key == "enter" {
			m.help, m.scroll = false, 0
			return m, nil
		}
		if m.q.options == nil {
			switch key {
			case "enter":
				value := m.input.Value()
				if m.q.validate != nil {
					if err := m.q.validate(value); err != nil {
						m.problem = err.Error()
						return m, nil
					}
				}
				return m.finish(value, nil)
			case "tab", "ctrl+e":
				if m.q.complete != nil {
					if matches := m.q.complete(m.input.Value()); len(matches) > 0 {
						m.input.SetValue(matches[0])
						m.input.CursorEnd()
						m.problem = ""
					}
					return m, nil
				}
			}
		} else {
			if !m.search {
				if m.q.menu && key == "q" {
					return m.finish("", errQuit)
				}
				if m.q.menu && len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(m.items) {
					return m.finish(m.items[key[0]-'1'].value, nil)
				}
				switch key {
				case "/":
					m.search = true
					return m, m.input.Focus()
				case "j", "right":
					key = "down"
				case "k", "left":
					key = "up"
				case "home", "g":
					m.index = 0
				case "end", "G":
					m.index = max(0, len(m.items)-1)
				}
			}
			if len(m.items) > 0 {
				switch key {
				case "enter":
					return m.finish(m.items[m.index].value, nil)
				case "up", "down", "pgup", "pgdown":
					delta := 1
					if key == "pgup" || key == "pgdown" {
						delta = max(1, m.height-9)
					}
					if key == "up" || key == "pgup" {
						delta = -delta
					}
					m.index = (m.index + delta%len(m.items) + len(m.items)) % len(m.items)
					return m, nil
				}
			}
		}
	}
	if m.q.options == nil || m.search {
		before := m.input.Value()
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if before != m.input.Value() {
			m.problem = ""
			if m.search {
				m.items, m.index = m.q.matches(m.input.Value()), 0
			}
		}
		return m, cmd
	}
	return m, nil
}
func accent(dark bool) lipgloss.Style {
	color := "#00735B"
	if dark {
		color = "#49D7B0"
	}
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(color))
}

func (m promptModel) footer() string {
	switch {
	case m.search:
		if m.width < 42 {
			return "↑↓ enter  esc clear"
		}
		return "↑↓ choose   enter select   esc clear"
	case m.q.menu:
		if m.width < 67 {
			return "↑↓ enter  / find  ?  q quit"
		}
		return "1–7 choose   ↑↓ move   enter open   / search   ? help   q quit"
	case m.width < 74:
		if m.q.options == nil && m.q.complete != nil {
			return "tab fill  enter next  ?"
		}
		if m.q.options != nil {
			return "enter  / search  ?  esc"
		}
		return "enter next  ?  esc cancel"
	case m.q.options == nil:
		if m.q.complete != nil {
			return "tab complete   enter next   shift+tab back   ? help   esc cancel"
		}
		return "enter next   shift+tab back   ? help   esc cancel"
	default:
		return "↑↓ choose   enter select   / search   shift+tab back   ?   esc cancel"
	}
}

func (m promptModel) body() ([]string, int) {
	text := m.q.hint
	if m.q.menu && m.height < 12 {
		text = ""
	}
	if m.help {
		text = m.q.instructions()
		if !m.q.menu {
			if m.q.options != nil {
				text += "\nPress / to search the list."
			} else {
				text += "\nCtrl+U clears the input."
			}
			text += "\nShift+Tab goes back. Esc cancels. Press ? to return."
		}
	}
	if m.problem != "" && !m.help {
		text = "! " + m.problem
	}
	var lines []string
	if text != "" {
		lines = strings.Split(ansi.Wrap(text, max(1, m.width-4), ""), "\n")
	}
	if len(m.q.command) > 0 && !m.help {
		lines = append(lines, "")
		lines = append(lines, previewLines(m.q.command, max(1, m.width-4))...)
	}
	// Keep the title, active control and footer visible even on small terminals.
	limit := m.height - 4 - max(1, min(4, len(m.items)))
	if m.search {
		limit--
	}
	return lines, max(1, limit)
}

func (m promptModel) maxScroll() int {
	lines, limit := m.body()
	return max(0, len(lines)-limit)
}

func (m promptModel) View() tea.View {
	if m.done {
		return tea.NewView("")
	}
	if m.width < 30 || m.height < 10 {
		return tea.NewView(lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render("Resize to 30×10.\nq to quit"))
	}
	width := m.width - 4
	style := accent(m.dark)
	title := m.q.title

	lines := []string{style.Render(ansi.Truncate(title, width, "…"))}
	body, limit := m.body()
	offset := min(m.scroll, max(0, len(body)-limit))
	lines = append(lines, body[offset:min(len(body), offset+limit)]...)
	if len(body) > limit {
		lines = append(lines, fmt.Sprintf("PgUp/PgDn  %d–%d of %d", offset+1, offset+limit, len(body)))
	}
	if m.q.options == nil || m.search {
		lines = append(lines, m.input.View())
	}
	if m.q.options != nil {
		if len(m.items) == 0 {
			lines = append(lines, "No matches. Esc clears.")
		} else {
			if m.height >= 19 {
				lines = append(lines, "")
			}
			visible := max(1, m.height-len(lines)-2)
			start := min(max(0, m.index-visible/2), max(0, len(m.items)-visible))
			for i := start; i < min(len(m.items), start+visible); i++ {
				item := m.items[i]
				label := item.label
				if m.q.menu {
					if item.value == "pgn" && width < 29 {
						label = "Look up a PGN"
					}
					label = fmt.Sprintf("%d  %s", selectedIndex(m.q.options, item.value)+1, label)
				}
				label = ansi.Truncate(singleLine(label), width-2, "…")
				if i == m.index {
					label = style.Render("> " + label)
				} else {
					label = "  " + label
				}
				lines = append(lines, label)
			}
			if detail := m.items[m.index].detail; detail != "" {
				remaining := m.height - len(lines) - 3
				if remaining > 0 {
					lines = append(lines, "")
					wrapped := strings.Split(ansi.Wrap(detail, width, ""), "\n")
					lines = append(lines, wrapped[:min(remaining, len(wrapped))]...)
				}
			}
		}
	}
	if len(lines) < m.height-2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer())
	for i, line := range lines {
		lines[i] = "  " + ansi.Truncate(line, m.width-3, "…")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = m.q.menu
	return v
}

// Wrap at argument boundaries so a copied preview remains a shell command.
func previewLines(args []string, width int) []string {
	line := "$ n2k"
	var lines []string
	for _, arg := range args {
		word := shellQuote(singleLine(arg))
		if ansi.StringWidth(line)+1+ansi.StringWidth(word) > width-2 {
			lines = append(lines, line+" \\")
			line = "  " + word
		} else {
			line += " " + word
		}
	}
	lines = append(lines, line)
	return strings.Split(ansi.Hardwrap(strings.Join(lines, "\n"), width, true), "\n")
}
