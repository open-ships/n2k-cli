package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"

	"github.com/open-ships/n2k/pgn"
)

func menuQuestion() question {
	return question{
		menu: true, title: "n2k   NMEA 2000",
		hint: "What would you like to do?",
		help: "New here? Choose View messages, then Try the sample capture.\nSearch for water depth by name or PGN 128267. No hardware is needed.\nUse / to search commands. Esc clears a search. Press ? to close help.",
		options: []choice{
			{"sniff", "View messages", "Read live traffic or quickly inspect a saved capture. Try the sample without hardware."},
			{"record", "Record traffic", "Save a replayable capture or export detailed observations to JSON Lines."},
			{"replay", "Replay a capture", "Play a file at the original speed or decode it as fast as possible."},
			{"validate", "Check decoding", "Count decoded messages and find the ones n2k could not decode."},
			{"devices", "Find devices", "Identify devices in a capture or on a network. Active discovery sends requests."},
			{"pgn", "Look up a message (PGN)", "Find a message by name or Parameter Group Number (PGN) and inspect its fields and units."},
			{"update", "Check for updates", "Check for a newer version of n2k. You decide whether to install it."},
		},
	}
}

// Recompute the route after each answer, including when going back and
// changing a source. Only the current field is built or validated.
func (c *wizardConfig) steps() []string {
	switch c.command {
	case "update":
		return nil
	case "pgn":
		if c.pgnAction == "list" {
			return []string{"action"}
		}
		return []string{"action", "pgn"}
	}
	keys := []string{"source"}
	if c.source != "sample" {
		keys = append(keys, c.source)
	}
	if c.source == "tcp" || c.source == "udp" {
		keys = append(keys, "format")
	}
	if c.command == "replay" {
		keys = append(keys, "timing")
	}
	switch c.command {
	case "sniff", "replay":
		keys = append(keys, "filter")
		switch c.filterBy {
		case "message", "address", "expression":
			keys = append(keys, c.filterBy)
		}
	case "record":
		keys = append(keys, "recordFormat", "path")
	case "validate":
		keys = append(keys, "strict")
	}
	return keys
}

func (c *wizardConfig) advanced() []string {
	var keys []string
	if c.command != "record" && c.command != "update" {
		keys = append(keys, "output")
	}
	if c.command == "sniff" || c.command == "replay" {
		keys = append(keys, "unknown")
	}
	if c.offline() && c.command != "replay" && c.command != "update" && c.command != "pgn" {
		keys = append(keys, "timing")
	}
	if c.command == "devices" && !c.offline() {
		keys = append(keys, "wait")
		if c.activeDiscovery() {
			keys = append(keys, "claim")
		}
	}
	return keys
}

var messageChoices = sync.OnceValue(func() []choice {
	var items []choice
	for _, number := range sortedPGNNumbers() {
		infos := pgn.PgnInfoLookup[number]
		label := fmt.Sprintf("%d  %s", number, infos[0].Description)
		if len(infos) > 1 {
			label += fmt.Sprintf(" (+%d variants)", len(infos)-1)
		}
		items = append(items, option(strconv.FormatUint(uint64(number), 10), label))
	}
	return items
})

func completion(name string) func(string) []string {
	return func(prefix string) []string {
		return completionValues(completeFlagValue(flagSpec{name: name}, prefix))
	}
}

