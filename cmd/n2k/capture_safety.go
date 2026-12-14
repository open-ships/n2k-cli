package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/open-ships/n2k"
	"github.com/open-ships/n2k-cli/testdata"
)

// Materialize the embedded example for the same file reader used by real captures.
func sampleCapture() (string, error) {
	file, err := os.CreateTemp("", "n2k-sample-*.log")
	if err != nil {
		return "", fmt.Errorf("opening built-in sample: %w", err)
	}
	_, err = file.WriteString(testdata.Sample)
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("preparing built-in sample: %w", err)
	}
	return file.Name(), nil
}

func expandPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

// Probe using the library's parser so accepted candump syntax stays consistent
// with replay. Stop at the first observation; never pace the probe by timestamps.
func validateCapture(ctx context.Context, path, displayPath string) error {
	file, err := os.Open(path) // #nosec G304 -- operator-selected capture.
	if err != nil {
		return fmt.Errorf("opening capture %q: %w", displayPath, err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("capture %q must be a regular candump file", displayPath)
	}
	if info.Size() == 0 {
		return fmt.Errorf("capture %q is empty; record some traffic before inspecting it", displayPath)
	}
	prefix := make([]byte, 4096)
	n, err := file.Read(prefix)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	prefix = bytes.TrimSpace(prefix[:n])
	probeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	for observation, err := range n2k.Observe(probeCtx, n2k.File(path)) {
		if err != nil {
			return fmt.Errorf("reading capture %q: %w", displayPath, err)
		}
		if observation.Frame != nil {
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if bytes.HasPrefix(prefix, []byte("{")) || bytes.HasPrefix(prefix, []byte("[")) {
		return fmt.Errorf("capture %q contains JSON; replay requires candump text (record with --output-format candump)", displayPath)
	}
	return fmt.Errorf("capture %q contains no readable CAN frames; use candump -L/-l text or a gzip capture", displayPath)
}

func checkRecordPaths(inputPath, outputPath string) error {
	if inputPath == "" || outputPath == "" || outputPath == "-" {
		return nil
	}
	input, err := os.Stat(expandPath(inputPath))
	if err != nil {
		return fmt.Errorf("opening capture %q: %w", inputPath, err)
	}
	output, err := os.Stat(expandPath(outputPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("checking output %q: %w", outputPath, err)
	}
	if os.SameFile(input, output) {
		return errors.New("input and output refer to the same capture; choose a different output path")
	}
	return nil
}

// Fresh recordings are exclusive and readable while recording. A replacement
// stays separate until a nonempty run (including a deliberate stop) flushes
// and closes cleanly. A failed source must never erase the previous recording.
func outputWriter(inputPath, path string, stdout io.Writer, overwrite bool) (io.Writer, func(wrote, success bool) error, error) {
	if path == "" || path == "-" {
		return stdout, func(bool, bool) error { return nil }, nil
	}
	path = expandPath(path)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600) // #nosec G304 -- exclusive creation of the operator's capture.
	if err == nil {
		return file, func(wrote, _ bool) error {
			info, _ := file.Stat()
			closeErr := file.Close()
			if !wrote && info != nil {
				if current, err := os.Lstat(path); err == nil && os.SameFile(info, current) && current.Size() == 0 {
					closeErr = errors.Join(closeErr, os.Remove(path))
				}
			}
			return closeErr
		}, nil
	}
	if !errors.Is(err, os.ErrExist) {
		return nil, nil, fmt.Errorf("opening output: %w", err)
	}
	if !overwrite {
		return nil, nil, fmt.Errorf("output %q already exists; choose a new path or use --overwrite to replace it", path)
	}
	if err := checkRecordPaths(inputPath, path); err != nil {
		return nil, nil, err
	}
	original, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !original.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("output %q must be a regular file, not a link or device", path)
	}
	staged, err := os.CreateTemp(filepath.Dir(path), ".n2k-record-*")
	if err != nil {
		return nil, nil, fmt.Errorf("preparing replacement for %q: %w", path, err)
	}
	return staged, func(wrote, success bool) error {
		defer func() { _ = os.Remove(staged.Name()) }()
		if err := staged.Close(); err != nil {
			return fmt.Errorf("closing recording: %w", err)
		}
		if !wrote || !success {
			return nil
		}
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(original, current) || current.Size() != original.Size() || !current.ModTime().Equal(original.ModTime()) {
			return fmt.Errorf("output %q changed while recording, leaving it untouched", path)
		}
		if err := checkRecordPaths(inputPath, path); err != nil {
			return err
		}
		if err := os.Rename(staged.Name(), path); err != nil {
			return fmt.Errorf("replacing output %q: %w", path, err)
		}
		return nil
	}, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextReader) Read(data []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(data)
}
