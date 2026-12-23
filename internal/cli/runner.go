package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"
)

const (
	defaultBinary  = "colab"
	maxOutputBytes = 2 << 20
	cmdWaitDelay   = 2 * time.Second
)

type Runner struct {
	Binary string
}

func NewRunner() *Runner {
	return &Runner{Binary: defaultBinary}
}

func (r *Runner) ResolveBinary() (string, error) {
	bin := r.Binary
	if bin == "" {
		bin = defaultBinary
	}
	path, err := exec.LookPath(bin)
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("%w: %s not found in PATH", ErrNotInstalled, bin)
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

// Write retains up to limit bytes and reports full length so subprocesses never fail with short writes.
func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			b.buf.Write(p[:remaining])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}

func (r *Runner) run(ctx context.Context, args ...string) (string, string, error) {
	bin, err := r.ResolveBinary()
	if err != nil {
		return "", "", err
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	// Keep stdin attached to /dev/null so signed-out commands fail fast instead of waiting on a prompt.
	cmd.Stdin = nil
	cmd.WaitDelay = cmdWaitDelay

	stdout := &limitedBuffer{limit: maxOutputBytes}
	stderr := &limitedBuffer{limit: maxOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	runErr := cmd.Run()
	outStr := stdout.String()
	errStr := stderr.String()

	if LooksLikeAuthPrompt(outStr + "\n" + errStr) {
		return outStr, errStr, ErrNotAuthenticated
	}
	if runErr == nil {
		return outStr, errStr, nil
	}
	if ctx.Err() != nil {
		return outStr, errStr, ctx.Err()
	}

	return outStr, errStr, formatCommandError(args, runErr, errStr, outStr)
}

func formatCommandError(args []string, runErr error, stderr, stdout string) error {
	name := defaultBinary
	if len(args) > 0 {
		name = defaultBinary + " " + args[0]
	}
	detail := lastMeaningfulLine(stderr, stdout)

	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		if detail != "" {
			return fmt.Errorf("%s failed (exit %d): %s", name, exitErr.ExitCode(), detail)
		}
		return fmt.Errorf("%s failed (exit %d)", name, exitErr.ExitCode())
	}
	if detail != "" {
		return fmt.Errorf("%s failed: %s: %w", name, detail, runErr)
	}
	return fmt.Errorf("%s failed: %w", name, runErr)
}

func lastMeaningfulLine(primary, fallback string) string {
	pNonBanner, pBanner := findLastLines(primary)
	if pNonBanner != "" {
		return pNonBanner
	}
	fNonBanner, fBanner := findLastLines(fallback)
	if fNonBanner != "" {
		return fNonBanner
	}
	if pBanner != "" {
		return pBanner
	}
	return fBanner
}

func findLastLines(output string) (nonBanner, banner string) {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[colab]") {
			if banner == "" {
				banner = line
			}
			continue
		}
		return line, banner
	}
	return "", banner
}

func (r *Runner) ListSessions(ctx context.Context) ([]Session, error) {
	stdout, _, err := r.run(ctx, "sessions")
	if err != nil {
		return nil, err
	}
	return ParseSessions(stdout)
}

func (r *Runner) GetUsage(ctx context.Context) (Usage, error) {
	stdout, _, err := r.run(ctx, "usage")
	if err != nil {
		return Usage{}, err
	}
	return ParseUsage(stdout)
}

func (r *Runner) Whoami(ctx context.Context) (Account, error) {
	stdout, _, err := r.run(ctx, "whoami")
	if err != nil {
		return Account{}, err
	}
	return ParseWhoami(stdout)
}

func BuildCreateArgs(opts CreateOpts) []string {
	args := []string{"new"}
	if opts.Name != "" {
		args = append(args, "-s", opts.Name)
	}

	acc := strings.ToUpper(strings.TrimSpace(opts.Accelerator))
	if acc != "" && acc != AcceleratorNone {
		if strings.EqualFold(opts.Variant, VariantGPU) {
			args = append(args, "--gpu", acc)
		} else if strings.EqualFold(opts.Variant, VariantTPU) {
			args = append(args, "--tpu", acc)
		}
	}

	// Skip --high-mem for high-RAM-only accelerators because colab-cli rejects or ignores redundant flags.
	if opts.HighMem && !IsHighMemOnly(acc) {
		args = append(args, "--high-mem")
	}
	return args
}

func (r *Runner) CreateSession(ctx context.Context, opts CreateOpts) error {
	if opts.Name != "" {
		if err := validateSessionName(opts.Name); err != nil {
			return err
		}
	}
	_, _, err := r.run(ctx, BuildCreateArgs(opts)...)
	return err
}

func validateSessionName(name string) error {
	if name == "." || name == ".." {
		return fmt.Errorf("invalid session name %q", name)
	}
	for _, r := range name {
		if unicode.IsSpace(r) || r == '/' || r == '\\' || r == 0 {
			return fmt.Errorf("invalid session name %q", name)
		}
	}
	return nil
}

func (r *Runner) StopSession(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("session name must not be empty")
	}
	stdout, stderr, err := r.run(ctx, "stop", "-s", name)
	if err != nil {
		return err
	}
	// colab stop exits 0 even when the session does not exist.
	if strings.Contains(strings.ToLower(stdout+"\n"+stderr), "not found") {
		detail := lastMeaningfulLine(stderr, stdout)
		if detail != "" {
			return fmt.Errorf("colab stop failed: %s", detail)
		}
		return fmt.Errorf("session %q not found", name)
	}
	return nil
}

func (r *Runner) SSHCommand(name string) (*exec.Cmd, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("session name must not be empty")
	}
	bin, err := r.ResolveBinary()
	if err != nil {
		return nil, err
	}
	return exec.Command(bin, "ssh", "-s", name), nil
}

func (r *Runner) LoginCommand() (*exec.Cmd, error) {
	bin, err := r.ResolveBinary()
	if err != nil {
		return nil, err
	}
	return exec.Command(bin, "whoami"), nil
}