func (c *wizardConfig) field(key string) (question, func(string)) {
	pick := func(title, hint string, target *string, options ...choice) (question, func(string)) {
		return question{title: title, hint: hint, value: *target, options: options}, func(v string) { *target = v }
	}
	input := func(title, hint string, target *string, check func(string) error, complete func(string) []string) (question, func(string)) {
		return question{title: title, hint: hint, value: *target, validate: check, complete: complete}, func(v string) { *target = v }
	}
	toggle := func(title, hint string, target *bool, yes, no string) (question, func(string)) {
		return question{title: title, hint: hint, value: strconv.FormatBool(*target), options: []choice{option("false", no), option("true", yes)}}, func(v string) { *target = v == "true" }
	}
	switch key {
	case "source":
		options := []choice{
			option("file", "Open a capture file"),
			option("sample", "Try the sample capture"),
		}
		if c.command == "replay" {
			return pick("Choose a capture", "The built-in sample includes water depth and heading.", &c.source, options...)
		}
		options = append(options, option("interface", "SocketCAN · Linux CAN interface"), option("usb", "USB-CAN · serial adapter"), option("tcp", "TCP · network gateway"), option("udp", "UDP · listen for broadcasts"))
		hint := "Use a file or the built-in sample to work offline."
		if c.command == "devices" {
			hint = "Files and UDP are passive. SocketCAN, USB and TCP send discovery requests."
		}
		if c.command == "record" {
			hint = "Choose a live connection to record traffic or a file to copy or convert."
		}
		return pick("Choose a traffic source", hint, &c.source, options...)
	case "file":
		return input("Capture path", "Enter a path to a candump file (.log or gzip).", &c.file, existingPath, pathSuggestions)
	case "interface":
		return input("SocketCAN interface", "Enter the Linux interface name, e.g. can0.", &c.iface, required("interface"), completion("interface"))
	case "usb":
		return input("USB adapter port", "Enter a serial port, e.g. /dev/ttyUSB0 or COM3.", &c.usb, required("serial port"), completion("usb"))
	case "tcp":
		return input("TCP gateway address", "Enter host and port, e.g. 192.168.4.1:1457.", &c.tcp, addressValidator("TCP"), completion("tcp"))
	case "udp":
		return input("UDP listen address", "Use :1457 to listen on all interfaces, or specify a local address and port.", &c.udp, addressValidator("UDP"), completion("udp"))
	case "format":
		return pick("Gateway format", "Choose the format configured on your gateway.", &c.format, option("raw", "Yacht Devices RAW ASCII"), option("actisense", "Actisense binary"))
	case "timing":
		return toggle("Playback speed", "Use the original timing to reproduce a trip, or read quickly to inspect a file.", &c.timing, "Original speed", "As fast as possible")
	case "filter":
		return pick("Which messages?", "Choose by measurement or device, or use an advanced filter.", &c.filterBy,
			option("all", "All messages"), option("message", "Choose a message by name or PGN"), option("address", "Choose a source device"), option("expression", "Advanced filter (CEL)"))
	case "message", "pgn":
		target := &c.pgnNumber
		if key == "message" {
			target = &c.filterPGN
		}
		return pick("Find a message", "Search by name or PGN (message number), e.g. water depth or 128267.", target, messageChoices()...)
	case "address":
		return input("Source device address", "Enter the number shown under Address in Find devices (0–253).", &c.address, func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 253 || strconv.Itoa(n) != v {
				return errors.New("enter a source address from 0 to 253")
			}
			return nil
		}, nil)
	case "expression":
		return input("Advanced filter (CEL)", "Example: pgn == 127250 shows heading. Leave blank for all messages.", &c.filter, func(v string) error {
			if err := validateFilter(v); err != nil {
				return errors.New("use == for equality, e.g. pgn == 127250 or source == 3")
			}
			return nil
		}, completion("filter"))
	case "unknown":
		return toggle("Undecodable messages", "Show messages n2k cannot decode? These include the original bytes and message number.", &c.unknown, "Include undecodable messages", "Decoded messages only")
	case "strict":
		return toggle("Undecodable messages", "Should the check fail if any messages cannot be decoded? Both choices show a summary.", &c.strict, "Fail the check (strict)", "Report issues only")
	case "recordFormat":
		q, set := pick("Recording format", "Choose candump to replay the file in n2k.", &c.recordFormat, option("candump", "Replayable capture (candump)"), option("jsonl", "JSON Lines export (cannot replay)"))
		return q, func(v string) {
			refresh := v != c.recordFormat && c.outputPath == c.suggestedPath
			set(v)
			if refresh {
				c.suggestPath()
			}
		}
	case "path":
		return input("Save recording to", "Enter accepts this filename. Use - for standard output.", &c.outputPath, c.checkDestination, pathSuggestions)
	case "wait", "claim":
		if key == "claim" {
			return input("Time to join the network", "How long to wait for an address claim, e.g. 2s.", &c.claimTimeout, durationValidator("address claiming"), completion("claim-timeout"))
		}
		return input("Discovery duration", "How long to listen for devices, e.g. 5s.", &c.wait, durationValidator("discovery"), completion("wait"))
	case "action":
		return pick("Look up a message (PGN)", "A Parameter Group Number identifies a message type.", &c.pgnAction, option("describe", "Find by name or number"), option("list", "List known PGNs"))
	case "output":
		return pick("Result format", "Use readable text for inspection or JSON for scripts.", &c.output, option("text", "Readable text"), option("json", "JSON"))
	default:
		panic("unrecognized wizard field: " + key)
	}
}

