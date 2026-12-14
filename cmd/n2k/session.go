package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/term"
)

func (app *cli) runInteractive(ctx context.Context, accessible bool) error {
	g := &guide{app: app, ctx: ctx}
	if accessible || envTruthy("N2K_ACCESSIBLE") {
		g.lines = bufio.NewReader(app.in)
		_, _ = fmt.Fprintln(app.errOut, "Enter accepts the default in brackets. Type ? for help, :back to go back, :cancel for the menu or :quit to exit.")
	}
	updated, err := g.checkUpdate(true)
	if updated {
		return err
	}
	for ctx.Err() == nil {
		if err == errQuit {
			return nil
		}
		if err != nil && err != errCancel && err != errBack {
			return err
		}
		var command string
		command, err = g.ask(menuQuestion())
		if err == errCancel || err == errQuit {
			return nil
		}
		if err != nil {
			continue
		}
		err = g.workflow(defaultWizardConfig(command))
	}
	return nil
}

func (g *guide) workflow(c *wizardConfig) error {
	start := ""
	for {
		if err := g.configure(c, start); err != nil {
			return err
		}
		if c.command == "update" {
			installed, err := g.checkUpdate(false)
			if err == nil && installed {
				return errQuit
			}
			return err
		}
		progress, runErr := g.execute(c)
		if g.ctx.Err() != nil {
			return nil
		}
		action, err := g.nextAction(c, progress, runErr)
		if err == errBack {
			start = "review"
			continue
		}
		if err != nil {
			return err
		}
		start = "review"
		switch action {
		case "menu":
			return nil
		case "quit":
			return errQuit
		case "edit":
			start = ""
		case "fix":
			start = c.source
			if errors.Is(runErr, errDestination) {
				start = "path"
			}
		case "filter":
			start = "filter"
		case "clear":
			c.filterBy = "all"
			c.unknown = true
		case "new":
			c.suggestPath()
			start = "path"
		case "replay", "validate":
			path := c.outputPath
			c = defaultWizardConfig(action)
			c.file = path
		case "inspect", "view", "device":
			c.command = "sniff"
			c.output, c.unknown, c.timing = "text", true, false
		}
	}
}

// Choosing a device or affected PGN is part of the result screen. Back should
// return to those results without repeating a scan or sending a new request.
func (g *guide) nextAction(c *wizardConfig, p *executionProgress, runErr error) (string, error) {
	for {
		action, err := g.ask(nextQuestion(c, p, runErr))
		if err != nil {
			return "", err
		}
		switch action {
		case "view":
			c.filterBy = "all"
		case "device":
			q := question{title: "Choose a source address", hint: "View messages from one of the addresses just observed."}
			for _, device := range p.devices {
				name, model := device.identity()
				label := fmt.Sprintf("%d  %s", device.Address, name)
				if device.ProductInfo != nil && device.ProductInfo.ModelId != "" {
					label += " · " + model
				}
				q.options = append(q.options, option(strconv.Itoa(int(device.Address)), label))
			}
			address, err := g.ask(q)
			if err == errBack {
				continue
			}
			if err != nil {
				return "", err
			}
			c.filterBy, c.address = "address", address
		case "inspect":
			q := question{title: "Which PGN would you like to inspect?"}
			for _, n := range p.validation.affectedPGNs() {
				q.options = append(q.options, option(strconv.FormatUint(uint64(n), 10), fmt.Sprintf("PGN %d  ·  %d undecodable", n, p.validation.UndecodableByPGN[n])))
			}
			number := q.options[0].value
			if len(q.options) > 1 {
				number, err = g.ask(q)
				if err == errBack {
					continue
				}
				if err != nil {
					return "", err
				}
			}
			c.filterBy, c.filter = "expression", "pgn == "+number
		}
		return action, nil
	}
}

