package tui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
)

type tailCall struct {
	session    string
	remotePath string
	ctx        context.Context
	ch         chan cli.TailEvent
}

type mockBackend struct {
	mu          sync.Mutex
	sessions    []cli.Session
	sessionsErr error
	usage       cli.Usage
	usageErr    error
	account     cli.Account
	whoamiErr   error
	createErr   error
	created     []cli.CreateOpts
	stopErr     error
	stopped     []string
	tailErr     error
	tails       []tailCall
}

func (b *mockBackend) ListSessions(context.Context) ([]cli.Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessionsErr != nil {
		return nil, b.sessionsErr
	}
	out := make([]cli.Session, len(b.sessions))
	copy(out, b.sessions)
	return out, nil
}

func (b *mockBackend) GetUsage(context.Context) (cli.Usage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.usage, b.usageErr
}

func (b *mockBackend) Whoami(context.Context) (cli.Account, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.account, b.whoamiErr
}

func (b *mockBackend) CreateSession(_ context.Context, opts cli.CreateOpts) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.created = append(b.created, opts)
	return b.createErr
}

func (b *mockBackend) StopSession(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopped = append(b.stopped, name)
	return b.stopErr
}

func (b *mockBackend) SSHCommand(string) (*exec.Cmd, error) {
	return exec.Command("true"), nil
}

func (b *mockBackend) LoginCommand() (*exec.Cmd, error) {
	return exec.Command("true"), nil
}

func (b *mockBackend) StartTail(ctx context.Context, session, remotePath string) (<-chan cli.TailEvent, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tailErr != nil {
		return nil, b.tailErr
	}
	ch := make(chan cli.TailEvent, 8)
	b.tails = append(b.tails, tailCall{
		session:    session,
		remotePath: remotePath,
		ctx:        ctx,
		ch:         ch,
	})
	return ch, nil
}

type mockLocal struct {
	sessions    map[string]local.SessionMeta
	sessionsErr error
	history     map[string][]string
	historyErr  error
}

func (l *mockLocal) ReadSessions() (map[string]local.SessionMeta, error) {
	if l.sessionsErr != nil {
		return nil, l.sessionsErr
	}
	return l.sessions, nil
}

func (l *mockLocal) ReadHistoryLines(session string, _ int) ([]string, error) {
	if l.historyErr != nil {
		return nil, l.historyErr
	}
	return l.history[session], nil
}

func newTestModel(backend *mockBackend, reader *mockLocal) Model {
	fixedNow := time.Date(2026, 12, 23, 3, 0, 0, 0, time.UTC)
	m := NewModel(Deps{
		Backend: backend,
		Local:   reader,
		Now:     func() time.Time { return fixedNow },
	})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	return next.(Model)
}

func loadInitial(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = updateModel(t, m, m.fetchSessionsCmd(m.sessionReqGen)())
	m, _ = updateModel(t, m, m.fetchUsageCmd(m.usageReqGen)())
	m, _ = updateModel(t, m, m.fetchIdentityCmd(m.identityGen)())
	return m
}

func updateModel(t *testing.T, m Model, msg tea.Msg) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m, _ = updateModel(t, m, keyRune(r))
	}
	return m
}

func clearInput(t *testing.T, m Model, n int) Model {
	t.Helper()
	for range n {
		m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	return m
}

func renderPlain(m Model) string {
	return local.StripANSI(m.View().Content)
}

func assertContainsAll(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain %q\n--- output ---\n%s", want, got)
		}
	}
}

