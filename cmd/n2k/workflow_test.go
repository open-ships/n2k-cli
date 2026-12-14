package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/require"
)

func runPrompts(t *testing.T, updater updaterService, answers ...string) (string, string) {
	t.Helper()
	var output, prompts bytes.Buffer
	input := strings.NewReader(strings.Join(append(answers, ":quit"), "\n") + "\n")
	app := newCLI(input, &output, &prompts)
	if updater != nil {
		app.updater = updater
	}
	require.NoError(t, app.ExecuteContext(t.Context(), []string{"tui", "--accessible"}))
	return output.String(), prompts.String()
}

func TestAccessibleFileRouteAndGuidedFilters(t *testing.T) {
	for _, test := range []struct{ name, mode, answer, expression, example string }{
		{"name", "2", "water depth", "pgn == 128267", "depth=2.7 m"},
		{"number", "2", "127257", "pgn == 127257", "pgn.Attitude"},
		{"device", "3", "3", "source == 3", "src=3"},
		{"advanced", "4", "pgn == 128267 && source == 3", "pgn == 128267 && source == 3", "pgn.WaterDepth"},
	} {
		t.Run(test.name, func(t *testing.T) {
			output, prompts := runPrompts(t, nil, "1", "1", "../../testdata/sample.log", test.mode, test.answer, "1")
			require.Contains(t, prompts, "--filter '"+test.expression+"'")
			require.Contains(t, output, test.example)
			require.NotContains(t, prompts, "\nSocketCAN interface\n")
			require.NotContains(t, prompts, "\nUSB adapter port\n")
			require.NotContains(t, prompts, "\nTCP gateway address\n")
			require.NotContains(t, prompts, "\nUDP listen address\n")
			require.NotContains(t, prompts, "\nGateway format\n")
			require.Contains(t, prompts, "What next?")
		})
	}
}

func TestAccessibleListSkipsLookupAndBackChangesSource(t *testing.T) {
	_, prompts := runPrompts(t, nil, "6", "2")
	require.Contains(t, prompts, "$ n2k pgn list --output text")
	require.NotContains(t, prompts, "Enter a name or number to narrow the list")
	output, prompts := runPrompts(t, nil, "1", "1", ":back", "2", "2", "water depth", "1")
	require.Contains(t, prompts, "$ n2k sniff --sample")
	require.Equal(t, 6, strings.Count(output, "pgn.WaterDepth"))
}

func TestGuidedStrictCheckAndInspect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trip log's capture.log")
	data, err := os.ReadFile("../../testdata/undecodable.log")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	output, prompts := runPrompts(t, nil, "4", "1", path, "2", "1", "1", "1")
	require.Contains(t, output, "1 decoded · 1 undecodable")
	require.Contains(t, prompts, "strict check failed")
	require.Contains(t, prompts, "Inspect undecodable messages")
	require.Contains(t, output, "n2k sniff --file "+shellQuote(path))
	require.NotContains(t, output, "<capture>")
	require.NotContains(t, prompts, "undecodableByPgn")
	require.Contains(t, output, "pgn.UnknownPGN {pgn=65792")
	require.Contains(t, output, "reason=\"")
	require.NotContains(t, output, "pgn.WaterDepth")
}

func TestWizardUpdatesRequireExplicitChoice(t *testing.T) {
	t.Setenv("N2K_AUTO_UPDATE", "1") // Only applies to scheduled startup checks.
	for _, answer := range []string{"", "1", ":cancel", "2"} {
		updater := &fakeUpdaterService{status: updateStatus{Found: true, Available: true, CurrentVersion: "1.0.0", LatestVersion: "1.2.0", Method: updateMethodGoInstall}}
		_, prompts := runPrompts(t, updater, "7", "1", answer)
		require.Contains(t, prompts, "n2k update --check")
		require.Contains(t, prompts, "Install via go")
		require.Contains(t, prompts, "1. Later")
		require.Equal(t, answer == "2", updater.installed)
	}
}

