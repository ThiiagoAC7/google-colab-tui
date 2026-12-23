package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var authPromptMarkers = []string{
	"to authorize colab-cli",
	"enter the authorization code",
	"no valid default credentials found",
	"invalid_grant",
	"token has been expired or revoked",
}

func isBannerLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == "" || strings.HasPrefix(trimmed, "[colab]")
}

func LooksLikeAuthPrompt(output string) bool {
	lower := strings.ToLower(output)
	for _, marker := range authPromptMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// ParseSessions parses `colab sessions` v0.8.x output strictly so format drift fails loudly.
func ParseSessions(stdout string) ([]Session, error) {
	sessions := []Session{}
	sawNoActive := false

	for _, rawLine := range strings.Split(stdout, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[colab]") {
			if strings.Contains(strings.ToLower(line), "no active sessions found") {
				sawNoActive = true
			}
			continue
		}
		s, err := parseSessionLine(line)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, s)
	}

	if len(sessions) == 0 && !sawNoActive {
		return nil, errors.New("unexpected empty colab sessions output")
	}
	return sessions, nil
}

func parseSessionLine(line string) (Session, error) {
	if !strings.HasPrefix(line, "[") {
		return Session{}, fmt.Errorf("unexpected colab sessions line: %q", line)
	}
	closeIdx := strings.Index(line, "] ")
	if closeIdx <= 1 {
		return Session{}, fmt.Errorf("malformed session name in line: %q", line)
	}

	name := strings.TrimSpace(line[1:closeIdx])
	if name == "" {
		return Session{}, fmt.Errorf("empty session name in line: %q", line)
	}

	parts := strings.Split(strings.TrimSpace(line[closeIdx+2:]), " | ")
	endpoint := strings.TrimSpace(parts[0])
	if endpoint == "" {
		return Session{}, fmt.Errorf("empty endpoint in session line: %q", line)
	}

	var (
		hasHardware bool
		hasShape    bool
		hasVariant  bool
		s           = Session{Name: name, Endpoint: endpoint}
	)

	for _, part := range parts[1:] {
		key, val, ok := strings.Cut(part, ":")
		if !ok {
			return Session{}, fmt.Errorf("malformed session field %q in line: %q", part, line)
		}
		val = strings.TrimSpace(val)
		if val == "" {
			return Session{}, fmt.Errorf("empty value for %q in line: %q", strings.TrimSpace(key), line)
		}

		switch strings.ToLower(strings.TrimSpace(key)) {
		case "hardware":
			if strings.EqualFold(val, "CPU") {
				s.Accelerator = AcceleratorNone
			} else {
				s.Accelerator = strings.ToUpper(val)
			}
			hasHardware = true
		case "shape":
			s.MachineShape = val
			hasShape = true
		case "variant":
			s.Variant = strings.ToUpper(val)
			hasVariant = true
		default:
			return Session{}, fmt.Errorf("unknown session field %q in line: %q", strings.TrimSpace(key), line)
		}
	}

	if !hasHardware || !hasShape || !hasVariant {
		return Session{}, fmt.Errorf("missing required fields in session line: %q", line)
	}
	return s, nil
}

// ParseUsage parses `colab usage` v0.8.x output and requires balance, rate, and active count.
func ParseUsage(stdout string) (Usage, error) {
	var (
		u          Usage
		hasBalance bool
		hasRate    bool
		hasActive  bool
	)

	for _, rawLine := range strings.Split(stdout, "\n") {
		if isBannerLine(rawLine) {
			continue
		}
		key, val, ok := strings.Cut(strings.TrimSpace(rawLine), ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)

		switch strings.ToLower(strings.TrimSpace(key)) {
		case "current balance":
			numStr := trimSuffixFold(val, "compute units")
			parsed, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
			if err != nil {
				return Usage{}, fmt.Errorf("invalid current balance %q: %w", val, err)
			}
			u.Balance = parsed
			hasBalance = true
		case "usage rate":
			numStr := trimSuffixFold(val, "/hr")
			parsed, err := strconv.ParseFloat(strings.TrimSpace(numStr), 64)
			if err != nil {
				return Usage{}, fmt.Errorf("invalid usage rate %q: %w", val, err)
			}
			u.RateHourly = parsed
			hasRate = true
		case "active assignments":
			parsed, err := strconv.Atoi(val)
			if err != nil {
				return Usage{}, fmt.Errorf("invalid active assignments %q: %w", val, err)
			}
			u.ActiveCount = parsed
			hasActive = true
		}
	}

	var missing []string
	if !hasBalance {
		missing = append(missing, "current balance")
	}
	if !hasRate {
		missing = append(missing, "usage rate")
	}
	if !hasActive {
		missing = append(missing, "active assignments")
	}
	if len(missing) > 0 {
		return Usage{}, fmt.Errorf("unexpected colab usage output: missing %s", strings.Join(missing, ", "))
	}
	return u, nil
}

// ParseWhoami parses `colab whoami` v0.8.x output and clears placeholder angle-bracket emails.
func ParseWhoami(stdout string) (Account, error) {
	var (
		acc         Account
		hasProvider bool
		hasEmail    bool
	)

	for _, rawLine := range strings.Split(stdout, "\n") {
		if isBannerLine(rawLine) {
			continue
		}
		key, val, ok := strings.Cut(strings.TrimSpace(rawLine), ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)

		switch strings.ToLower(strings.TrimSpace(key)) {
		case "auth provider":
			acc.Provider = val
			hasProvider = true
		case "email":
			if strings.HasPrefix(val, "<") {
				acc.Email = ""
			} else {
				acc.Email = val
			}
			hasEmail = true
		case "expires in":
			acc.ExpiresIn = val
		}
	}

	if !hasProvider && !hasEmail {
		return Account{}, errors.New("unexpected colab whoami output: missing auth provider and email")
	}
	return acc, nil
}

func trimSuffixFold(s, suffix string) string {
	if len(s) >= len(suffix) && strings.EqualFold(s[len(s)-len(suffix):], suffix) {
		return s[:len(s)-len(suffix)]
	}
	return s
}
