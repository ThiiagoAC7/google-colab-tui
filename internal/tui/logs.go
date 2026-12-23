package tui

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
)

const (
	maxLiveLogLines = 5000
	logChromeRows   = 5
)

type logTab int

const (
	logTabHistory logTab = iota
	logTabLive
)

type liveStreamState int

const (
	liveIdle liveStreamState = iota
	liveConnecting
	liveStreaming
	liveError
	liveClosed
)

func (s liveStreamState) label() string {
	switch s {
	case liveConnecting:
		return "connecting"
	case liveStreaming:
		return "streaming"
	case liveError:
		return "error"
	case liveClosed:
		return "closed"
	default:
		return "idle"
	}
}

type logViewState struct {
	sessionName   string
	tab           logTab
	viewport      viewport.Model
	follow        bool
	historyLines  []string
	historyLoaded bool
	historyErr    string
	liveLines     []string
	remotePath    string
	editingPath   bool
	pathInput     textinput.Model
	liveState     liveStreamState
	liveErr       string
	tailGen       int
	tailCancel    context.CancelFunc
	tailCh        <-chan cli.TailEvent
}

func newLogViewState(sessionName string) logViewState {
	vp := viewport.New()
	vp.SoftWrap = true
	vp.MouseWheelEnabled = true

	pi := textinput.New()
	pi.Placeholder = cli.DefaultRemoteLogPath
	pi.CharLimit = 256
	pi.SetValue(cli.DefaultRemoteLogPath)

	return logViewState{
		sessionName: sessionName,
		tab:         logTabHistory,
		viewport:    vp,
		follow:      true,
		remotePath:  cli.DefaultRemoteLogPath,
		pathInput:   pi,
		liveState:   liveIdle,
	}
}

func (m Model) openLogsView() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	if row.Kind != RowTracked {
		return m, m.setToast(toastWarn, "logs require a locally tracked session")
	}

	m.stopTail()
	m.logs = newLogViewState(row.Name)
	m.view = viewLogs
	m.syncLogViewportSize()
	m.refreshLogViewportContent()
	return m, m.loadHistoryCmd(row.Name)
}

func (m *Model) closeLogsView() {
	m.stopTail()
	m.logs.editingPath = false
	m.logs.pathInput.Blur()
	m.view = viewDashboard
}

func (m *Model) stopTail() {
	m.logs.tailGen++
	if m.logs.tailCancel != nil {
		m.logs.tailCancel()
		m.logs.tailCancel = nil
	}
	m.logs.tailCh = nil
}

func (m *Model) syncLogViewportSize() {
	w, h := m.effectiveSize()
	// viewport sits inside panelBox (border 2 + padding 2 horizontal, border 2 vertical)
	vpW := max(10, w-4)
	extraRows := 0
	if m.logs.editingPath {
		extraRows = 1
	}
	if m.toastText != "" {
		extraRows++
	}
	// header box (3) + panel border (2) + footer (1)
	vpH := max(3, h-logChromeRows-1-extraRows)
	m.logs.viewport.SetWidth(vpW)
	m.logs.viewport.SetHeight(vpH)
	m.logs.pathInput.SetWidth(max(12, w-18))
}

func (m *Model) refreshLogViewportContent() {
	var text string
	switch m.logs.tab {
	case logTabHistory:
		switch {
		case !m.logs.historyLoaded:
			text = "Loading local history..."
		case m.logs.historyErr != "":
			text = "Failed to load history: " + m.logs.historyErr
		case len(m.logs.historyLines) == 0:
			text = fmt.Sprintf("No local history recorded yet for %q.", m.logs.sessionName)
		default:
			text = strings.Join(m.logs.historyLines, "\n")
		}
	case logTabLive:
		switch {
		case len(m.logs.liveLines) > 0:
			text = strings.Join(m.logs.liveLines, "\n")
		case m.logs.liveState == liveConnecting:
			text = fmt.Sprintf("Connecting to %s and tailing %s...", m.logs.sessionName, m.logs.remotePath)
		case m.logs.liveState == liveError && m.logs.liveErr != "":
			text = "Tail error: " + m.logs.liveErr
		case m.logs.liveState == liveClosed:
			text = "Tail stream closed. Press r to reconnect."
		default:
			text = fmt.Sprintf("Waiting for output from %s (press p to change path).", m.logs.remotePath)
		}
	}

	m.logs.viewport.SetContent(text)
	if m.logs.follow {
		m.logs.viewport.GotoBottom()
	}
}

