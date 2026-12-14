//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
)

// Drive real keyboard input and terminal sizing. Waiting for each screen avoids
// fixed sleeps and detects missing controls even when the command itself works.
func TestTerminalWorkflows(t *testing.T) {
	if mode := os.Getenv("N2K_TEST_TERMINAL"); mode != "" {
		app := newCLI(os.Stdin, os.Stdout, os.Stderr)
		require.NoError(t, app.runInteractive(t.Context(), mode == "accessible"))
		return
	}
	const down = "\x1b[B"
	for _, mode := range []string{"color", "compact", "monochrome", "accessible", "stop"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTerminalWorkflows$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "N2K_TEST_TERMINAL="+mode, "TERM=xterm-256color", "CI=1", "N2K_NO_UPDATE_CHECK=1", "N2K_ACCESSIBLE=0", "NO_COLOR=")
			if mode == "monochrome" {
				cmd.Env = append(cmd.Env, "NO_COLOR=1")
			}
			size := &pty.Winsize{Rows: 24, Cols: 80}
			if mode == "compact" {
				size = &pty.Winsize{Rows: 10, Cols: 30}
			}
			f, err := pty.StartWithSize(cmd, size)
			require.NoError(t, err)
			defer func() {
				_ = f.Close()
				if cmd.ProcessState == nil {
					cancel()
					_ = cmd.Wait()
				}
			}()
			var pending bytes.Buffer
			step := func(keys, want string) {
				t.Helper()
				if keys != "" {
					_, err := io.WriteString(f, keys)
					require.NoError(t, err)
				}
				for {
					if i := bytes.Index(pending.Bytes(), []byte(want)); i >= 0 {
						pending.Next(i + len(want))
						return
					}
					var b [4096]byte
					n, err := f.Read(b[:])
					pending.Write(b[:n])
					require.NoErrorf(t, err, "waiting for %q after %q, saw %q", want, keys, pending.String())
				}
			}
			if mode == "accessible" {
				step("", "Choose 1–7")
				step("6\r", "List known PGNs")
				step("2\r", "n2k pgn list --output text")
				step(":cancel\r", "Choose 1–7")
				step(":quit\r", "")
			} else {
				step("", "7  Check for updates")
				switch mode {
				case "compact":
					step("7", "Check GitHub")
					step("\x1b", "7  Check for updates")
				case "monochrome":
					path := filepath.Join(dir, "old.log")
					require.NoError(t, os.WriteFile(path, []byte("keep"), 0o600))
					step("2", "Choose a traffic source")
					step(down+"\r", "Recording format")
					step("\r", "Save recording to")
					step("\x15old.log\r", "Review settings")
					step("\r", "> Keep file")
					step(down, "> Replace existing file")
					step("\x1b[A\r", "Save recording to")
					got, err := os.ReadFile(path)
					require.NoError(t, err)
					require.Equal(t, "keep", string(got))
					step("\x1b", "7  Check for updates")
				case "stop":
					step("2", "Choose a traffic source")
					step(down+"\r", "Recording format")
					step("\r", "Save recording to")
					step("\x15partial.log\r", "Review settings")
					step(down+down+"\r", "Playback speed")
					step(down+"\r", "--timing")
					step("\r", "observations saved")
					step("\x03", "Stopped:")
					step("", "Saved capture: partial.log")
					step("", "Replay this capture")
					out, _, err := executeCommand(t.Context(), "replay", filepath.Join(dir, "partial.log"), "--timing=false")
					require.NoError(t, err)
					require.NotEmpty(t, out)
					step("\r", "7  Check for updates")
				case "color":
					step("?", "No hardware is needed")
					step("1", "Choose a traffic source")
					step(down+"\r", "Which messages")
					step(down+"\r", "Find a message")
					step("/water depth", "> 128267  Water Depth")
					step("\r", "Review settings")
					step("\r", "depth=2.7 m")
					step("f189\r", "\"189\"")
					step("q", "What next?")
					step("\r", "7  Check for updates")
				}
				step("q", "")
			}
			require.NoError(t, cmd.Wait())
		})
	}
}
