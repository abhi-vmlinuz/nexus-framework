// Package telemetry provides file-backed event logging for competition pitch data.
// Events are buffered in memory and flushed in batches (every 1s or 50 events) as
// JSONL to /var/lib/nexus/events.jsonl (0600) so they survive Redis restarts without
// stalling hot paths on per-write fsync.
package telemetry

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// EventType enumerates pitch-relevant lifecycle events.
type EventType string

const (
	SessionCreated       EventType = "session_created"
	SessionReady         EventType = "session_ready"
	SessionFailed        EventType = "session_failed"
	SessionExpired       EventType = "session_expired"
	TerminalConnected    EventType = "terminal_connected"
	TerminalDisconnected EventType = "terminal_disconnected"
	VPNClaimed           EventType = "vpn_claimed"
	VPNHandshakeSeen     EventType = "vpn_handshake_seen"
	VPNExhausted         EventType = "vpn_exhausted"
	ReconcileRepair      EventType = "reconcile_repair"
)

const (
	flushInterval = time.Second
	flushBatch    = 50
	bufferCap     = 2048
)

// Event is one JSONL row. Keep fields stable — post-event DuckDB/report scripts read this schema.
type Event struct {
	TS          string `json:"ts"`
	Type        string `json:"type"`
	SessionType string `json:"session_type,omitempty"`
	UserID      string `json:"user_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	ChallengeID string `json:"challenge_id,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	RxBytes     int64  `json:"rx_bytes,omitempty"`
	TxBytes     int64  `json:"tx_bytes,omitempty"`
	Status      string `json:"status,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// Logger buffers events and flushes them in batches to a JSONL file.
type Logger struct {
	path      string
	ch        chan Event
	done      chan struct{}
	closeOnce sync.Once
}

// DefaultPath is the on-disk event log location (volume-backed, not Redis).
const DefaultPath = "/var/lib/nexus/events.jsonl"

// New creates a Logger, ensuring parent dir exists with 0700, and starts the
// background batch flusher.
func New(path string) (*Logger, error) {
	if path == "" {
		path = DefaultPath
	}
	if err := os.MkdirAll(dirOf(path), 0o700); err != nil {
		return nil, err
	}
	l := &Logger{
		path: path,
		ch:   make(chan Event, bufferCap),
		done: make(chan struct{}),
	}
	go l.run()
	return l, nil
}

// Append enqueues an event without blocking callers.
func (l *Logger) Append(e Event) {
	if l == nil {
		return
	}
	if e.TS == "" {
		e.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	select {
	case l.ch <- e:
	default:
		// Drop rather than block the request hot path if disk I/O stalls.
	}
}

// Close flushes remaining buffered events and stops the background writer.
func (l *Logger) Close() {
	if l == nil {
		return
	}
	l.closeOnce.Do(func() {
		close(l.ch)
		<-l.done
	})
}

func (l *Logger) run() {
	defer close(l.done)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	batch := make([]Event, 0, flushBatch)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		l.writeBatch(batch)
		batch = batch[:0]
	}

	for {
		select {
		case ev, ok := <-l.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, ev)
			if len(batch) >= flushBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (l *Logger) writeBatch(batch []Event) {
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()

	for _, e := range batch {
		data, err := json.Marshal(e)
		if err != nil {
			continue
		}
		_, _ = f.Write(append(data, '\n'))
	}
	_ = f.Sync()
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			if i == 0 {
				return "/"
			}
			return p[:i]
		}
	}
	return "."
}
