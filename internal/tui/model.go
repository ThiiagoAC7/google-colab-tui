package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
)

const (
	activePollInterval = 30 * time.Second
	idlePollInterval   = 60 * time.Second
	uiTickInterval     = time.Second
	toastDuration      = 4 * time.Second
	readTimeout        = 25 * time.Second
	createTimeout      = 2 * time.Minute
	stopTimeout        = 30 * time.Second
)

type Deps struct {
	Backend       Backend
	Local         LocalReader
	Now           func() time.Time
	ExecProcess   func(cmd *exec.Cmd, cb tea.ExecCallback) tea.Cmd
	OpenURL       func(rawURL string) error
	CopyClipboard func(text string) tea.Cmd
}

type Model struct {
	deps    Deps
	styles  uiStyles
	spinner spinner.Model

	width  int
	height int

	view       viewMode
	showDetail bool
	modal      modalKind
	newModal   newSessionModal
	confirm    confirmModal
	logs       logViewState

	loading            bool
	sessionsRefreshing bool
	usageRefreshing    bool
	identityLoading    bool

	account       cli.Account
	identityKnown bool
	authErr       error

	usage          cli.Usage
	usageLoaded    bool
	usageErr       error
	sessionsLoaded bool
	lastSyncedAt   time.Time

	lastSessions []cli.Session
	lastLocal    map[string]local.SessionMeta

	rows          []SessionRow
	pending       []SessionRow
	nextPendingID int
	stopping      map[string]bool
	selected      int
	selectedKey   string

	execActive bool
	quitting   bool

	pollGen       int
	sessionReqGen int
	usageReqGen   int
	identityGen   int

	toastText  string
	toastLevel toastLevel
	toastGen   int
}