func (c *wizardConfig) checkDestination(path string) error {
	if err := required("output path")(path); err != nil {
		return err
	}
	if path == "-" {
		return nil
	}
	if c.source == "file" {
		if err := checkRecordPaths(c.file, path); err != nil {
			return err
		}
	}
	info, err := os.Lstat(expandPath(path))
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("choose a regular file or a new filename")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var fieldHelp = map[string]string{
	"source":       "Choose the built-in sample to explore without hardware. For an existing log, choose Open a capture file. For live traffic, use the connection supported by your adapter or gateway.",
	"file":         "Open plain or gzip-compressed candump -L or -l text. JSON Lines exports cannot be replayed. A path may be relative to the current directory or start with ~/.",
	"filter":       "Choose a message by name if you know the measurement, such as water depth. To isolate a device use its source address from Find devices. Advanced filters combine conditions.",
	"message":      "A PGN is a Parameter Group Number. It identifies the message type. Try water depth (128267) or vessel heading (127250).",
	"pgn":          "Type a measurement name or a Parameter Group Number to find its fields, units and ranges. Several message variants may share a number.",
	"expression":   "Use == for equality. Combine tests with && (and) or || (or). For example, pgn == 128267 && source == 3 selects water depth from address 3.",
	"path":         "Choose a new filename to keep earlier recordings. Existing recordings require a separate Replace choice. Ctrl+C stops the run and saves data already captured.",
	"recordFormat": "Candump saves CAN frames for replay. JSON Lines also includes adapter, timing and network information for analysis.",
	"strict":       "An undecodable message can be valid traffic that n2k does not recognize. Use strict mode when every message must decode for the check to pass.",
	"claim":        "Active discovery claims an address before asking devices to identify themselves. The discovery duration begins after the address claim.",
	"format":       "Use RAW ASCII for text frames from a Yacht Devices gateway. Choose Actisense for a binary stream. Check the gateway settings if no messages appear.",
}

func (g *guide) edit(c *wizardConfig, key string) error {
	q, set := c.field(key)
	q.help = fieldHelp[key]
	if key == "source" && c.command == "replay" {
		q.help = "Choose the sample or open a saved candump capture. Replay can reproduce the original timing without sending any network traffic."
	}
	var detected []completionItem
	switch key {
	case "usb":
		detected = completeUSBDevices("")
	case "interface":
		detected = detectedCANInterfaces()
	}
	for {
		if len(detected) > 0 {
			picker := question{title: q.title, hint: "Choose a detected port or enter one manually.", value: q.value}
			for _, d := range detected {
				picker.options = append(picker.options, option(d.value, d.value))
			}
			picker.options = append(picker.options, option("manual", "Enter manually"))
			v, err := g.ask(picker)
			if err != nil {
				return err
			}
			if v != "manual" {
				set(v)
				return nil
			}
		}
		v, err := g.ask(q)
		if err == errBack && len(detected) > 0 {
			continue
		}
		if err != nil {
			return err
		}
		set(v)
		return nil
	}
}

// A retry always comes through review and needs its own overwrite decision.
func (g *guide) configure(c *wizardConfig, start string) error {
	c.overwrite = false
	index := max(0, slices.Index(c.steps(), start))
	if start == "review" {
		index = len(c.steps())
	}
	advanced := false
	for {
		keys := c.steps()
		if advanced {
			keys = c.advanced()
		}
		if index < len(keys) {
			err := g.edit(c, keys[index])
			switch {
			case err == errBack && index > 0:
				index--
			case err == errBack && advanced:
				advanced = false
				index = len(c.steps())
			case err != nil:
				return err
			default:
				index++
			}
			continue
		}
		index = len(keys)
		action, err := g.ask(c.review())
		if err == errBack && index > 0 {
			index--
			continue
		}
		if err != nil {
			return err
		}
		advanced = false
		switch action {
		case "menu":
			return errCancel
		case "advanced":
			advanced = true
			index = 0
		case "edit":
			index = 0
		case "run":
			if c.command != "record" || c.outputPath == "-" {
				return nil
			}
			if err := c.checkDestination(c.outputPath); err != nil {
				_, _ = fmt.Fprintln(g.app.errOut, err)
				index = slices.Index(c.steps(), "path")
				continue
			}
			_, err := os.Lstat(expandPath(c.outputPath))
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			answer, err := g.ask(question{title: "Replace this recording?", hint: singleLine(expandPath(c.outputPath)) + "\nReplacing this file will erase its current contents after a successful recording.",
				options: []choice{option("keep", "Keep file and choose a new name"), option("replace", "Replace existing file")}})
			if err == errBack {
				index = len(c.steps())
				continue
			}
			if err != nil {
				return err
			}
			if answer == "replace" {
				c.overwrite = true
				return nil
			}
			c.suggestPath()
			index = slices.Index(c.steps(), "path")
		}
	}
}
