package telemetry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogger_BufferedFlushOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	l, err := New(path)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	l.Append(Event{Type: string(SessionCreated), SessionType: "env", UserID: "u1", SessionID: "s1"})
	l.Append(Event{Type: string(TerminalDisconnected), SessionType: "env", UserID: "u1", SessionID: "s1", DurationMs: 1200, RxBytes: 42, TxBytes: 128})
	l.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %s", len(lines), string(raw))
	}
	var got Event
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Type != "terminal_disconnected" || got.SessionType != "env" || got.RxBytes != 42 || got.TxBytes != 128 {
		t.Fatalf("unexpected event: %+v", got)
	}
}
