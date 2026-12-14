package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/require"
)

func updateViewer(m trafficViewer, msg tea.Msg) trafficViewer {
	next, _ := m.Update(msg)
	return next.(trafficViewer)
}

func sendViewerKeys(m trafficViewer, keys ...rune) trafficViewer {
	for _, r := range keys {
		input := tea.KeyPressMsg{Code: r}
		if r >= 32 && r < 127 {
			input.Text = string(r)
		}
		m = updateViewer(m, input)
	}
	return m
}

func TestViewerSearchFilterPauseAndFinish(t *testing.T) {
	log := &trafficLog{ctx: t.Context()}
	done := make(chan struct{})
	m := newViewer(log, done)
	for _, line := range []string{"depth 1", "heading", "depth 2"} {
		_, err := io.WriteString(log, line+"\n")
		require.NoError(t, err)
	}
	m = updateViewer(m, refreshTraffic{})
	require.Equal(t, 2, m.index)
	m = sendViewerKeys(m, ' ')
	require.True(t, m.paused)
	_, err := io.WriteString(log, "depth 3\n")
	require.NoError(t, err)
	m = updateViewer(m, refreshTraffic{})
	require.Len(t, m.rows, 3)
	m = sendViewerKeys(m, '/', 'd', 'e', 'p', 't', 'h', tea.KeyEnter)
	require.Equal(t, 0, m.index)
	m = sendViewerKeys(m, 'n')
	require.Equal(t, 2, m.index)
	m = sendViewerKeys(m, 'N')
	require.Equal(t, 0, m.index)
	m = sendViewerKeys(m, 'f', 'd', 'e', 'p', 't', 'h', tea.KeyEnter)
	require.Len(t, m.visible, 2)
	m = sendViewerKeys(m, tea.KeyEnter)
	require.True(t, m.details)
	require.Contains(t, m.View().Content, "depth 1")
	m = sendViewerKeys(m, tea.KeyEscape, ' ')
	require.False(t, m.paused)
	require.Len(t, m.visible, 3)
	m = sendViewerKeys(m, tea.KeyHome)
	require.True(t, m.paused)
	_, err = io.WriteString(log, "last message\n")
	require.NoError(t, err)
	close(done)
	m = updateViewer(m, refreshTraffic{})
	require.True(t, m.finished)
	require.Len(t, m.rows, 5)
	m = sendViewerKeys(m, tea.KeyEscape, tea.KeyEnd)
	require.Equal(t, "last message", m.rows[m.visible[m.index]])
	m = sendViewerKeys(m, 'f', 'z', tea.KeyEnter)
	require.Contains(t, m.View().Content, "No matches")
	m = sendViewerKeys(m, tea.KeyEscape)
	require.Len(t, m.visible, 5)
	for _, size := range [][2]int{{30, 10}, {40, 12}, {80, 24}} {
		m = updateViewer(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		require.LessOrEqual(t, lipgloss.Width(m.View().Content), size[0])
		require.LessOrEqual(t, lipgloss.Height(m.View().Content), size[1])
	}
}

func TestViewerHistoryIsBoundedAndOrdered(t *testing.T) {
	log := &trafficLog{ctx: t.Context()}
	for i := 0; i < historySize+15; i++ {
		_, err := fmt.Fprintln(log, i)
		require.NoError(t, err)
	}
	rows, count := log.snapshot(0)
	require.Equal(t, historySize+15, count)
	require.Len(t, rows, historySize)
	require.Equal(t, "15", rows[0])
	require.Equal(t, strconv.Itoa(count-1), rows[len(rows)-1])
	unchanged, _ := log.snapshot(count)
	require.Nil(t, unchanged)
}

func TestPausedFileReaderCanResumeOrStop(t *testing.T) {
	for _, stop := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		log := &trafficLog{ctx: ctx, offline: true}
		log.pause(true)
		done := make(chan error, 1)
		go func() { _, err := io.WriteString(log, "message"); done <- err }()
		if stop {
			cancel()
		} else {
			log.pause(false)
		}
		select {
		case err := <-done:
			if stop {
				require.ErrorIs(t, err, context.Canceled)
			} else {
				require.NoError(t, err)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("paused reader did not unblock")
		}
		cancel()
	}
}