func (m *Model) startLiveTail() tea.Cmd {
	m.stopTail()
	gen := m.logs.tailGen
	session := m.logs.sessionName
	remotePath := m.logs.remotePath

	ctx, cancel := context.WithCancel(context.Background())
	m.logs.tailCancel = cancel
	m.logs.liveState = liveConnecting
	m.logs.liveErr = ""
	m.logs.liveLines = nil
	m.refreshLogViewportContent()

	backend := m.deps.Backend
	return func() tea.Msg {
		ch, err := backend.StartTail(ctx, session, remotePath)
		if err != nil {
			cancel()
			return tailStartedMsg{gen: gen, err: err}
		}
		return tailStartedMsg{gen: gen, ch: ch}
	}
}

func (m Model) loadHistoryCmd(session string) tea.Cmd {
	reader := m.deps.Local
	return func() tea.Msg {
		if reader == nil {
			return historyLoadedMsg{session: session}
		}
		lines, err := reader.ReadHistoryLines(session, local.DefaultMaxHistoryLines)
		return historyLoadedMsg{session: session, lines: lines, err: err}
	}
}

func waitForTailEvent(gen int, ch <-chan cli.TailEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return tailEventMsg{gen: gen, closed: true}
		}
		return tailEventMsg{gen: gen, event: ev}
	}
}

func (m Model) handleHistoryLoaded(msg historyLoadedMsg) (tea.Model, tea.Cmd) {
	if m.view != viewLogs || msg.session != m.logs.sessionName {
		return m, nil
	}
	m.logs.historyLoaded = true
	if msg.err != nil {
		m.logs.historyErr = msg.err.Error()
		m.logs.historyLines = nil
	} else {
		m.logs.historyErr = ""
		m.logs.historyLines = msg.lines
	}
	if m.logs.tab == logTabHistory {
		m.refreshLogViewportContent()
	}
	return m, nil
}

func (m Model) handleTailStarted(msg tailStartedMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.logs.tailGen {
		return m, nil
	}
	if msg.err != nil {
		m.logs.tailCancel = nil
		m.logs.tailCh = nil
		m.logs.liveState = liveError
		m.logs.liveErr = msg.err.Error()
		if m.logs.tab == logTabLive {
			m.refreshLogViewportContent()
		}
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		}
		return m, m.setToast(toastError, msg.err.Error())
	}

	m.logs.tailCh = msg.ch
	m.logs.liveState = liveStreaming
	if m.logs.tab == logTabLive {
		m.refreshLogViewportContent()
	}
	return m, waitForTailEvent(msg.gen, msg.ch)
}

func (m Model) handleTailEvent(msg tailEventMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.logs.tailGen {
		return m, nil
	}
	if msg.closed || msg.event.Done {
		m.logs.tailCancel = nil
		m.logs.tailCh = nil
		if !msg.closed && msg.event.Err != nil {
			m.logs.liveState = liveError
			m.logs.liveErr = msg.event.Err.Error()
			m.appendLiveLine("[error] " + msg.event.Err.Error())
			if isAuthOrMissingError(msg.event.Err) {
				m.authErr = msg.event.Err
			}
		} else if m.logs.liveState != liveError {
			m.logs.liveState = liveClosed
		}
		if m.logs.tab == logTabLive {
			m.refreshLogViewportContent()
		}
		return m, nil
	}

	line := msg.event.Line
	if msg.event.IsStatus {
		line = "[status] " + line
	}
	m.appendLiveLine(line)
	if m.logs.tab == logTabLive {
		m.refreshLogViewportContent()
	}
	return m, waitForTailEvent(msg.gen, m.logs.tailCh)
}

func (m *Model) appendLiveLine(line string) {
	m.logs.liveLines = append(m.logs.liveLines, line)
	if len(m.logs.liveLines) > maxLiveLogLines {
		drop := len(m.logs.liveLines) - maxLiveLogLines
		compacted := make([]string, maxLiveLogLines)
		copy(compacted, m.logs.liveLines[drop:])
		m.logs.liveLines = compacted
	}
}

