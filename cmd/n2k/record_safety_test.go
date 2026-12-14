package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/open-ships/n2k"
	"github.com/stretchr/testify/require"
)

func TestFailedLiveSourceKeepsRecording(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "previous.log")
	const old = "previous recording\n"
	require.NoError(t, os.WriteFile(path, []byte(old), 0o600))
	_, _, err := executeCommand(t.Context(), "record", "--usb", filepath.Join(dir, "missing-serial-device"), "--out", path, "--overwrite")
	require.Error(t, err)
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, old, string(got))
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
}

func TestRecordingPublishesOnlyCompleteWrites(t *testing.T) {
	for _, test := range []struct {
		name                    string
		wrote, success, changed bool
		want                    string
	}{
		{"successful", true, true, false, "new"},
		{"empty", false, true, false, "old"},
		{"failure after data", true, false, false, "old"},
		{"changed during recording", true, true, true, "changed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "capture.log")
			require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
			w, finish, err := outputWriter("", path, io.Discard, true)
			require.NoError(t, err)
			if test.wrote {
				_, err = io.WriteString(w, "new")
				require.NoError(t, err)
			}
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, "old", string(before))
			if test.changed {
				require.NoError(t, os.WriteFile(path, []byte("changed"), 0o600))
			}
			err = finish(test.wrote, test.success)
			if test.changed {
				require.ErrorContains(t, err, "changed")
			} else {
				require.NoError(t, err)
			}
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, test.want, string(after))
			files, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Len(t, files, 1)
		})
	}
}

func TestRecordingStoppedAfterDataReplacesAndReplays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "previous.log")
	require.NoError(t, os.WriteFile(path, []byte("previous capture"), 0o600))
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	source := n2k.File("../../testdata/sample.log", n2k.OriginalTiming())
	require.NoError(t, runRecord(ctx, io.Discard, source, "../../testdata/sample.log", path, "candump", true))
	stdout, _, err := executeCommand(t.Context(), "replay", path, "--timing=false", "--unknown")
	require.NoError(t, err)
	require.NotEmpty(t, stdout)
}

func TestNoDataDoesNotLeaveAnEmptyNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.log")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, runRecord(ctx, io.Discard, n2k.File("../../testdata/sample.log"), "", path, "candump", false))
	_, err := os.Lstat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}
