package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type wizardConfig struct {
	command                      string
	source                       string
	file                         string
	iface                        string
	usb                          string
	tcp                          string
	udp                          string
	format                       string
	timing                       bool
	filter                       string
	unknown                      bool
	output                       string
	outputPath                   string
	overwrite                    bool
	recordFormat                 string
	strict                       bool
	wait                         string
	claimTimeout                 string
	pgnAction                    string
	pgnNumber                    string
	filterBy, filterPGN, address string
	suggestedPath                string
}

func defaultWizardConfig(command string) *wizardConfig {
	config := &wizardConfig{
		command:      command,
		source:       "file",
		format:       "raw",
		output:       "text",
		filterPGN:    "128267",
		timing:       command == "replay",
		recordFormat: "candump",
		wait:         "3s",
		claimTimeout: "2s",
		pgnAction:    "describe",
		pgnNumber:    "127250",
	}
	if command == "record" {
		config.suggestPath()
	}
	return config
}

func (config *wizardConfig) args() []string {
	args := []string{config.command}
	switch config.command {
	case "sniff", "record", "validate", "devices", "replay":
		args = append(args, config.trafficSource().args()...)
		if config.command == "replay" {
			args = append(args, "--timing="+strconv.FormatBool(config.timing))
		} else if config.offline() && config.timing {
			args = append(args, "--timing")
		}
	case "update":
		return append(args, "--check")
	case "pgn":
		if config.pgnAction == "list" {
			return append(args, "list", "--output", config.output)
		}
		return append(args, config.pgnNumber, "--output", config.output)
	}

	switch config.command {
	case "sniff", "replay":
		args = append(args, "--output", config.output)
		if filter := config.expression(); filter != "" {
			args = append(args, "--filter", filter)
		}
		if config.unknown {
			args = append(args, "--unknown")
		}
	case "record":
		args = append(args, "--out", config.outputPath, "--output-format", config.recordFormat)
		if config.overwrite {
			args = append(args, "--overwrite")
		}
	case "validate":
		args = append(args, "--output", config.output)
		if config.strict {
			args = append(args, "--strict")
		}
	case "devices":
		args = append(args, "--output", config.output)
		if !config.offline() {
			args = append(args, "--wait", config.wait)
		}
		if config.activeDiscovery() {
			args = append(args, "--claim-timeout", config.claimTimeout)
		}
	}
	return args
}

func (c *wizardConfig) trafficSource() trafficSource {
	s := trafficSource{kind: c.source, format: c.format}
	switch c.source {
	case "file":
		s.value = c.file
	case "interface":
		s.value = c.iface
	case "usb":
		s.value = c.usb
	case "tcp":
		s.value = c.tcp
	case "udp":
		s.value = c.udp
	}
	return s
}

func pathSuggestions(prefix string) []string { return completionValues(completeFiles(prefix)) }
func completionValues(items []completionItem) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item.value)
	}
	return values
}

func existingPath(value string) error {
	if err := required("capture path")(value); err != nil {
		return err
	}
	info, err := os.Stat(expandPath(value))
	if err != nil {
		return fmt.Errorf("cannot read %q. Check the path and permissions", value)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("choose a regular capture file instead of %q", value)
	}
	return nil
}

func required(label string) func(string) error {
	return func(value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", label)
		}
		return nil
	}
}

func durationValidator(label string) func(string) error {
	return func(value string) error {
		duration, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("enter a time such as 3s or 1500ms for %s", label)
		}
		if duration <= 0 {
			return fmt.Errorf("%s must be greater than zero", label)
		}
		return nil
	}
}

func renderCommandPreview(args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "n2k")
	for _, arg := range args {
		parts = append(parts, shellQuote(arg))
	}
	return "$ " + strings.Join(parts, " ")
}

