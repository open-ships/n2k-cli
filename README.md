# [NMEA 2000](https://www.nmea.org/nmea-2000.html) for Humans and Agents

[![CI](https://github.com/open-ships/n2k-cli/actions/workflows/test.yaml/badge.svg)](https://github.com/open-ships/n2k-cli/actions/workflows/test.yaml)
[![Release](https://img.shields.io/github/v/release/open-ships/n2k-cli)](https://github.com/open-ships/n2k-cli/releases)


Decode, record, replay, validate, filter, and discover devices - with guided terminal workflows and scriptable commands.

Powered by the [`open-ships/n2k`](https://github.com/open-ships/n2k) Go library.

## Installation

Run this command in a shell on macOS or Linux, or in Git Bash on Windows.
On Windows the installer uses `unzip` if available, then falls back to the
built-in `tar.exe`.

```bash
curl -fsSL https://raw.githubusercontent.com/open-ships/n2k-cli/main/install.sh | sh
```


### Homebrew

On macOS or Linux:

```bash
brew install --cask open-ships/tap/n2k
n2k version
```

Homebrew upgrades are also available directly:

```bash
brew upgrade --cask open-ships/tap/n2k
```

## Try it without hardware

Run `n2k` to open the menu. Press **1**, select **Try the sample capture**,
then **Choose a message by name or PGN**. Press `/`, type `water depth`, and
press Enter to select it. Review the settings and choose **View messages**.
The sample includes six water depth readings of 2.7 m.

```text
  n2k   NMEA 2000
  What would you like to do?

  > 1  View messages
    2  Record traffic
    3  Replay a capture
    4  Check decoding
    5  Find devices
    6  Look up a message (PGN)
    7  Check for updates

  Read live traffic or quickly inspect a saved capture. Try the sample without
  hardware.

  1–7 choose   ↑↓ move   enter open   / search   ? help   q quit
```

You can also use the built-in sample directly from the shell.

```bash
n2k sniff --sample --output text --filter 'pgn == 128267'
n2k devices --sample --output text
n2k validate --sample --output text
n2k pgn heading --output text
```

![The n2k CLI decoding a sailing-vessel capture into typed JSON lines with PGNs and exact wire values](.github/demo.svg)

### One tool for the whole debugging loop

| Use Case | Why use `n2k cli` |
|------|---------------------|
| Inspect traffic now | Decode SocketCAN, USB-CAN, TCP, UDP, candump, and gzip captures. |
| Reproduce a problem | Record owned observations, replay with original or disabled timing. |
| Reduce the firehose | Filter messages using [Common Expression Language](https://cel.dev/) and select typed, text, JSON, or unknown-PGN output. |
| Find devices | Actively discover a writable network or passively inventory a saved capture. |
| Measure decoder coverage | Validate a source, count undecodable PGNs, and fail CI in strict mode. |
| Understand a PGN | Autocomplete every known PGN and inspect fields, units, ranges, and confidence. |


## Interactive controls

Use the arrow keys and Enter to choose. The `>` marker works without color.
Press `?` for help, `/` to search a list, Tab to complete an input, and
Shift+Tab to go back. Esc clears a search before leaving a workflow.
Use Page Up and Page Down to read a long preview on a small terminal.

The review shows the source, the effect of running the command, and the
equivalent shell command. **Advanced settings** includes options such as
JSON output, undecodable messages, playback speed and discovery timeouts.

### Viewing traffic

| Key | Action |
| --- | --- |
| Space | Pause or resume file playback. On live sources, freeze or resume the display while collection continues. |
| ↑ / ↓, Page Up / Page Down | Move through messages. Home and End jump to either end. |
| Enter | Inspect the full selected message. Esc returns to the list. |
| `/`, then Enter | Find text. Use `n` and `N` for the next and previous matches. |
| `f`, then Enter | Show rows containing the given text. Esc clears a search or filter. |
| `q` or Ctrl+C | Leave the viewer and choose what to do next. |

The viewer keeps the latest 2,048 messages. Choose **Record traffic** to keep
a full capture. Ctrl+C stops recording and saves the observations received so
far. You can replay or validate a saved candump file directly from the results.

### Accessible prompts

Use `n2k tui --accessible` or set `N2K_ACCESSIBLE=1` for numbered prompts and
line-by-line output. Enter accepts the value in brackets. Type `?` for help,
`:back` to return to a field, `:cancel` for the menu, or `:quit` to exit.
Use `:clear` to empty an optional input. The same source-specific questions
and confirmations apply in both modes.

### Scriptable commands

The same workflows retain deterministic stdout and exit behavior:

```bash
# Yacht Devices WiFi gateway (RAW server mode) -- decoded JSON in one command
n2k sniff --tcp 192.168.4.1:1457

# Concrete Go PGN types with scaled physical values and SI units
n2k sniff --file capture.log --output text

# SocketCAN (Linux), USB-CAN serial, UDP, or capture replay
n2k sniff -i can0
n2k sniff -u /dev/ttyUSB0
n2k sniff --udp :1457
n2k sniff --file capture.log            # add --timing to replay at real speed
n2k sniff --file capture.log.gz         # gzip captures are expanded automatically

# CEL filtering, unknown PGNs, jq-friendly output
n2k sniff -i can0 -f 'pgn == 127250' --unknown | jq .

# Record, replay, validate, discover, and inspect schema support
n2k record -i can0 --out capture.log
# Existing files are protected; replace only when intended:
n2k record -i can0 --out capture.log --overwrite
n2k record --tcp 192.168.4.1:1457 --out observations.jsonl --output-format jsonl
n2k replay --timing=false capture.log
n2k validate --file capture.log --strict
n2k devices --tcp 192.168.4.1:1457 --wait 5s
n2k devices --file capture.log.gz
n2k devices list --file capture.log.gz  # "list" is an optional, readable alias
n2k pgn 127250
n2k pgn 127250 --output text
n2k pgn heading --output text
n2k pgn list | jq 'select(.complete == true)'
```

| Command | Functionality |
|---------|---------------|
| `n2k` / `n2k tui` | Open the searchable command palette and guided workflow forms. |
| `n2k sniff` | Decode live or recorded traffic into typed JSON lines or concrete PGN text with physical values. |
| `n2k record` | Capture replayable candump or owned observation JSON lines. |
| `n2k replay` | Replay and decode a candump capture, optionally preserving its original timing. |
| `n2k validate` | Count typed and undecodable messages by PGN and optionally fail in strict mode. |
| `n2k devices` | Actively discover a writable bus or passively inventory devices observed in a capture/UDP stream. |
| `n2k pgn` | Query or list typed PGN metadata, fields, ranges, and confidence. |
| `n2k update` | Check for a release and update through Homebrew, Go, or a verified release binary. |
| `n2k uninstall` | Remove n2k and its update-check cache from the machine. |

Run `n2k help <command>` for organized flags, defaults, allowed values, and
examples. The purpose-built parser enforces canonical `--long-flags`, supports
`--flag=value`, validates choices before starting I/O, and suggests the nearest
command or flag after a typo.

`devices` accepts the same source vocabulary as the other inspection commands.
SocketCAN, USB, and TCP sources perform active discovery; files are scanned to
completion; UDP is observed for `--wait`. In the TUI, **View messages from a device**
lets you select an observed source address and inspect its traffic. Both `n2k devices --file …` and the
more conversational `n2k devices list --file …` are valid. Capture files may
be plain candump text or gzip-compressed.

### Updates

Check for and install the latest release:

```bash
n2k update
```

Useful controls:

```bash
n2k update --check             # report only; do not install
n2k update --force             # reinstall the latest release
n2k update --method homebrew   # override: homebrew, go, or binary
```

**Check for updates** reports the release and installation method before
offering to install. The default choice is **Later**. The interactive menu also
checks at startup at most once every 24 hours. Set `N2K_AUTO_UPDATE=1` to install
without the confirmation prompt, or `N2K_NO_UPDATE_CHECK=1` to disable the
automatic check. Scriptable commands never perform implicit network requests or
updates.

### Uninstall

Remove n2k and its update-check cache:

```bash
n2k uninstall
```

### Shell completion

Enable completion for the current shell with one of:

```bash
source <(n2k completion bash)                              # Bash
source <(n2k completion zsh)                               # Zsh
n2k completion fish | source                              # Fish
n2k completion powershell | Out-String | Invoke-Expression # PowerShell
```

Completion is dynamic rather than a static command list. It understands:

- Commands and unused flags, with descriptions.
- Source and output paths, including directory traversal.
- Stream, message, and capture formats.
- SocketCAN interface names, common gateway addresses, and Go durations.
- CEL filter examples.
- Every known PGN number with its description.

### Output

`sniff` and `replay` default to JSON lines containing typed structs and their
exact wire values. The demo projects the metadata envelope down to its PGN for
readability. Set `--output text` for the concrete `pgn.<Type>`, source address,
scaled physical values, SI units, and labels for common marine enumerations
(with numeric fallbacks for other lookups).

`record` writes replayable candump by default. Existing destinations require
`--overwrite` or a separate confirmation in the TUI. The input and output must
be different files, including through symlinks and hard links. Replacement data
is staged beside the original. A successful, nonempty recording replaces the
original once writing finishes, including when you stop with Ctrl+C. An empty
or failed run leaves the original intact. JSONL is a detailed export and
cannot currently be replayed by n2k.
Empty files and unsupported capture formats produce actionable errors.

`devices`, `validate`, and `pgn` accept `--output text` for readable tables and
summaries. The guided workflows default to readable output; scriptable commands
keep JSON as their default. Validation JSON includes `undecodableByPgn`, and its
text summary shows coverage and an inspection command for each affected PGN.
After **Check decoding**, **Inspect undecodable messages** reopens the same
capture with the selected PGN filter. A live source starts a new listening session.

In JSON-lines mode, `record` retains each
owned source observation, including adapter and network identity, source and
receipt timestamps, gateway-relative time, direction, and frame bytes. The Go
library's observation stream additionally exposes assembled messages and
decode errors.

## Development

Go 1.26.12 or newer and `just` are required.

```bash
just setup # first checkout only
just test
just lint
just secure
```

Releases follow semantic versioning. [`VERSION`](VERSION) declares the release
baseline, and fully green release automation publishes the tag and prebuilt
binaries. GoReleaser builds remain project-owned, while the exact-version-tagged
shared Open Ships release policy publishes checksums, an SBOM, toolchain
evidence, and separate build-provenance and SBOM attestations for the platform
archives.

## License

MIT — see [LICENSE](LICENSE).