func nextQuestion(c *wizardConfig, p *executionProgress, runErr error) question {
	q := question{title: "What next?", value: "menu"}
	add := func(value, label string) { q.options = append(q.options, option(value, label)) }
	switch {
	case runErr != nil && !errors.Is(runErr, errStrict):
		q.title = "Could not finish this run"
		q.hint = singleLine(runErr.Error()) + "\nYour settings are preserved."
		q.value = "fix"
		switch {
		case errors.Is(runErr, errDestination):
			add("fix", "Choose a different output file")
		case c.command == "pgn":
			q.value = "edit"
		default:
			switch c.source {
			case "usb":
				q.title = "USB adapter error"
				q.hint = fmt.Sprintf("Check that the USB adapter at %s is connected and accessible.\n%s", singleLine(c.usb), q.hint)
				add("fix", "Choose another port")
			case "interface":
				q.hint = "Check that " + singleLine(c.iface) + " is a working CAN interface on Linux.\n" + q.hint
				add("fix", "Change CAN interface")
			case "file":
				add("fix", "Choose another capture")
			case "tcp", "udp":
				q.hint = c.sourceLabel() + " · check the address, port and gateway format.\n" + q.hint
				add("fix", "Check the gateway address")
			default:
				q.value = "edit"
			}
		}
		add("retry", "Retry with these settings")
	case c.command == "record":
		if p.count.Load() > 0 && c.outputPath != "-" && c.recordFormat == "candump" {
			add("replay", "Replay this capture")
			add("validate", "Validate this capture")
		}
		add("new", "Record another capture")
	case c.command == "validate":
		if p.validation != nil && p.validation.Undecodable > 0 {
			add("inspect", "Inspect undecodable messages")
			q.value = "inspect"
			if !c.offline() {
				q.hint = "Inspecting a live source starts a new listening session."
			}
		}
		add("view", "View all messages")
	case c.command == "devices":
		if len(p.devices) > 0 {
			add("device", "View messages from a device")
		}
		add("retry", "Run again")
	case c.command == "sniff" || c.command == "replay":
		if p.count.Load() == 0 {
			q.value = "filter"
			add("clear", "Show all messages, including undecodable ones")
		}
		add("filter", "Change message filter")
		add("retry", "Run again")
	default:
		add("retry", "Run again")
	}
	add("edit", "Edit settings")
	add("menu", "Main menu")
	add("quit", "Quit")
	return q
}

type progressKey struct{}
type executionProgress struct {
	elapsed    time.Duration
	stopped    bool
	count      atomic.Int64
	validation *validationSummary
	devices    []deviceRecord
}

func countProgress(ctx context.Context) {
	if progress, ok := ctx.Value(progressKey{}).(*executionProgress); ok {
		progress.count.Add(1)
	}
}

func reportInventory(ctx context.Context, devices []deviceRecord) {
	if progress, ok := ctx.Value(progressKey{}).(*executionProgress); ok {
		progress.devices = devices
		progress.count.Store(int64(len(devices)))
	}
}

func (g *guide) execute(c *wizardConfig) (*executionProgress, error) {
	app := g.app
	out := app.errOut
	args := c.args()
	p := &executionProgress{}
	_, _ = fmt.Fprintf(out, "\n%s\n", singleLine(renderCommandPreview(args)))
	if c.command == "pgn" {
		return p, app.ExecuteContext(g.ctx, args)
	}
	ctx, stop := signal.NotifyContext(g.ctx, os.Interrupt)
	defer stop()
	ctx = context.WithValue(ctx, progressKey{}, p)
	started := time.Now()
	var err error
	stream := c.command == "sniff" || c.command == "replay"
	if stdout, ok := app.out.(*os.File); stream && g.lines == nil && ok && term.IsTerminal(stdout.Fd()) && app.canUseTUI() {
		err = g.viewTraffic(ctx, c, p)
	} else {
		_, _ = fmt.Fprintln(out, "Opening source. Ctrl+C stops this run.")
		if c.command == "record" {
			_, _ = fmt.Fprintln(out, "Stopping saves the data captured so far.")
		}
		finished := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(finished)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					count := p.count.Load()
					state := fmt.Sprintf("%d %s", count, c.progressUnit())
					if count == 0 {
						state = "Waiting for matching traffic"
					}
					if c.command == "devices" {
						state = "Looking for devices"
					}
					_, _ = fmt.Fprintf(out, "  %s · %s elapsed\n", state, time.Since(started).Round(time.Second))
				}
			}
		}()
		err = app.ExecuteContext(ctx, args)
		close(done)
		<-finished
		p.elapsed = time.Since(started)
	}
	count := p.count.Load()
	switch {
	case errors.Is(err, errStrict):
		_, _ = fmt.Fprintln(out, err)
	case err != nil:
		if c.command == "record" && c.overwrite {
			_, _ = fmt.Fprintln(out, "The previous recording was not replaced.")
		}
	case count == 0:
		if c.command == "record" {
			_, _ = fmt.Fprintln(out, "No observations received. No recording was saved.")
		}
		if stream {
			_, _ = fmt.Fprintln(out, "No matching traffic was observed. Check the source or clear the filter.")
		}
	default:
		state := "Finished"
		if ctx.Err() != nil || p.stopped {
			state = "Stopped"
		}
		_, _ = fmt.Fprintf(out, "%s: %d %s in %s.\n", state, count, c.progressUnit(), p.elapsed.Round(time.Millisecond))
		if c.command == "record" {
			if c.outputPath == "-" {
				_, _ = fmt.Fprintln(out, "Capture written to stdout.")
			} else {
				_, _ = fmt.Fprintln(out, "Saved capture:", singleLine(expandPath(c.outputPath)))
			}
		}
	}
	return p, err
}

func (config *wizardConfig) progressUnit() string {
	switch config.command {
	case "record":
		return "observations saved"
	case "devices":
		return "source addresses"
	default:
		return "messages"
	}
}
