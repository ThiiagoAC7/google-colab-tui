package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

const (
	tailInitialBufSize = 64 << 10
	tailMaxTokenSize   = 1 << 20
	tailAuthProbeLimit = 64 << 10
	tailChannelBuffer  = 64
)

var ansiEscapeRe = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b\\[[0-?]*[ -/]*[@-~]")

func ValidateRemotePath(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("remote log path must not be empty")
	}
	if strings.ContainsAny(path, "\x00\r\n") {
		return errors.New("remote log path contains invalid control characters")
	}
	return nil
}

type TailEvent struct {
	Line     string
	IsStatus bool
	Err      error
	Done     bool
}

// BuildTailArgs leaves remotePath unquoted because colab-cli's ssh.py joins args after -- with shlex.join.
func BuildTailArgs(session, remotePath string) []string {
	return []string{"ssh", "-s", session, "--", "tail", "-n", "100", "-F", "--", remotePath}
}

func (r *Runner) StartTail(ctx context.Context, session, remotePath string) (<-chan TailEvent, error) {
	if strings.TrimSpace(session) == "" {
		return nil, errors.New("session name must not be empty")
	}
	if err := ValidateRemotePath(remotePath); err != nil {
		return nil, err
	}
	bin, err := r.ResolveBinary()
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, bin, BuildTailArgs(session, remotePath)...)
	cmd.Stdin = nil
	cmd.WaitDelay = cmdWaitDelay

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = stdoutPipe.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	ch := make(chan TailEvent, tailChannelBuffer)
	send := func(ev TailEvent) bool {
		select {
		case ch <- ev:
			return true
		case <-ctx.Done():
			return false
		}
	}

	var (
		mu           sync.Mutex
		stdoutProbe  = &limitedBuffer{limit: tailAuthProbeLimit}
		stderrProbe  = &limitedBuffer{limit: tailAuthProbeLimit}
		authDetected bool
		scanErr      error
		wg           sync.WaitGroup
	)

	recordLine := func(probe *limitedBuffer, line string) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = probe.Write([]byte(line + "\n"))
		if !authDetected && LooksLikeAuthPrompt(line) {
			authDetected = true
		}
	}
	recordScanErr := func(err error) {
		if err == nil {
			return
		}
		mu.Lock()
		if scanErr == nil {
			scanErr = err
		}
		mu.Unlock()
	}

	scanStream := func(reader io.Reader, probe *limitedBuffer, isStderr bool) {
		defer wg.Done()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, tailInitialBufSize), tailMaxTokenSize)

		for scanner.Scan() {
			cleaned := stripANSI(scanner.Text())
			recordLine(probe, cleaned)

			if isStderr {
				if isTailUpdateBanner(cleaned) || strings.TrimSpace(cleaned) == "" {
					continue
				}
				if !send(TailEvent{Line: cleaned, IsStatus: true}) {
					return
				}
				continue
			}
			if !send(TailEvent{Line: cleaned}) {
				return
			}
		}
		recordScanErr(scanner.Err())
	}

	wg.Add(2)
	go scanStream(stdoutPipe, stdoutProbe, false)
	go scanStream(stderrPipe, stderrProbe, true)

	go func() {
		defer close(ch)
		wg.Wait()
		waitErr := cmd.Wait()

		mu.Lock()
		sawAuth := authDetected || LooksLikeAuthPrompt(stdoutProbe.String()+"\n"+stderrProbe.String())
		readErr := scanErr
		stderrText := stderrProbe.String()
		stdoutText := stdoutProbe.String()
		mu.Unlock()

		var finalErr error
		switch {
		case sawAuth:
			finalErr = ErrNotAuthenticated
		case ctx.Err() != nil:
			if !errors.Is(ctx.Err(), context.Canceled) {
				finalErr = ctx.Err()
			}
		case readErr != nil:
			finalErr = fmt.Errorf("tail stream read error: %w", readErr)
		case waitErr != nil:
			finalErr = formatCommandError([]string{"ssh"}, waitErr, stderrText, stdoutText)
		}
		send(TailEvent{Done: true, Err: finalErr})
	}()

	return ch, nil
}

func stripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

func isTailUpdateBanner(line string) bool {
	lower := strings.ToLower(line)
	return strings.Contains(lower, "new version of colab cli") ||
		strings.Contains(lower, "colab update") ||
		strings.Contains(lower, "uv tool install -u google-colab-cli") ||
		strings.Contains(lower, "silence this check")
}