func NewModel(deps Deps) Model {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.ExecProcess == nil {
		deps.ExecProcess = tea.ExecProcess
	}
	if deps.OpenURL == nil {
		deps.OpenURL = openBrowserURL
	}
	if deps.CopyClipboard == nil {
		deps.CopyClipboard = copyToClipboardCmd
	}

	sp := spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(lipgloss.NewStyle().Foreground(lipgloss.BrightCyan)),
	)

	return Model{
		deps:               deps,
		styles:             defaultStyles(),
		spinner:            sp,
		view:               viewDashboard,
		showDetail:         true,
		loading:            true,
		sessionsRefreshing: true,
		usageRefreshing:    true,
		identityLoading:    true,
		lastLocal:          map[string]local.SessionMeta{},
		stopping:           map[string]bool{},
		logs:               newLogViewState(""),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.fetchSessionsCmd(m.sessionReqGen),
		m.fetchUsageCmd(m.usageReqGen),
		m.fetchIdentityCmd(m.identityGen),
		m.spinner.Tick,
		scheduleUITick(),
	)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		if m.view == viewLogs {
			m.syncLogViewportSize()
		}
		return m, nil

	case spinner.TickMsg:
		if !m.needsSpinner() {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case uiTickMsg:
		return m, scheduleUITick()

	case sessionsLoadedMsg:
		return m.handleSessionsLoaded(msg)

	case usageLoadedMsg:
		return m.handleUsageLoaded(msg)

	case identityLoadedMsg:
		return m.handleIdentityLoaded(msg)

	case pollTickMsg:
		if msg.gen != m.pollGen || m.quitting {
			return m, nil
		}
		if m.modal != modalNone || m.execActive || m.sessionsRefreshing {
			return m, m.schedulePoll()
		}
		return m, tea.Batch(m.startRefreshCmd(), m.spinner.Tick)

	case toastClearMsg:
		if msg.gen == m.toastGen {
			m.toastText = ""
			if m.view == viewLogs {
				m.syncLogViewportSize()
			}
		}
		return m, nil

	case sessionCreatedMsg:
		return m.handleSessionCreated(msg)

	case sessionStoppedMsg:
		return m.handleSessionStopped(msg)

	case sshFinishedMsg:
		return m.handleSSHFinished(msg)

	case loginFinishedMsg:
		return m.handleLoginFinished(msg)

	case urlOpenedMsg:
		if msg.err != nil {
			return m, m.setToast(toastError, msg.err.Error())
		}
		return m, m.setToast(toastInfo, "opened connect URL in browser")

	case historyLoadedMsg:
		return m.handleHistoryLoaded(msg)

	case tailStartedMsg:
		return m.handleTailStarted(msg)

	case tailEventMsg:
		return m.handleTailEvent(msg)

	case tea.MouseWheelMsg:
		if m.modal != modalNone {
			return m, nil
		}
		if m.view == viewLogs {
			var cmd tea.Cmd
			m.logs.viewport, cmd = m.logs.viewport.Update(msg)
			m.logs.follow = m.logs.viewport.AtBottom()
			return m, cmd
		}
		switch msg.Button {
		case tea.MouseWheelUp:
			m.moveSelection(-1)
		case tea.MouseWheelDown:
			m.moveSelection(1)
		}
		return m, nil

	case tea.MouseClickMsg:
		if m.view != viewDashboard || m.modal != modalNone || msg.Button != tea.MouseLeft {
			return m, nil
		}
		if idx, ok := m.hitTestTableRow(msg.X, msg.Y); ok {
			m.selectIndex(idx)
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m Model) handleSessionsLoaded(msg sessionsLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.sessionReqGen {
		return m, nil
	}
	m.loading = false
	m.sessionsRefreshing = false

	var cmds []tea.Cmd
	if msg.err != nil {
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		} else {
			cmds = append(cmds, m.setToast(toastError, msg.err.Error()))
		}
	} else {
		m.authErr = nil
		m.sessionsLoaded = true
		m.lastSyncedAt = msg.syncedAt
		m.lastSessions = msg.sessions
		m.lastLocal = maps.Clone(msg.local)
		if m.lastLocal == nil {
			m.lastLocal = map[string]local.SessionMeta{}
		}
		m.rebuildRows()
	}

	if !m.quitting && !m.execActive {
		cmds = append(cmds, m.schedulePoll())
	}
	if m.needsSpinner() {
		cmds = append(cmds, m.spinner.Tick)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleUsageLoaded(msg usageLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.usageReqGen {
		return m, nil
	}
	m.usageRefreshing = false

	if msg.err != nil {
		m.usageLoaded = false
		m.usage = cli.Usage{}
		m.usageErr = msg.err
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		}
		return m, nil
	}
	m.usage = msg.usage
	m.usageLoaded = true
	m.usageErr = nil
	return m, nil
}

func (m Model) handleIdentityLoaded(msg identityLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.identityGen {
		return m, nil
	}
	m.identityLoading = false

	if msg.err != nil {
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		}
		return m, nil
	}
	m.account = msg.account
	m.identityKnown = true
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.stopTail()
		if m.execActive || !m.hasPendingMutations() || m.quitting {
			return m, tea.Quit
		}
		return m.beginDeferredQuit()
	}
	if m.execActive {
		return m, nil
	}

	switch m.modal {
	case modalNew:
		return m.updateNewModal(msg)
	case modalConfirm:
		return m.updateConfirmModal(msg)
	case modalHelp:
		if msg.String() == "esc" || msg.String() == "?" || msg.String() == "q" {
			m.modal = modalNone
		}
		return m, nil
	}

	if m.view == viewLogs {
		if msg.String() == "q" && !m.logs.editingPath {
			m.stopTail()
			if m.hasPendingMutations() {
				m.view = viewDashboard
				return m.beginDeferredQuit()
			}
			return m, tea.Quit
		}
		return m.updateLogsKey(msg)
	}

	switch msg.String() {
	case "q":
		m.stopTail()
		if m.hasPendingMutations() {
			return m.beginDeferredQuit()
		}
		return m, tea.Quit
	case "?":
		m.modal = modalHelp
		return m, nil
	case "j", "down":
		m.moveSelection(1)
		return m, nil
	case "k", "up":
		m.moveSelection(-1)
		return m, nil
	case "g":
		if len(m.rows) > 0 {
			m.selectIndex(0)
		}
		return m, nil
	case "G":
		if len(m.rows) > 0 {
			m.selectIndex(len(m.rows) - 1)
		}
		return m, nil
	case "i":
		m.showDetail = !m.showDetail
		return m, nil
	case "l":
		if m.quitting {
			return m, nil
		}
		return m.openLogsView()
	case "r":
		if m.quitting || m.sessionsRefreshing {
			return m, nil
		}
		m.pollGen++
		cmds := []tea.Cmd{m.startRefreshCmd(), m.spinner.Tick}
		if !m.identityKnown || m.authErr != nil {
			m.identityGen++
			m.identityLoading = true
			cmds = append(cmds, m.fetchIdentityCmd(m.identityGen))
		}
		return m, tea.Batch(cmds...)
	case "n":
		if m.quitting {
			return m, nil
		}
		if !m.sessionsLoaded {
			return m, m.setToast(toastWarn, "wait for sessions to load before creating")
		}
		m.newModal = initNewSessionModal()
		m.modal = modalNew
		return m, m.newModal.nameInput.Focus()
	case "d", "x":
		if m.quitting {
			return m, nil
		}
		return m.openStopModal()
	case "s", "enter":
		if m.quitting {
			return m, nil
		}
		return m.startSSH()
	case "o":
		return m.triggerOpenURL()
	case "c":
		return m.triggerCopyURL()
	case "a":
		if m.quitting {
			return m, nil
		}
		return m.triggerLogin()
	}
	return m, nil
}

