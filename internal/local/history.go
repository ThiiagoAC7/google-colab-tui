package local

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	DefaultMaxHistoryLines = 2000
	maxScanTokenBytes      = 2 << 20
	maxExecPreviewChars    = 100
	scanInitBufBytes       = 64 << 10
)

var (
	csiPattern = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	oscPattern = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

// ValidateSessionName rejects session names that could escape the history directory.
func ValidateSessionName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("invalid session name: %q", name)
	}
	return nil
}

// StripANSI removes OSC and CSI terminal escape sequences from s.
func StripANSI(s string) string {
	s = oscPattern.ReplaceAllString(s, "")
	return csiPattern.ReplaceAllString(s, "")
}

type historyEvent struct {
	EventType    string       `json:"event_type"`
	Timestamp    string       `json:"timestamp"`
	Accelerator  string       `json:"accelerator"`
	MachineShape string       `json:"machine_shape"`
	Endpoint     string       `json:"endpoint"`
	Reason       string       `json:"reason"`
	Code         string       `json:"code"`
	Outputs      []execOutput `json:"outputs"`
	Op           string       `json:"op"`
	Path         string       `json:"path"`
	Remote       string       `json:"remote"`
	Prompt       string       `json:"prompt"`
	Value        string       `json:"value"`
}

type execOutput struct {
	OutputType string                     `json:"output_type"`
	Name       string                     `json:"name"`
	Text       json.RawMessage            `json:"text"`
	EName      string                     `json:"ename"`
	EValue     string                     `json:"evalue"`
	Traceback  []string                   `json:"traceback"`
	Data       map[string]json.RawMessage `json:"data"`
}

// ReadHistoryLines reads a session's JSONL history and returns up to the last maxLines formatted lines.
func (r *Reader) ReadHistoryLines(session string, maxLines int) ([]string, error) {
	if err := ValidateSessionName(session); err != nil {
		return nil, err
	}
	if maxLines <= 0 {
		maxLines = DefaultMaxHistoryLines
	}

	path := filepath.Join(r.ConfigDir, "history", session+".jsonl")
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("open history %q: %w", session, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, scanInitBufBytes), maxScanTokenBytes)

	var lines []string
	for scanner.Scan() {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 {
			continue
		}
		var ev historyEvent
		// skip malformed lines to tolerate partial trailing writes while colab-cli appends.
		if err := json.Unmarshal(raw, &ev); err != nil {
			continue
		}
		lines = append(lines, formatEvent(ev)...)
		if len(lines) > 2*maxLines {
			tail := lines[len(lines)-maxLines:]
			compacted := make([]string, len(tail), 2*maxLines)
			copy(compacted, tail)
			lines = compacted
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan history %q: %w", session, err)
	}

	if len(lines) > maxLines {
		tail := lines[len(lines)-maxLines:]
		compacted := make([]string, len(tail))
		copy(compacted, tail)
		return compacted, nil
	}
	return lines, nil
}

func formatEvent(ev historyEvent) []string {
	ts := formatTimestamp(StripANSI(ev.Timestamp))
	switch ev.EventType {
	case "session_created":
		hw := strings.TrimSpace(StripANSI(ev.Accelerator))
		if hw == "" || strings.EqualFold(hw, "NONE") {
			hw = "CPU"
		}
		shape := strings.TrimSpace(StripANSI(ev.MachineShape))
		if shape == "" {
			shape = "STANDARD"
		}
		return []string{fmt.Sprintf("[%s] === SESSION CREATED (%s / %s, %s) ===", ts, hw, shape, StripANSI(ev.Endpoint))}
	case "session_terminated":
		return []string{fmt.Sprintf("[%s] === SESSION TERMINATED (%s) ===", ts, StripANSI(ev.Reason))}
	case "execution":
		lines := []string{fmt.Sprintf("[%s] >>> EXEC: %s", ts, execPreview(ev.Code))}
		for _, out := range ev.Outputs {
			lines = append(lines, formatOutput(out)...)
		}
		return lines
	case "file_operation":
		target := StripANSI(ev.Path)
		if target == "" {
			target = StripANSI(ev.Remote)
		}
		op := StripANSI(ev.Op)
		if target == "" {
			return []string{fmt.Sprintf("[%s] FILE: %s", ts, op)}
		}
		return []string{fmt.Sprintf("[%s] FILE: %s %s", ts, op, target)}
	case "automation":
		return []string{fmt.Sprintf("[%s] AUTO: %s", ts, StripANSI(ev.Op))}
	case "stdin_request":
		return []string{fmt.Sprintf("[%s] INPUT: %s", ts, StripANSI(ev.Prompt))}
	case "input_reply":
		return []string{fmt.Sprintf("[%s] REPLY: %s", ts, StripANSI(ev.Value))}
	default:
		return []string{fmt.Sprintf("[%s] EVENT: %s", ts, StripANSI(ev.EventType))}
	}
}

func formatOutput(out execOutput) []string {
	switch {
	case out.OutputType == "error":
		if len(out.Traceback) > 0 {
			var lines []string
			for _, entry := range out.Traceback {
				lines = append(lines, splitCleanLines(entry)...)
			}
			return lines
		}
		return []string{StripANSI(out.EName + ": " + out.EValue)}
	case out.OutputType == "stream" || hasJSONValue(out.Text):
		lines := splitCleanLines(decodeTextField(out.Text))
		if out.Name == "stderr" {
			for i, line := range lines {
				lines[i] = "[stderr] " + line
			}
		}
		return lines
	default:
		raw, ok := out.Data["text/plain"]
		if !ok {
			return nil
		}
		return splitCleanLines(decodeTextField(raw))
	}
}

func formatTimestamp(raw string) string {
	s := strings.ReplaceAll(raw, "T", " ")
	for _, sep := range []string{".", "+", "Z"} {
		if i := strings.Index(s, sep); i >= 0 {
			s = s[:i]
		}
	}
	if len(s) > 19 {
		s = s[:19]
	}
	return s
}

func execPreview(code string) string {
	for _, line := range strings.Split(StripANSI(code), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		runes := []rune(trimmed)
		if len(runes) > maxExecPreviewChars {
			return string(runes[:maxExecPreviewChars]) + "..."
		}
		return trimmed
	}
	return ""
}

func hasJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func decodeTextField(raw json.RawMessage) string {
	if !hasJSONValue(raw) {
		return ""
	}
	trimmed := bytes.TrimSpace(raw)
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return ""
		}
		return s
	}
	if trimmed[0] == '[' {
		var parts []string
		if err := json.Unmarshal(trimmed, &parts); err != nil {
			return ""
		}
		return strings.Join(parts, "")
	}
	return ""
}

func splitCleanLines(raw string) []string {
	cleaned := StripANSI(raw)
	if cleaned == "" {
		return nil
	}
	parts := strings.Split(cleaned, "\n")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, line := range parts {
		parts[i] = strings.TrimRight(line, "\r")
	}
	return parts
}
