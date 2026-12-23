package local

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadSessions(t *testing.T) {
	t.Run("missing file returns empty map", func(t *testing.T) {
		r := &Reader{ConfigDir: t.TempDir()}
		sessions, err := r.ReadSessions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(sessions) != 0 {
			t.Fatalf("expected empty map, got %v", sessions)
		}
	})

	t.Run("empty or whitespace file returns empty map", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "sessions.json"), "  \n\t  ")
		r := &Reader{ConfigDir: dir}
		sessions, err := r.ReadSessions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(sessions) != 0 {
			t.Fatalf("expected empty map, got %v", sessions)
		}
	})

	t.Run("parses valid sessions and ignores extra fields", func(t *testing.T) {
		dir := t.TempDir()
		payload := `{
			"gpu-a": {
				"name": "gpu-a",
				"endpoint": "m-s-abc",
				"running": "busy",
				"last_execution": ["train.ipynb", "cell-3", "2026-12-22T14:30:05Z"],
				"token_expires_at": "2026-12-22T16:30:05.5+02:00",
				"extra_field": {"ignored": true}
			},
			"cpu-b": {
				"endpoint": "m-s-xyz",
				"running": "idle",
				"last_execution": ["script.py", null, "2026-12-22T14:35:00"],
				"token_expires_at": "2026-12-22T15:00:00"
			},
			"bad-expiry": {
				"name": "bad-expiry",
				"token_expires_at": "not-a-timestamp"
			}
		}`
		writeTestFile(t, filepath.Join(dir, "sessions.json"), payload)

		sessions, err := (&Reader{ConfigDir: dir}).ReadSessions()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(sessions) != 3 {
			t.Fatalf("expected 3 sessions, got %d", len(sessions))
		}

		gpu := sessions["gpu-a"]
		if gpu.Name != "gpu-a" || gpu.Endpoint != "m-s-abc" || gpu.Running != "busy" {
			t.Fatalf("unexpected gpu-a meta: %+v", gpu)
		}
		wantExecA := LastExecution{File: "train.ipynb", Cell: "cell-3", Timestamp: "2026-12-22T14:30:05Z"}
		if gpu.LastExecution == nil || *gpu.LastExecution != wantExecA {
			t.Fatalf("unexpected gpu-a last_execution: %+v", gpu.LastExecution)
		}
		wantExpA := time.Date(2026, 12, 22, 14, 30, 5, 500_000_000, time.UTC)
		if gpu.TokenExpiresAt == nil || !gpu.TokenExpiresAt.Equal(wantExpA) || gpu.TokenExpiresAt.Location() != time.UTC {
			t.Fatalf("unexpected gpu-a token_expires_at: %v", gpu.TokenExpiresAt)
		}

		cpu := sessions["cpu-b"]
		if cpu.Name != "cpu-b" || cpu.Endpoint != "m-s-xyz" || cpu.Running != "idle" {
			t.Fatalf("unexpected cpu-b meta: %+v", cpu)
		}
		wantExecB := LastExecution{File: "script.py", Cell: "", Timestamp: "2026-12-22T14:35:00"}
		if cpu.LastExecution == nil || *cpu.LastExecution != wantExecB {
			t.Fatalf("unexpected cpu-b last_execution: %+v", cpu.LastExecution)
		}
		wantExpB := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
		if cpu.TokenExpiresAt == nil || !cpu.TokenExpiresAt.Equal(wantExpB) {
			t.Fatalf("unexpected cpu-b token_expires_at: %v", cpu.TokenExpiresAt)
		}

		if sessions["bad-expiry"].TokenExpiresAt != nil {
			t.Fatalf("expected nil expiry for unrecognized timestamp, got %v", sessions["bad-expiry"].TokenExpiresAt)
		}
	})

	t.Run("invalid json returns error", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "sessions.json"), `{not-json`)
		if _, err := (&Reader{ConfigDir: dir}).ReadSessions(); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
	})
}