func TestInitialLoadRendersDashboard(t *testing.T) {
	backend := &mockBackend{
		account: cli.Account{Email: "user@example.com"},
		usage:   cli.Usage{Balance: 42.5, RateHourly: 2.5},
		sessions: []cli.Session{
			{
				Name:         "train-gpu",
				Endpoint:     "m-s-tracked",
				Accelerator:  cli.AcceleratorT4,
				Variant:      cli.VariantGPU,
				MachineShape: cli.ShapeStandard,
			},
			{
				Name:         "",
				Endpoint:     "m-s-orphan",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
		},
	}
	reader := &mockLocal{
		sessions: map[string]local.SessionMeta{
			"train-gpu": {
				Name:     "train-gpu",
				Endpoint: "m-s-tracked",
				Running:  "epoch 3",
				LastExecution: &local.LastExecution{
					File:      "train.ipynb",
					Cell:      "cell-2",
					Timestamp: "2026-12-23T02:55:00Z",
				},
			},
		},
	}

	m := loadInitial(t, newTestModel(backend, reader))
	assertContainsAll(t, renderPlain(m),
		"user@example.com",
		"42.50 CU",
		"2.50 CU/hr",
		"~17h left",
		"train-gpu",
		"[?]",
		"ORPHAN",
		"BUSY (epoch 3)",
		"train.ipynb",
		"cell-2",
	)
}

func TestAuthAndInstallBanners(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{
			name: "not authenticated",
			err:  cli.ErrNotAuthenticated,
			want: []string{"Not signed in", "press a to run colab login"},
		},
		{
			name: "not installed",
			err:  cli.ErrNotInstalled,
			want: []string{"colab CLI not found on PATH", "colab CLI missing"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			backend := &mockBackend{
				sessionsErr: tc.err,
				usageErr:    tc.err,
				whoamiErr:   tc.err,
			}
			m := loadInitial(t, newTestModel(backend, &mockLocal{}))
			assertContainsAll(t, renderPlain(m), tc.want...)
		})
	}
}