func shellQuote(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\n'\"\\$`;&|<>()*?[]{}!#") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func envTruthy(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (c *wizardConfig) offline() bool { return c.trafficSource().offline() }

func (c *wizardConfig) activeDiscovery() bool {
	return c.command == "devices" && c.trafficSource().activeDiscovery()
}

func (c *wizardConfig) expression() string {
	switch c.filterBy {
	case "all":
		return ""
	case "message":
		return "pgn == " + c.filterPGN
	case "address":
		return "source == " + c.address
	default:
		return strings.TrimSpace(c.filter)
	}
}

func (c *wizardConfig) sourceLabel() string {
	switch c.source {
	case "file":
		return "Capture " + singleLine(c.file)
	case "sample":
		return "Built-in sample"
	case "interface":
		return "SocketCAN " + singleLine(c.iface)
	case "usb":
		return "USB adapter " + singleLine(c.usb)
	case "tcp":
		return "TCP gateway " + singleLine(c.tcp)
	default:
		return "UDP listener " + singleLine(c.udp)
	}
}

func (c *wizardConfig) suggestPath() {
	ext := ".log"
	if c.recordFormat == "jsonl" {
		ext = ".jsonl"
	}
	base := time.Now().Format("capture-20060102-150405")
	for i := 0; ; i++ {
		path := base + ext
		if i > 0 {
			path = fmt.Sprintf("%s-%d%s", base, i, ext)
		}
		if _, err := os.Lstat(path); err != nil && path != c.outputPath {
			c.outputPath, c.suggestedPath = path, path
			return
		}
	}
}

func (c *wizardConfig) review() question {
	var lines []string
	if c.command != "pgn" && c.command != "update" {
		lines = append(lines, c.sourceLabel())
		if c.offline() {
			speed := "as fast as possible"
			if c.timing {
				speed = "at the original speed"
			}
			lines = append(lines, "Read "+speed+". No network traffic will be sent.")
		}
	}
	var action string
	switch c.command {
	case "sniff", "replay":
		action = "View messages"
		if c.command == "replay" {
			action = "Start replay"
		}
		if !c.offline() {
			lines = append(lines, "Listen until you press Ctrl+C.")
		}
		filter := c.expression()
		switch {
		case c.filterBy == "message":
			choices := messageChoices()
			filter = choices[selectedIndex(choices, c.filterPGN)].label
		case c.filterBy == "address":
			filter = "Source address " + c.address
		case filter == "":
			filter = "All messages"
		}
		if !c.unknown {
			filter += " · decoded only"
		} else {
			filter += " · include undecodable messages"
		}
		lines = append(lines, filter)
	case "record":
		action = "Start recording"
		destination := expandPath(c.outputPath)
		if destination == "-" {
			lines = append(lines, "Write to standard output.")
		} else {
			if full, err := filepath.Abs(destination); err == nil {
				destination = full
			}
			label := "New file  "
			if _, err := os.Lstat(destination); err == nil {
				label = "Existing file (confirmation required)  "
			}
			lines = append(lines, label+singleLine(destination))
		}
		if c.recordFormat == "jsonl" {
			lines = append(lines, "JSON Lines export · cannot be replayed")
		} else {
			lines = append(lines, "Replayable candump text")
		}
		if !c.offline() {
			lines = append(lines, "Ctrl+C stops and saves the recording.")
		}
	case "validate":
		action = "Check decoding"
		if c.strict {
			lines = append(lines, "Fail the check if any messages cannot be decoded.")
		}
		if !c.offline() {
			lines = append(lines, "Listen until Ctrl+C, then show the results.")
		}
	case "devices":
		action = "Find devices"
		if c.activeDiscovery() {
			action = "Start active discovery"
			lines = append(lines, "This joins the network and sends requests for device identities.",
				"Allow "+c.claimTimeout+" to claim an address, then listen for "+c.wait+".")
		} else if !c.offline() {
			lines = append(lines, "Listen only for "+c.wait+". Nothing will be sent.")
		}
	case "pgn":
		action = "Look up message"
		if c.pgnAction == "list" {
			action = "List known PGNs"
		} else {
			lines = append(lines, "Show fields, units and ranges for PGN "+c.pgnNumber+".")
		}
	case "update":
		action = "Check for updates"
		lines = append(lines, "Check GitHub for a newer version. Installing requires a separate choice.")
	}
	if c.command != "record" && c.command != "update" {
		if c.output == "json" {
			lines = append(lines, "Output  JSON")
		} else {
			lines = append(lines, "Output  Readable text")
		}
	}

	q := question{
		title:   "Review settings",
		command: c.args(),
		help:    "Review the settings before starting. The command shown can also be used in your shell.",
		hint:    strings.Join(lines, "\n"),
		options: []choice{option("run", action)},
	}
	if len(c.steps()) > 0 {
		q.options = append(q.options, option("edit", "Edit settings"))
	}
	if len(c.advanced()) > 0 {
		q.options = append(q.options, option("advanced", "Advanced settings"))
	}
	q.options = append(q.options, option("menu", "Main menu"))
	if c.activeDiscovery() {
		q.title = "Send discovery requests?"
		q.value = "edit"
	}
	return q
}