func (m Model) updateLogsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.logs.editingPath {
		switch msg.String() {
		case "esc":
			m.logs.editingPath = false
			m.logs.pathInput.Blur()
			m.syncLogViewportSize()
			return m, nil
		case "enter":
			candidate := strings.TrimSpace(m.logs.pathInput.Value())
			if err := cli.ValidateRemotePath(candidate); err != nil {
				return m, m.setToast(toastError, err.Error())
			}
			m.logs.editingPath = false
			m.logs.pathInput.Blur()
			m.logs.remotePath = candidate
			m.logs.follow = true
			m.syncLogViewportSize()
			return m, m.startLiveTail()
		default:
			var cmd tea.Cmd
			m.logs.pathInput, cmd = m.logs.pathInput.Update(msg)
			return m, cmd
		}
	}

	switch msg.String() {
	case "esc", "l":
		m.closeLogsView()
		return m, nil
	case "tab", "shift+tab":
		if m.logs.tab == logTabHistory {
			m.logs.tab = logTabLive
			m.refreshLogViewportContent()
			if m.logs.liveState == liveIdle {
				return m, m.startLiveTail()
			}
			return m, nil
		}
		m.logs.tab = logTabHistory
		m.refreshLogViewportContent()
		return m, nil
	case "p":
		if m.logs.tab != logTabLive {
			return m, nil
		}
		m.logs.editingPath = true
		m.logs.pathInput.SetValue(m.logs.remotePath)
		m.logs.pathInput.CursorEnd()
		m.syncLogViewportSize()
		return m, m.logs.pathInput.Focus()
	case "r":
		if m.logs.tab == logTabHistory {
			m.logs.historyLoaded = false
			m.refreshLogViewportContent()
			return m, m.loadHistoryCmd(m.logs.sessionName)
		}
		return m, m.startLiveTail()
	case "f":
		m.logs.follow = !m.logs.follow
		if m.logs.follow {
			m.logs.viewport.GotoBottom()
		}
		return m, nil
	case "g":
		m.logs.viewport.GotoTop()
		m.logs.follow = false
		return m, nil
	case "G":
		m.logs.viewport.GotoBottom()
		m.logs.follow = true
		return m, nil
	}

	var cmd tea.Cmd
	m.logs.viewport, cmd = m.logs.viewport.Update(msg)
	m.logs.follow = m.logs.viewport.AtBottom()
	return m, cmd
}

func (m Model) renderLogsView(w, h int) string {
	innerW := max(1, w-4)

	histTab := m.styles.tabInactive.Render("History")
	liveTab := m.styles.tabInactive.Render("Live Tail")
	if m.logs.tab == logTabHistory {
		histTab = m.styles.tabActive.Render("History")
	} else {
		liveTab = m.styles.tabActive.Render("Live Tail")
	}

	left := m.styles.appBadge.Render("logs") + " " + m.styles.email.Render(m.logs.sessionName) + "  " + histTab + " " + liveTab

	var metaParts []string
	if m.logs.tab == logTabLive {
		stateStyle := m.styles.muted
		switch m.logs.liveState {
		case liveStreaming:
			stateStyle = m.styles.badgeIdle
		case liveConnecting:
			stateStyle = m.styles.badgePending
		case liveError:
			stateStyle = m.styles.toastError
		}
		metaParts = append(metaParts, stateStyle.Render(m.logs.liveState.label()))
		metaParts = append(metaParts, m.styles.muted.Render(m.logs.remotePath))
	} else {
		metaParts = append(metaParts, m.styles.muted.Render(fmt.Sprintf("%d lines", len(m.logs.historyLines))))
	}
	if m.logs.follow {
		metaParts = append(metaParts, m.styles.trackedTag.Render("FOLLOW"))
	} else {
		metaParts = append(metaParts, m.styles.muted.Render(fmt.Sprintf("%.0f%%", m.logs.viewport.ScrollPercent()*100)))
	}
	right := strings.Join(metaParts, m.styles.muted.Render(" · "))

	var headerContent string
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= innerW {
		gap := innerW - lipgloss.Width(left) - lipgloss.Width(right)
		headerContent = left + strings.Repeat(" ", gap) + right
	} else {
		headerContent = truncateDisplay(left, innerW) + "\n" + truncateDisplay(right, innerW)
	}
	header := m.styles.headerBox.Width(w).Render(headerContent)

	body := m.styles.panelBox.Width(w).Render(m.logs.viewport.View())

	var sections []string
	sections = append(sections, header)
	if m.logs.editingPath {
		prompt := " " + m.styles.fieldActive.Render("Log path: ") + m.logs.pathInput.View() + m.styles.muted.Render("  (Enter apply · Esc cancel)")
		sections = append(sections, truncateDisplay(prompt, max(10, w)))
	}
	sections = append(sections, body)

	if m.toastText != "" {
		sections = append(sections, m.renderToastLine(w))
	}

	hints := []keyHint{
		{"Tab", "switch", true},
		{"p", "path", m.logs.tab == logTabLive},
		{"r", "reload", true},
		{"f", "follow", true},
		{"g/G", "top/end", true},
		{"Esc", "back", true},
		{"q", "quit", true},
	}
	sections = append(sections, m.renderHintsLine(w, hints))

	return strings.Join(sections, "\n")
}