func TestCreateSessionModalFlow(t *testing.T) {
	backend := &mockBackend{
		sessions: []cli.Session{
			{
				Name:         "existing",
				Endpoint:     "m-s-existing",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
		},
	}
	m := loadInitial(t, newTestModel(backend, &mockLocal{}))

	m, _ = updateModel(t, m, keyRune('n'))
	if m.modal != modalNew {
		t.Fatalf("expected modalNew, got %v", m.modal)
	}

	m = typeText(t, m, "existing")
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.modal != modalNew || !strings.Contains(m.newModal.errText, "already exists") {
		t.Fatalf("expected duplicate name rejection, modal=%v err=%q", m.modal, m.newModal.errText)
	}
	if len(m.pending) != 0 {
		t.Fatalf("expected no pending row on duplicate name, got %d", len(m.pending))
	}

	m = clearInput(t, m, len("existing"))
	m = typeText(t, m, "fresh-run")
	m, createBatch := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if createBatch == nil || m.modal != modalNone || len(m.pending) != 1 {
		t.Fatalf("expected non-blocking provisioning row, modal=%v pending=%d cmd=%v", m.modal, len(m.pending), createBatch != nil)
	}
	assertContainsAll(t, renderPlain(m), "fresh-run", "Provisioning...")

	pendingID := m.pending[0].PendingID
	opts := cli.CreateOpts{Name: "fresh-run", Variant: cli.VariantDefault, Accelerator: cli.AcceleratorNone}
	createdMsg := m.createSessionCmd(pendingID, opts)()
	if len(backend.created) != 1 || backend.created[0].Name != "fresh-run" {
		t.Fatalf("expected CreateSession call for fresh-run, got %+v", backend.created)
	}

	prevSessionGen, prevUsageGen := m.sessionReqGen, m.usageReqGen
	m, refreshCmd := updateModel(t, m, createdMsg)
	if len(m.pending) != 0 {
		t.Fatalf("expected pending list cleared, got %d", len(m.pending))
	}
	if !m.sessionsRefreshing || !m.usageRefreshing || m.sessionReqGen <= prevSessionGen || m.usageReqGen <= prevUsageGen {
		t.Fatalf("expected refresh started after sessionCreatedMsg: sessionsRefreshing=%v usageRefreshing=%v gens=%d->%d/%d->%d",
			m.sessionsRefreshing, m.usageRefreshing, prevSessionGen, m.sessionReqGen, prevUsageGen, m.usageReqGen)
	}
	if refreshCmd == nil {
		t.Fatal("expected non-nil refresh batch command")
	}
	if _, ok := refreshCmd().(tea.BatchMsg); !ok {
		t.Fatalf("expected tea.BatchMsg containing refresh command, got %T", refreshCmd())
	}
}

func TestStopSessionFlow(t *testing.T) {
	backend := &mockBackend{
		sessions: []cli.Session{
			{
				Name:         "alpha",
				Endpoint:     "m-s-alpha",
				Accelerator:  cli.AcceleratorT4,
				Variant:      cli.VariantGPU,
				MachineShape: cli.ShapeStandard,
			},
			{
				Name:         "",
				Endpoint:     "m-s-orphan",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
		},
	}
	m := loadInitial(t, newTestModel(backend, &mockLocal{}))

	// tracked session sorts before orphan, so row 0 is "alpha"
	m, _ = updateModel(t, m, keyRune('d'))
	if m.modal != modalConfirm || m.confirm.target.Name != "alpha" {
		t.Fatalf("expected confirm modal for alpha, modal=%v target=%q", m.modal, m.confirm.target.Name)
	}

	target := m.confirm.target
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, stopBatch := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if stopBatch == nil || m.modal != modalNone || !m.stopping["m-s-alpha"] {
		t.Fatalf("expected stopping state for alpha, modal=%v stopping=%v cmd=%v", m.modal, m.stopping, stopBatch != nil)
	}
	assertContainsAll(t, renderPlain(m), "Stopping...")

	stoppedMsg := m.stopSessionCmd(target)()
	if len(backend.stopped) != 1 || backend.stopped[0] != "alpha" {
		t.Fatalf("expected StopSession call for alpha, got %+v", backend.stopped)
	}

	prevSessionGen, prevUsageGen := m.sessionReqGen, m.usageReqGen
	m, refreshCmd := updateModel(t, m, stoppedMsg)
	if len(m.stopping) != 0 {
		t.Fatalf("expected stopping map cleared, got %v", m.stopping)
	}
	if !m.sessionsRefreshing || !m.usageRefreshing || m.sessionReqGen <= prevSessionGen || m.usageReqGen <= prevUsageGen {
		t.Fatalf("expected refresh started after sessionStoppedMsg")
	}
	if refreshCmd == nil {
		t.Fatal("expected non-nil refresh command after stop")
	}

	// only the orphan row remains selected
	if row, ok := m.selectedRow(); !ok || !row.IsOrphan() {
		t.Fatalf("expected orphan row selected, got ok=%v row=%+v", ok, row)
	}
	m, _ = updateModel(t, m, keyRune('d'))
	if m.modal != modalNone {
		t.Fatalf("expected confirm modal not to open for orphan, got %v", m.modal)
	}
	if m.toastLevel != toastWarn || !strings.Contains(m.toastText, "browser") || !strings.Contains(m.toastText, "o") {
		t.Fatalf("expected orphan stop refusal toast mentioning browser and o, got level=%v text=%q", m.toastLevel, m.toastText)
	}
}

func TestLogsViewFlow(t *testing.T) {
	backend := &mockBackend{
		sessions: []cli.Session{
			{
				Name:         "alpha",
				Endpoint:     "m-s-alpha",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
			{
				Name:         "",
				Endpoint:     "m-s-orphan",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
		},
	}
	reader := &mockLocal{
		history: map[string][]string{
			"alpha": {"hist-line-1", "hist-line-2"},
		},
	}
	m := loadInitial(t, newTestModel(backend, reader))

	// refuse orphan row
	m, _ = updateModel(t, m, keyRune('j'))
	m, _ = updateModel(t, m, keyRune('l'))
	if m.view != viewDashboard || !strings.Contains(m.toastText, "tracked session") {
		t.Fatalf("expected orphan logs refusal toast, view=%v toast=%q", m.view, m.toastText)
	}

	// open logs for tracked row and load history
	m, _ = updateModel(t, m, keyRune('k'))
	m, histCmd := updateModel(t, m, keyRune('l'))
	if m.view != viewLogs || m.logs.tab != logTabHistory || histCmd == nil {
		t.Fatalf("expected logs history view, view=%v tab=%v cmd=%v", m.view, m.logs.tab, histCmd != nil)
	}
	m, _ = updateModel(t, m, histCmd())
	assertContainsAll(t, renderPlain(m), "hist-line-1", "hist-line-2")

	// switch to Live Tail and stream an event
	m, tailCmd := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if m.logs.tab != logTabLive || tailCmd == nil {
		t.Fatalf("expected Live Tail tab and start cmd, tab=%v cmd=%v", m.logs.tab, tailCmd != nil)
	}
	startMsg := tailCmd()
	if len(backend.tails) != 1 || backend.tails[0].remotePath != cli.DefaultRemoteLogPath {
		t.Fatalf("expected initial tail on %s, got %+v", cli.DefaultRemoteLogPath, backend.tails)
	}
	firstTail := backend.tails[0]

	m, waitCmd := updateModel(t, m, startMsg)
	firstTail.ch <- cli.TailEvent{Line: "epoch 1 loss=0.42"}
	m, _ = updateModel(t, m, waitCmd())
	assertContainsAll(t, renderPlain(m), "epoch 1 loss=0.42")

	// reject blank remote path without canceling active tail
	m, _ = updateModel(t, m, keyRune('p'))
	m = clearInput(t, m, len(cli.DefaultRemoteLogPath))
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.logs.editingPath || m.toastLevel != toastError {
		t.Fatalf("expected invalid path error, editing=%v toastLevel=%v toast=%q", m.logs.editingPath, m.toastLevel, m.toastText)
	}
	if firstTail.ctx.Err() != nil {
		t.Fatalf("expected active tail not canceled on invalid path, got %v", firstTail.ctx.Err())
	}

	// apply valid remote path: cancels old tail and starts new tail
	m = typeText(t, m, "/content/train.log")
	m, tailCmd2 := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.logs.editingPath || m.logs.remotePath != "/content/train.log" || tailCmd2 == nil {
		t.Fatalf("expected new path applied, editing=%v path=%q cmd=%v", m.logs.editingPath, m.logs.remotePath, tailCmd2 != nil)
	}
	if !errors.Is(firstTail.ctx.Err(), context.Canceled) {
		t.Fatalf("expected previous tail canceled, got %v", firstTail.ctx.Err())
	}
	startMsg2 := tailCmd2()
	if len(backend.tails) != 2 || backend.tails[1].remotePath != "/content/train.log" {
		t.Fatalf("expected second tail on /content/train.log, got %+v", backend.tails)
	}
	secondTail := backend.tails[1]
	m, _ = updateModel(t, m, startMsg2)

	// esc closes logs and cancels the active tail
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.view != viewDashboard {
		t.Fatalf("expected dashboard view after Esc, got %v", m.view)
	}
	if !errors.Is(secondTail.ctx.Err(), context.Canceled) {
		t.Fatalf("expected active tail canceled on Esc, got %v", secondTail.ctx.Err())
	}
}

func startDeferredQuitFixture(t *testing.T) (Model, string, tailCall) {
	t.Helper()
	backend := &mockBackend{
		sessions: []cli.Session{
			{Name: "alpha", Endpoint: "m-s-alpha", Variant: cli.VariantDefault, Accelerator: cli.AcceleratorNone, MachineShape: cli.ShapeStandard},
			{Name: "gamma", Endpoint: "m-s-gamma", Variant: cli.VariantDefault, Accelerator: cli.AcceleratorNone, MachineShape: cli.ShapeStandard},
		},
	}
	m := loadInitial(t, newTestModel(backend, &mockLocal{}))

	// start pending stop on alpha
	m, _ = updateModel(t, m, keyRune('d'))
	m, _ = updateModel(t, m, keyRune('y'))

	// start pending create for beta
	m, _ = updateModel(t, m, keyRune('n'))
	m = typeText(t, m, "beta")
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	var pendingID string
	for _, p := range m.pending {
		pendingID = p.PendingID
	}

	// open live tail on still-tracked gamma (row 1 between stopping alpha and provisioning beta)
	m, _ = updateModel(t, m, keyRune('k'))
	m, _ = updateModel(t, m, keyRune('l'))
	m, tailCmd := updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m, _ = updateModel(t, m, tailCmd())
	return m, pendingID, backend.tails[0]
}

func TestDeferredQuit(t *testing.T) {
	t.Run("q waits for mutations then exits", func(t *testing.T) {
		m, pendingID, tail := startDeferredQuitFixture(t)

		m, quitCmd := updateModel(t, m, keyRune('q'))
		if !m.quitting || m.view != viewDashboard {
			t.Fatalf("expected deferred quit on dashboard, quitting=%v view=%v", m.quitting, m.view)
		}
		if !errors.Is(tail.ctx.Err(), context.Canceled) {
			t.Fatalf("expected active tail canceled on q, got %v", tail.ctx.Err())
		}
		if quitCmd == nil {
			t.Fatal("expected toast command while waiting for mutations")
		}

		// finish only the stop mutation; create is still pending
		m, midCmd := updateModel(t, m, sessionStoppedMsg{target: SessionRow{Name: "alpha", Endpoint: "m-s-alpha"}})
		if !m.quitting || midCmd == nil {
			t.Fatalf("expected model to keep waiting for remaining mutation, quitting=%v cmd=%v", m.quitting, midCmd != nil)
		}

		// finish the last pending mutation; now it should emit tea.Quit
		_, finalCmd := updateModel(t, m, sessionCreatedMsg{pendingID: pendingID, name: "beta"})
		if finalCmd == nil {
			t.Fatal("expected tea.Quit command after last mutation finished")
		}
		if _, ok := finalCmd().(tea.QuitMsg); !ok {
			t.Fatalf("expected tea.QuitMsg, got %T", finalCmd())
		}
	})

	t.Run("second ctrl+c forces quit", func(t *testing.T) {
		m, _, tail := startDeferredQuitFixture(t)
		ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

		m, _ = updateModel(t, m, ctrlC)
		if !m.quitting || !errors.Is(tail.ctx.Err(), context.Canceled) {
			t.Fatalf("expected first ctrl+c to defer quit and cancel tail, quitting=%v ctxErr=%v", m.quitting, tail.ctx.Err())
		}

		_, forceCmd := updateModel(t, m, ctrlC)
		if forceCmd == nil {
			t.Fatal("expected tea.Quit command on second ctrl+c")
		}
		if _, ok := forceCmd().(tea.QuitMsg); !ok {
			t.Fatalf("expected tea.QuitMsg on second ctrl+c, got %T", forceCmd())
		}
	})
}

func TestNarrowRenderAndHitTestTableRow(t *testing.T) {
	backend := &mockBackend{
		account: cli.Account{Email: "user@example.com"},
		usage:   cli.Usage{Balance: 12.0, RateHourly: 1.5},
		sessions: []cli.Session{
			{
				Name:         "alpha-very-long-session-name",
				Endpoint:     "m-s-alpha",
				Accelerator:  cli.AcceleratorT4,
				Variant:      cli.VariantGPU,
				MachineShape: cli.ShapeHighRAM,
			},
			{
				Name:         "beta",
				Endpoint:     "m-s-beta",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
			{
				Name:         "",
				Endpoint:     "m-s-orphan",
				Accelerator:  cli.AcceleratorNone,
				Variant:      cli.VariantDefault,
				MachineShape: cli.ShapeStandard,
			},
		},
	}
	reader := &mockLocal{
		sessions: map[string]local.SessionMeta{
			"alpha-very-long-session-name": {
				Name:          "alpha-very-long-session-name",
				Endpoint:      "m-s-alpha",
				Running:       "training-step-99",
				LastExecution: &local.LastExecution{File: "very_long_notebook.ipynb", Cell: "cell-42"},
			},
		},
	}

	m := newTestModel(backend, reader)
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 40, Height: 24})
	m = loadInitial(t, m)

	plainLines := strings.Split(renderPlain(m), "\n")
	lm := m.computeLayout()

	// locate the table box directly below the header box
	headerH := lipgloss.Height(m.renderHeader(40))
	tableStart := headerH
	tableEnd := headerH + lm.tableHeight
	if tableEnd > len(plainLines) {
		t.Fatalf("rendered output shorter than layout: lines=%d tableEnd=%d", len(plainLines), tableEnd)
	}

	for y := tableStart; y < tableEnd; y++ {
		if w := lipgloss.Width(plainLines[y]); w != 40 {
			t.Errorf("table line y=%d width=%d, want 40: %q", y, w, plainLines[y])
		}
	}

	// each session must occupy exactly one line inside the table body
	rowMarkers := []string{"alpha-very-long", "beta", "[?]"}
	foundRows := 0
	for y := lm.tableFirstY; y < tableEnd-1; y++ {
		inner := strings.TrimSpace(strings.Trim(plainLines[y], "│"))
		if inner == "" {
			continue
		}
		if foundRows >= len(rowMarkers) {
			t.Fatalf("unexpected extra wrapped row at y=%d: %q", y, plainLines[y])
		}
		if !strings.Contains(plainLines[y], rowMarkers[foundRows]) {
			t.Fatalf("row %d at y=%d missing %q: %q", foundRows, y, rowMarkers[foundRows], plainLines[y])
		}
		idx, ok := m.hitTestTableRow(5, y)
		if !ok || idx != foundRows {
			t.Fatalf("hitTestTableRow(5, %d) = (%d, %v), want (%d, true)", y, idx, ok, foundRows)
		}
		foundRows++
	}
	if foundRows != len(rowMarkers) {
		t.Fatalf("found %d rendered table rows, want %d", foundRows, len(rowMarkers))
	}

	if _, ok := m.hitTestTableRow(5, lm.tableFirstY-1); ok {
		t.Error("expected separator row not to hit-test as a session row")
	}
	if _, ok := m.hitTestTableRow(5, lm.tableFirstY+len(m.rows)); ok {
		t.Error("expected blank line below rows not to hit-test as a session row")
	}
	if _, ok := m.hitTestTableRow(lm.tableWidth, lm.tableFirstY); ok {
		t.Error("expected X outside tableWidth not to hit-test")
	}
}
