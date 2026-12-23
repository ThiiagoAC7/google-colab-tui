package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_TEST_COLAB_HELPER") == "1" {
		os.Exit(runHelperProcess(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runHelperProcess(args []string) int {
	mode := os.Getenv("GO_TEST_COLAB_MODE")
	switch mode {
	case "sessions":
		fmt.Println("[colab] Pruned 0 stale sessions.")
		fmt.Println("[train] m-s-1 | Hardware: T4 | Shape: Standard | Variant: GPU")
		return 0
	case "usage":
		fmt.Println("Current balance: 9.25 compute units")
		fmt.Println("Usage rate: 1.85/hr")
		fmt.Println("Active assignments: 1")
		return 0
	case "whoami":
		fmt.Println("Auth provider: oauth")
		fmt.Println("Email: user@example.com")
		fmt.Println("Expires in: 30m")
		return 0
	case "stop_ok":
		fmt.Printf("[colab] Stopped session %s.\n", args[len(args)-1])
		return 0
	case "stop_not_found":
		fmt.Printf("[colab] Session '%s' not found on server.\n", args[len(args)-1])
		return 0
	case "auth_prompt_exit0":
		data, _ := io.ReadAll(os.Stdin)
		if len(data) != 0 {
			fmt.Fprintln(os.Stderr, "expected empty stdin")
			return 2
		}
		fmt.Println("To authorize colab-cli, open the link below.")
		fmt.Println("Enter the authorization code: ")
		return 0
	case "tail":
		fmt.Fprintln(os.Stderr, "[colab] A new version of colab CLI is available")
		fmt.Fprintln(os.Stderr, "Run: colab update (or silence this check)")
		fmt.Fprintln(os.Stderr, "connected to remote host")
		fmt.Println("\x1b[32mepoch 1 done\x1b[0m")
		fmt.Println("epoch 2 done")
		time.Sleep(30 * time.Second)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode: %q\n", mode)
		return 2
	}
}

func newHelperRunner(t *testing.T, mode string) *Runner {
	t.Helper()
	t.Setenv("GO_TEST_COLAB_HELPER", "1")
	t.Setenv("GO_TEST_COLAB_MODE", mode)
	return &Runner{Binary: os.Args[0]}
}

func TestRunnerCommands(t *testing.T) {
	ctx := context.Background()

	t.Run("ListSessions", func(t *testing.T) {
		r := newHelperRunner(t, "sessions")
		sessions, err := r.ListSessions(ctx)
		if err != nil {
			t.Fatalf("ListSessions error: %v", err)
		}
		if len(sessions) != 1 || sessions[0].Name != "train" || sessions[0].Accelerator != AcceleratorT4 {
			t.Fatalf("unexpected sessions: %+v", sessions)
		}
	})

	t.Run("GetUsage", func(t *testing.T) {
		r := newHelperRunner(t, "usage")
		u, err := r.GetUsage(ctx)
		if err != nil {
			t.Fatalf("GetUsage error: %v", err)
		}
		if u.Balance != 9.25 || u.RateHourly != 1.85 || u.ActiveCount != 1 {
			t.Fatalf("unexpected usage: %+v", u)
		}
	})

	t.Run("Whoami", func(t *testing.T) {
		r := newHelperRunner(t, "whoami")
		acc, err := r.Whoami(ctx)
		if err != nil {
			t.Fatalf("Whoami error: %v", err)
		}
		if acc.Provider != "oauth" || acc.Email != "user@example.com" || acc.ExpiresIn != "30m" {
			t.Fatalf("unexpected account: %+v", acc)
		}
	})

	t.Run("StopSession ok", func(t *testing.T) {
		r := newHelperRunner(t, "stop_ok")
		if err := r.StopSession(ctx, "train"); err != nil {
			t.Fatalf("StopSession error: %v", err)
		}
	})

	t.Run("StopSession exit 0 not found", func(t *testing.T) {
		r := newHelperRunner(t, "stop_not_found")
		if err := r.StopSession(ctx, "missing"); err == nil {
			t.Fatal("expected error when colab stop reports not found with exit 0")
		}
	})

	t.Run("auth prompt fails fast with ErrNotAuthenticated", func(t *testing.T) {
		r := newHelperRunner(t, "auth_prompt_exit0")
		authCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()

		_, err := r.ListSessions(authCtx)
		if !errors.Is(err, ErrNotAuthenticated) {
			t.Fatalf("got err=%v, want ErrNotAuthenticated", err)
		}
	})

	t.Run("missing binary returns ErrNotInstalled", func(t *testing.T) {
		r := &Runner{Binary: "definitely-not-a-real-colab-binary"}
		if _, err := r.ResolveBinary(); !errors.Is(err, ErrNotInstalled) {
			t.Fatalf("got err=%v, want ErrNotInstalled", err)
		}
	})
}

func TestStartTailStreamingAndCancel(t *testing.T) {
	r := newHelperRunner(t, "tail")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, err := r.StartTail(ctx, "train", DefaultRemoteLogPath)
	if err != nil {
		t.Fatalf("StartTail error: %v", err)
	}

	var (
		logLines    []string
		statusLines []string
	)
	deadline := time.After(5 * time.Second)
	for len(logLines) < 2 || len(statusLines) < 1 {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("tail channel closed early; logs=%v status=%v", logLines, statusLines)
			}
			if ev.Done {
				t.Fatalf("unexpected early Done event: %+v", ev)
			}
			if ev.IsStatus {
				statusLines = append(statusLines, ev.Line)
			} else {
				logLines = append(logLines, ev.Line)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for tail events; logs=%v status=%v", logLines, statusLines)
		}
	}

	if len(statusLines) != 1 || statusLines[0] != "connected to remote host" {
		t.Fatalf("unexpected status lines (banners should be filtered): %v", statusLines)
	}
	if logLines[0] != "epoch 1 done" || logLines[1] != "epoch 2 done" {
		t.Fatalf("unexpected log lines (ANSI should be stripped): %v", logLines)
	}

	cancel()
	closeDeadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.Done && ev.Err != nil {
				t.Fatalf("expected nil Err on context cancel, got %v", ev.Err)
			}
		case <-closeDeadline:
			t.Fatal("timed out waiting for tail channel to close after cancel")
		}
	}
}
