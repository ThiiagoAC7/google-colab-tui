package tui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
)

func (m Model) startSSH() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	if row.Kind != RowTracked {
		return m, m.setToast(toastWarn, "SSH requires a locally tracked session")
	}
	cmd, err := m.deps.Backend.SSHCommand(row.Name)
	if err != nil {
		return m, m.setToast(toastError, err.Error())
	}

	m.stopTail()
	m.execActive = true
	m.pollGen++
	return m, m.deps.ExecProcess(cmd, func(err error) tea.Msg {
		return sshFinishedMsg{name: row.Name, err: err}
	})
}

func (m Model) handleSSHFinished(msg sshFinishedMsg) (tea.Model, tea.Cmd) {
	m.execActive = false
	m.pollGen++

	cmds := []tea.Cmd{m.startRefreshCmd(), m.spinner.Tick}
	if msg.err != nil {
		cmds = append(cmds, m.setToast(toastWarn, fmt.Sprintf("colab ssh (%s) exited: %v", msg.name, msg.err)))
	}
	return m, tea.Batch(cmds...)
}

func (m Model) triggerLogin() (tea.Model, tea.Cmd) {
	if errors.Is(m.authErr, cli.ErrNotInstalled) {
		return m, m.setToast(toastError, "colab CLI not found on PATH")
	}
	if !errors.Is(m.authErr, cli.ErrNotAuthenticated) {
		return m, m.setToast(toastInfo, "already signed in (colab-cli has no logout command)")
	}
	if m.hasPendingMutations() || m.execActive {
		return m, m.setToast(toastWarn, "wait for active operations to finish before signing in")
	}
	cmd, err := m.deps.Backend.LoginCommand()
	if err != nil {
		return m, m.setToast(toastError, err.Error())
	}

	m.stopTail()
	m.pollGen++
	m.sessionReqGen++
	m.usageReqGen++
	m.identityGen++
	m.sessionsRefreshing = false
	m.usageRefreshing = false
	m.identityLoading = false
	m.execActive = true
	return m, m.deps.ExecProcess(cmd, func(err error) tea.Msg {
		return loginFinishedMsg{err: err}
	})
}

func (m Model) handleLoginFinished(msg loginFinishedMsg) (tea.Model, tea.Cmd) {
	m.execActive = false
	if msg.err != nil {
		return m, tea.Batch(
			m.setToast(toastWarn, fmt.Sprintf("sign-in failed: %v", msg.err)),
			m.schedulePoll(),
		)
	}

	m.authErr = nil
	m.account = cli.Account{}
	m.identityKnown = false
	m.usage = cli.Usage{}
	m.usageLoaded = false
	m.usageErr = nil
	m.sessionsLoaded = false
	m.lastSyncedAt = time.Time{}
	m.lastSessions = nil
	m.lastLocal = map[string]local.SessionMeta{}
	m.rows = nil
	m.selected = 0
	m.selectedKey = ""

	m.loading = true
	m.identityLoading = true
	m.identityGen++
	m.pollGen++

	return m, tea.Batch(
		m.setToast(toastInfo, "signed in, refreshing..."),
		m.startRefreshCmd(),
		m.fetchIdentityCmd(m.identityGen),
		m.spinner.Tick,
	)
}

func (m Model) triggerOpenURL() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok || row.ConnectURL == "" {
		return m, nil
	}
	openFn := m.deps.OpenURL
	rawURL := row.ConnectURL
	return m, func() tea.Msg {
		return urlOpenedMsg{err: openFn(rawURL)}
	}
}

func (m Model) triggerCopyURL() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok || row.ConnectURL == "" {
		return m, nil
	}
	return m, tea.Batch(
		m.deps.CopyClipboard(row.ConnectURL),
		m.setToast(toastInfo, "copied connect URL to clipboard"),
	)
}

func openBrowserURL(rawURL string) error {
	var (
		bin  string
		args []string
	)
	switch runtime.GOOS {
	case "darwin":
		bin = "open"
		args = []string{rawURL}
	case "windows":
		bin = "rundll32"
		args = []string{"url.dll,FileProtocolHandler", rawURL}
	default:
		bin = "xdg-open"
		args = []string{rawURL}
	}

	path, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Errorf("%s not found on PATH", bin)
	}
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func copyToClipboardCmd(text string) tea.Cmd {
	return tea.Batch(
		tea.SetClipboard(text),
		func() tea.Msg {
			copySystemClipboardFallback(text)
			return nil
		},
	)
}

func copySystemClipboardFallback(text string) {
	runPipe := func(name string, args ...string) bool {
		bin, err := exec.LookPath(name)
		if err != nil {
			return false
		}
		cmd := exec.Command(bin, args...)
		cmd.Stdin = strings.NewReader(text)
		_ = cmd.Run()
		return true
	}

	switch runtime.GOOS {
	case "darwin":
		runPipe("pbcopy")
	case "windows":
		runPipe("clip")
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" && runPipe("wl-copy") {
			return
		}
		if os.Getenv("DISPLAY") != "" {
			runPipe("xclip", "-selection", "clipboard")
		}
	}
}