func TestDiscoveryConsentMatchesCommand(t *testing.T) {
	for _, source := range []string{"file", "sample", "udp", "tcp", "interface", "usb"} {
		t.Run(source, func(t *testing.T) {
			c := defaultWizardConfig("devices")
			c.source = source
			q := c.review()
			switch source {
			case "file", "sample":
				require.Contains(t, q.hint, "No network traffic")
				require.NotContains(t, q.command, "--wait")
				require.NotContains(t, c.advanced(), "claim")
			case "udp":
				require.Contains(t, q.hint, "Listen only")
				require.Contains(t, q.command, "--wait")
				require.NotContains(t, q.command, "--claim-timeout")
			default:
				require.Contains(t, q.hint, "sends requests")
				require.Contains(t, q.hint, "3s")
				require.Contains(t, q.command, "--claim-timeout")
				require.NotEqual(t, "run", q.options[selectedIndex(q.options, q.value)].value)
			}
		})
	}
}

func TestRecordingNextActionsAndSafeReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.log")
	_, prompts := runPrompts(t, nil, "2", "2", "1", path, "1", "1")
	require.Contains(t, prompts, "Saved capture: "+path)
	require.Contains(t, prompts, "Replay this capture")
	require.Contains(t, prompts, "Validate this capture")
	require.Contains(t, prompts, "n2k replay --file "+shellQuote(path))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotEmpty(t, before)
	_, prompts = runPrompts(t, nil, "2", "2", "2", path, "1", "")
	require.Contains(t, prompts, "Replace this recording?\n"+path)
	require.Contains(t, prompts, "1. Keep file")
	require.NotContains(t, prompts, "--overwrite")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	_, prompts = runPrompts(t, nil, "2", "2", "2", filepath.Join(dir, "data.jsonl"), "1")
	require.NotContains(t, prompts, "Replay this capture")
	require.NotContains(t, prompts, "Validate this capture")
}

func TestOfflineSampleValidationAndSourceConflicts(t *testing.T) {
	stdout, _, err := executeCommand(t.Context(), "validate", "--sample", "--strict", "--output", "text")
	require.NoError(t, err)
	require.Contains(t, stdout, "975 decoded · 0 undecodable")
	for _, args := range [][]string{
		{"replay", "capture.log", "--sample"},
		{"sniff", "--sample", "--tcp", "example.com:1000"},
		{"devices", "--sample", "--file", "other.log"},
	} {
		_, _, err = executeCommand(t.Context(), args...)
		require.ErrorContains(t, err, "--sample cannot be combined")
	}
}

func TestPromptSizesAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	c := defaultWizardConfig("record")
	c.file = strings.Repeat("long name ", 22)
	q := c.review()
	for _, size := range [][2]int{{30, 10}, {40, 12}, {68, 23}, {80, 24}, {120, 35}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			resize := tea.WindowSizeMsg{Width: size[0], Height: size[1]}
			menu, _ := newPrompt(menuQuestion()).Update(resize)
			require.Contains(t, menu.View().Content, "7  Check for updates")
			m, _ := newPrompt(q).Update(resize)
			for _, key := range []rune{tea.KeyDown, tea.KeyUp, tea.KeyPgDown, tea.KeyPgUp, '?'} {
				m = pressPrompt(m.(promptModel), key)
				view := m.View().Content
				require.LessOrEqual(t, lipgloss.Width(view), size[0])
				require.LessOrEqual(t, lipgloss.Height(view), size[1])
				require.Contains(t, view, "> ")
				require.Contains(t, view, "enter")
			}
		})
	}
}

func TestInventoryOffersObservedDevicesAsFilters(t *testing.T) {
	output, prompts := runPrompts(t, nil, "5", "2", "1", "1", ":back", "1", "1", "1")
	require.Contains(t, output, "9 source addresses")
	require.Equal(t, 2, strings.Count(prompts, "View messages from a device"))
	require.Equal(t, 1, strings.Count(output, "9 source addresses"))
	require.Contains(t, prompts, "3  Actisense")
	require.Contains(t, prompts, "--sample --output text --filter 'source == 3' --unknown")
	require.Contains(t, output, "src=3")
	require.NotContains(t, output, "src=11")
}