func TestReadHistoryLines(t *testing.T) {
	t.Run("missing file returns empty slice", func(t *testing.T) {
		lines, err := (&Reader{ConfigDir: t.TempDir()}).ReadHistoryLines("alpha", 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lines) != 0 {
			t.Fatalf("expected empty slice, got %v", lines)
		}
	})

	t.Run("rejects invalid session names", func(t *testing.T) {
		r := &Reader{ConfigDir: t.TempDir()}
		for _, bad := range []string{"../x", "a/b", "..", ".", ""} {
			if _, err := r.ReadHistoryLines(bad, 10); err == nil {
				t.Errorf("expected error for session name %q", bad)
			}
		}
	})

	t.Run("formats events strips ansi and tolerates malformed trailing line", func(t *testing.T) {
		dir := t.TempDir()
		longCode := strings.Repeat("x", maxExecPreviewChars+10)
		jsonl := strings.Join([]string{
			`{"event_type":"session_created","timestamp":"2026-12-22T14:30:05.123456+00:00","accelerator":"NONE","machine_shape":"STANDARD","endpoint":"m-s-1"}`,
			fmt.Sprintf(`{"event_type":"execution","timestamp":"2026-12-22T14:31:00Z","code":"\n  %s\nsecond line","outputs":[{"output_type":"stream","name":"stdout","text":"line1\r\nline2\n"},{"output_type":"stream","name":"stderr","text":["warn1\n","warn2\n"]},{"output_type":"error","ename":"ValueError","evalue":"bad","traceback":["\u001b]0;title\u0007\u001b[31mTraceback line 1\u001b[0m","\u001b[1mValueError: bad\u001b[0m"]},{"output_type":"error","ename":"RuntimeError","evalue":"oops"},{"output_type":"display_data","data":{"text/plain":["42\n"]}}]}`, longCode),
			`{"event_type":"file_operation","timestamp":"2026-12-22T14:32:00-03:00","op":"upload","path":"data.csv"}`,
			`{"event_type":"file_operation","timestamp":"2026-12-22T14:32:01Z","op":"download","remote":"/content/out.txt"}`,
			`{"event_type":"automation","timestamp":"2026-12-22T14:33:00Z","op":"keepalive"}`,
			`{"event_type":"stdin_request","timestamp":"2026-12-22T14:34:00Z","prompt":"Name?"}`,
			`{"event_type":"input_reply","timestamp":"2026-12-22T14:34:05Z","value":"alice"}`,
			`{"event_type":"custom_ping","timestamp":"2026-12-22T14:35:00Z"}`,
			`{"event_type":"session_terminated","timestamp":"2026-12-22T14:36:00Z","reason":"idle"}`,
			``,
			`{"event_type":"execution","partial`,
		}, "\n")
		writeTestFile(t, filepath.Join(dir, "history", "work.jsonl"), jsonl)

		got, err := (&Reader{ConfigDir: dir}).ReadHistoryLines("work", 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := []string{
			"[2026-12-22 14:30:05] === SESSION CREATED (CPU / STANDARD, m-s-1) ===",
			"[2026-12-22 14:31:00] >>> EXEC: " + strings.Repeat("x", maxExecPreviewChars) + "...",
			"line1",
			"line2",
			"[stderr] warn1",
			"[stderr] warn2",
			"Traceback line 1",
			"ValueError: bad",
			"RuntimeError: oops",
			"42",
			"[2026-12-22 14:32:00] FILE: upload data.csv",
			"[2026-12-22 14:32:01] FILE: download /content/out.txt",
			"[2026-12-22 14:33:00] AUTO: keepalive",
			"[2026-12-22 14:34:00] INPUT: Name?",
			"[2026-12-22 14:34:05] REPLY: alice",
			"[2026-12-22 14:35:00] EVENT: custom_ping",
			"[2026-12-22 14:36:00] === SESSION TERMINATED (idle) ===",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("history mismatch:\ngot:  %#v\nwant: %#v", got, want)
		}
	})

	t.Run("caps output to last maxLines", func(t *testing.T) {
		dir := t.TempDir()
		var b strings.Builder
		for i := 1; i <= 10; i++ {
			fmt.Fprintf(&b, "{\"event_type\":\"automation\",\"timestamp\":\"2026-12-22T14:30:%02dZ\",\"op\":\"step-%d\"}\n", i, i)
		}
		writeTestFile(t, filepath.Join(dir, "history", "cap.jsonl"), b.String())

		got, err := (&Reader{ConfigDir: dir}).ReadHistoryLines("cap", 3)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := []string{
			"[2026-12-22 14:30:08] AUTO: step-8",
			"[2026-12-22 14:30:09] AUTO: step-9",
			"[2026-12-22 14:30:10] AUTO: step-10",
		}
		if !slices.Equal(got, want) {
			t.Fatalf("tail cap mismatch:\ngot:  %#v\nwant: %#v", got, want)
		}
	})
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