func (m Model) hasPendingMutations() bool {
	return len(m.pending) > 0 || len(m.stopping) > 0
}

func (m Model) beginDeferredQuit() (tea.Model, tea.Cmd) {
	m.quitting = true
	m.modal = modalNone
	m.pollGen++
	return m, m.setToast(toastWarn, "finishing pending session changes before exit...")
}

func (m *Model) startRefreshCmd() tea.Cmd {
	m.sessionReqGen++
	m.usageReqGen++
	m.sessionsRefreshing = true
	m.usageRefreshing = true
	return tea.Batch(m.fetchSessionsCmd(m.sessionReqGen), m.fetchUsageCmd(m.usageReqGen))
}

func (m *Model) rebuildRows() {
	m.rows = buildRows(m.lastSessions, m.lastLocal, m.pending, m.stopping)
	m.reconcileSelection()
}

func (m *Model) moveSelection(delta int) {
	if len(m.rows) == 0 {
		m.selected = 0
		m.selectedKey = ""
		return
	}
	next := m.selected + delta
	if next < 0 {
		next = 0
	}
	if next >= len(m.rows) {
		next = len(m.rows) - 1
	}
	m.selectIndex(next)
}

func (m *Model) selectIndex(idx int) {
	if idx < 0 || idx >= len(m.rows) {
		return
	}
	m.selected = idx
	m.selectedKey = m.rows[idx].SelectionKey()
}

func (m *Model) reconcileSelection() {
	if len(m.rows) == 0 {
		m.selected = 0
		m.selectedKey = ""
		return
	}
	if m.selectedKey != "" {
		for i, r := range m.rows {
			if r.SelectionKey() == m.selectedKey {
				m.selected = i
				return
			}
		}
	}
	if m.selected >= len(m.rows) {
		m.selected = len(m.rows) - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
	m.selectedKey = m.rows[m.selected].SelectionKey()
}

func (m Model) selectedRow() (SessionRow, bool) {
	if m.selected < 0 || m.selected >= len(m.rows) {
		return SessionRow{}, false
	}
	return m.rows[m.selected], true
}

func (m Model) needsSpinner() bool {
	if m.loading || m.sessionsRefreshing || m.usageRefreshing || m.hasPendingMutations() {
		return true
	}
	for _, r := range m.rows {
		if r.Kind == RowProvisioning || r.Kind == RowStopping {
			return true
		}
	}
	return false
}

func (m Model) pollInterval() time.Duration {
	if len(m.rows) > 0 || m.hasPendingMutations() {
		return activePollInterval
	}
	return idlePollInterval
}

func (m *Model) schedulePoll() tea.Cmd {
	m.pollGen++
	gen := m.pollGen
	return tea.Tick(m.pollInterval(), func(time.Time) tea.Msg {
		return pollTickMsg{gen: gen}
	})
}

func scheduleUITick() tea.Cmd {
	return tea.Tick(uiTickInterval, func(t time.Time) tea.Msg {
		return uiTickMsg(t)
	})
}

func (m *Model) setToast(level toastLevel, text string) tea.Cmd {
	m.toastGen++
	gen := m.toastGen
	m.toastLevel = level
	m.toastText = text
	if m.view == viewLogs {
		m.syncLogViewportSize()
	}
	return tea.Tick(toastDuration, func(time.Time) tea.Msg {
		return toastClearMsg{gen: gen}
	})
}

func (m Model) fetchSessionsCmd(gen int) tea.Cmd {
	backend := m.deps.Backend
	reader := m.deps.Local
	nowFn := m.deps.Now

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()

		sessions, err := backend.ListSessions(ctx)
		if err != nil {
			return sessionsLoadedMsg{gen: gen, err: err}
		}

		var meta map[string]local.SessionMeta
		if reader != nil {
			meta, err = reader.ReadSessions()
			if err != nil {
				return sessionsLoadedMsg{gen: gen, err: fmt.Errorf("read local sessions: %w", err)}
			}
		}

		return sessionsLoadedMsg{
			gen:      gen,
			sessions: sessions,
			local:    meta,
			syncedAt: nowFn().UTC(),
		}
	}
}

func (m Model) fetchUsageCmd(gen int) tea.Cmd {
	backend := m.deps.Backend
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		usage, err := backend.GetUsage(ctx)
		return usageLoadedMsg{gen: gen, usage: usage, err: err}
	}
}

func (m Model) fetchIdentityCmd(gen int) tea.Cmd {
	backend := m.deps.Backend
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
		defer cancel()
		account, err := backend.Whoami(ctx)
		return identityLoadedMsg{gen: gen, account: account, err: err}
	}
}

func isAuthOrMissingError(err error) bool {
	return errors.Is(err, cli.ErrNotAuthenticated) || errors.Is(err, cli.ErrNotInstalled)
}
