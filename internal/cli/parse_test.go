package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestParseSessions(t *testing.T) {
	t.Run("tracked orphan and banners", func(t *testing.T) {
		raw := strings.Join([]string{
			"[colab] A new version of colab CLI is available (0.8.2 -> 0.9.0)",
			"[colab] Pruned 1 stale local session.",
			"[train-a] m-s-abc123 | Hardware: t4 | Shape: Standard | Variant: gpu",
			"[?] m-s-orphan | Hardware: CPU | Shape: High-RAM | Variant: default",
			"",
		}, "\r\n")

		got, err := ParseSessions(raw)
		if err != nil {
			t.Fatalf("ParseSessions returned unexpected error: %v", err)
		}
		want := []Session{
			{
				Name:         "train-a",
				Endpoint:     "m-s-abc123",
				Accelerator:  AcceleratorT4,
				Variant:      VariantGPU,
				MachineShape: ShapeStandard,
			},
			{
				Name:         "?",
				Endpoint:     "m-s-orphan",
				Accelerator:  AcceleratorNone,
				Variant:      VariantDefault,
				MachineShape: ShapeHighRAM,
			},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("ParseSessions = %+v, want %+v", got, want)
		}
		if got[0].IsOrphan() || !got[1].IsOrphan() {
			t.Fatalf("unexpected IsOrphan results: first=%v second=%v", got[0].IsOrphan(), got[1].IsOrphan())
		}
	})

	t.Run("empty server banner", func(t *testing.T) {
		raw := "[colab] No active sessions found on server.\n"
		got, err := ParseSessions(raw)
		if err != nil {
			t.Fatalf("ParseSessions returned unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("expected 0 sessions, got %+v", got)
		}
	})

	t.Run("malformed line fails", func(t *testing.T) {
		raw := "[train] m-s-1 | Hardware: T4 | Shape: Standard\n"
		if _, err := ParseSessions(raw); err == nil {
			t.Fatal("expected error for line missing Variant")
		}
	})

	t.Run("unknown non-banner line fails", func(t *testing.T) {
		if _, err := ParseSessions("unexpected output format\n"); err == nil {
			t.Fatal("expected error for unknown output line")
		}
	})

	t.Run("empty stdout without banner fails", func(t *testing.T) {
		if _, err := ParseSessions("  \n[colab] Checking sessions...\n"); err == nil {
			t.Fatal("expected error for empty output without no-active banner")
		}
	})
}

func TestParseUsage(t *testing.T) {
	t.Run("valid with banners", func(t *testing.T) {
		raw := strings.Join([]string{
			"[colab] Update available",
			"Current balance: 12.50 compute units",
			"Usage rate: 2.50/hr",
			"Active assignments: 2",
		}, "\r\n")

		got, err := ParseUsage(raw)
		if err != nil {
			t.Fatalf("ParseUsage returned unexpected error: %v", err)
		}
		if got.Balance != 12.5 || got.RateHourly != 2.5 || got.ActiveCount != 2 {
			t.Fatalf("ParseUsage = %+v", got)
		}
		hrs, ok := got.HoursRemaining()
		if !ok || hrs != 5.0 {
			t.Fatalf("HoursRemaining = (%v, %v), want (5, true)", hrs, ok)
		}
		if _, ok := (Usage{Balance: 10, RateHourly: 0}).HoursRemaining(); ok {
			t.Fatal("expected ok=false when RateHourly is 0")
		}
	})

	t.Run("missing field fails", func(t *testing.T) {
		raw := "Current balance: 12.50 compute units\nUsage rate: 2.50/hr\n"
		if _, err := ParseUsage(raw); err == nil {
			t.Fatal("expected error when active assignments is missing")
		}
	})
}

func TestParseWhoami(t *testing.T) {
	t.Run("normal account", func(t *testing.T) {
		raw := "Auth provider: oauth\nEmail: dev@example.com\nExpires in: 55m\n"
		got, err := ParseWhoami(raw)
		if err != nil {
			t.Fatalf("ParseWhoami returned unexpected error: %v", err)
		}
		want := Account{Provider: "oauth", Email: "dev@example.com", ExpiresIn: "55m"}
		if got != want {
			t.Fatalf("ParseWhoami = %+v, want %+v", got, want)
		}
	})

	t.Run("unavailable email cleared", func(t *testing.T) {
		raw := "Auth provider: adc\nEmail: <unavailable: token has no userinfo.email scope>\n"
		got, err := ParseWhoami(raw)
		if err != nil {
			t.Fatalf("ParseWhoami returned unexpected error: %v", err)
		}
		if got.Email != "" || got.Provider != "adc" {
			t.Fatalf("ParseWhoami = %+v", got)
		}
	})

	t.Run("missing provider and email fails", func(t *testing.T) {
		if _, err := ParseWhoami("Expires in: 10m\n"); err == nil {
			t.Fatal("expected error when both auth provider and email are missing")
		}
	})
}

func TestLooksLikeAuthPrompt(t *testing.T) {
	cases := []string{
		"To authorize colab-cli, visit the URL",
		"Enter the authorization code: ",
		"No valid default credentials found",
		"error: INVALID_GRANT",
		"Token has been expired or revoked.",
	}
	for _, c := range cases {
		if !LooksLikeAuthPrompt(c) {
			t.Errorf("LooksLikeAuthPrompt(%q) = false, want true", c)
		}
	}
	if LooksLikeAuthPrompt("Current balance: 1.00 compute units") {
		t.Error("LooksLikeAuthPrompt matched non-auth output")
	}
}

func TestConnectURL(t *testing.T) {
	if got := ConnectURL(""); got != "" {
		t.Fatalf("ConnectURL(\"\") = %q, want empty", got)
	}
	want := "https://colab.research.google.com/notebooks/empty.ipynb?dbu=%2Ftun%2Fm%2Fm-s-123#datalabBackendUrl=https://colab.research.google.com/tun/m/m-s-123"
	if got := ConnectURL("m-s-123"); got != want {
		t.Fatalf("ConnectURL = %q, want %q", got, want)
	}
}

func TestBuildCreateArgs(t *testing.T) {
	cases := []struct {
		name string
		opts CreateOpts
		want []string
	}{
		{
			name: "cpu standard",
			opts: CreateOpts{Name: "cpu1", Variant: VariantDefault, Accelerator: AcceleratorNone},
			want: []string{"new", "-s", "cpu1"},
		},
		{
			name: "cpu high mem",
			opts: CreateOpts{Variant: VariantDefault, Accelerator: AcceleratorNone, HighMem: true},
			want: []string{"new", "--high-mem"},
		},
		{
			name: "gpu t4 high mem",
			opts: CreateOpts{Name: "run1", Variant: VariantGPU, Accelerator: AcceleratorT4, HighMem: true},
			want: []string{"new", "-s", "run1", "--gpu", "T4", "--high-mem"},
		},
		{
			name: "gpu l4 skips high mem",
			opts: CreateOpts{Variant: VariantGPU, Accelerator: "l4", HighMem: true},
			want: []string{"new", "--gpu", "L4"},
		},
		{
			name: "tpu v5e1 skips high mem",
			opts: CreateOpts{Name: "tpu1", Variant: VariantTPU, Accelerator: AcceleratorV5E1, HighMem: true},
			want: []string{"new", "-s", "tpu1", "--tpu", "V5E1"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildCreateArgs(tc.opts)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("BuildCreateArgs(%+v) = %v, want %v", tc.opts, got, tc.want)
			}
		})
	}
}

func TestBuildTailArgsAndValidateRemotePath(t *testing.T) {
	got := BuildTailArgs("s1", "/content/my logs/debug.log")
	want := []string{"ssh", "-s", "s1", "--", "tail", "-n", "100", "-F", "--", "/content/my logs/debug.log"}
	if !slices.Equal(got, want) {
		t.Fatalf("BuildTailArgs = %v, want %v", got, want)
	}

	if err := ValidateRemotePath("/content/debug.log"); err != nil {
		t.Fatalf("unexpected error for valid path: %v", err)
	}
	for _, bad := range []string{"", "   ", "/content/a\nb", "/content/a\rb", "/content/a\x00b"} {
		if err := ValidateRemotePath(bad); err == nil {
			t.Errorf("ValidateRemotePath(%q) = nil, want error", bad)
		}
	}
}
