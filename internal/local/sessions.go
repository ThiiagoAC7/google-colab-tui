package local

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LastExecution holds colab-cli's [file, cell_or_null, timestamp] tuple.
type LastExecution struct {
	File      string
	Cell      string
	Timestamp string
}

// UnmarshalJSON decodes colab-cli's 3-element JSON array into LastExecution.
func (l *LastExecution) UnmarshalJSON(data []byte) error {
	var tuple []*string
	if err := json.Unmarshal(data, &tuple); err != nil {
		return fmt.Errorf("decode last_execution tuple: %w", err)
	}
	if len(tuple) != 3 {
		return fmt.Errorf("decode last_execution tuple: expected 3 elements, got %d", len(tuple))
	}
	if tuple[0] != nil {
		l.File = *tuple[0]
	}
	if tuple[1] != nil {
		l.Cell = *tuple[1]
	}
	if tuple[2] != nil {
		l.Timestamp = *tuple[2]
	}
	return nil
}

// SessionMeta holds read-only metadata for a session from sessions.json.
type SessionMeta struct {
	Name           string
	Endpoint       string
	Running        string
	LastExecution  *LastExecution
	TokenExpiresAt *time.Time
}

// Reader provides read-only access to local colab-cli state files.
type Reader struct {
	ConfigDir string
}

// DefaultReader returns a Reader pointing at ~/.config/colab-cli.
func DefaultReader() (*Reader, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	return &Reader{ConfigDir: filepath.Join(home, ".config", "colab-cli")}, nil
}

type rawSession struct {
	Name           string         `json:"name"`
	Endpoint       string         `json:"endpoint"`
	Running        *string        `json:"running"`
	LastExecution  *LastExecution `json:"last_execution"`
	TokenExpiresAt *string        `json:"token_expires_at"`
}

var tokenExpiryLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
}

// ReadSessions reads and parses sessions.json without modifying it.
func (r *Reader) ReadSessions() (map[string]SessionMeta, error) {
	path := filepath.Join(r.ConfigDir, "sessions.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]SessionMeta{}, nil
		}
		return nil, fmt.Errorf("read sessions.json: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]SessionMeta{}, nil
	}

	var raw map[string]rawSession
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode sessions.json: %w", err)
	}

	sessions := make(map[string]SessionMeta, len(raw))
	for key, rec := range raw {
		name := rec.Name
		if name == "" {
			name = key
		}
		meta := SessionMeta{
			Name:           name,
			Endpoint:       rec.Endpoint,
			LastExecution:  rec.LastExecution,
			TokenExpiresAt: parseTokenExpiry(rec.TokenExpiresAt),
		}
		if rec.Running != nil {
			meta.Running = *rec.Running
		}
		sessions[key] = meta
	}
	return sessions, nil
}

// python datetime.isoformat() may omit timezone info, and an unrecognized expiry
// string should not fail reading the rest of sessions.json.
func parseTokenExpiry(raw *string) *time.Time {
	if raw == nil {
		return nil
	}
	s := strings.TrimSpace(*raw)
	if s == "" {
		return nil
	}
	for _, layout := range tokenExpiryLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}
