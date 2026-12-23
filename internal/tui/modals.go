package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
)

const (
	newFieldName = iota
	newFieldHardware
	newFieldShape
	newFieldCount
)

type newSessionModal struct {
	focus     int
	nameInput textinput.Model
	presetIdx int
	highMem   bool
	errText   string
}

func initNewSessionModal() newSessionModal {
	ti := textinput.New()
	ti.Placeholder = "auto (random 6-hex)"
	ti.CharLimit = 48
	ti.SetWidth(36)
	return newSessionModal{
		focus:     newFieldName,
		nameInput: ti,
	}
}

func (nm newSessionModal) preset() cli.HardwarePreset {
	return cli.HardwarePresets[nm.presetIdx]
}

func (m Model) updateNewModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "tab", "down":
		m.newModal.focus = (m.newModal.focus + 1) % newFieldCount
		return m, m.syncNewModalFocus()
	case "shift+tab", "up":
		m.newModal.focus = (m.newModal.focus + newFieldCount - 1) % newFieldCount
		return m, m.syncNewModalFocus()
	case "enter":
		return m.submitNewSession()
	}

	switch m.newModal.focus {
	case newFieldName:
		var cmd tea.Cmd
		m.newModal.nameInput, cmd = m.newModal.nameInput.Update(msg)
		m.newModal.errText = ""
		return m, cmd
	case newFieldHardware:
		n := len(cli.HardwarePresets)
		switch msg.String() {
		case "left", "h":
			m.newModal.presetIdx = (m.newModal.presetIdx + n - 1) % n
		case "right", "l", "space", " ":
			m.newModal.presetIdx = (m.newModal.presetIdx + 1) % n
		}
		return m, nil
	case newFieldShape:
		if cli.IsHighMemOnly(m.newModal.preset().Accelerator) {
			return m, nil
		}
		switch msg.String() {
		case "left", "right", "h", "l", "space", " ":
			m.newModal.highMem = !m.newModal.highMem
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) syncNewModalFocus() tea.Cmd {
	if m.newModal.focus == newFieldName {
		return m.newModal.nameInput.Focus()
	}
	m.newModal.nameInput.Blur()
	return nil
}

func (m Model) sessionNameExists(name string) bool {
	if _, ok := m.lastLocal[name]; ok {
		return true
	}
	for _, s := range m.lastSessions {
		if !s.IsOrphan() && s.Name == name {
			return true
		}
	}
	for _, p := range m.pending {
		if p.Name == name {
			return true
		}
	}
	return false
}

func validateNewSessionName(name string) error {
	if name == "." || name == ".." || strings.ContainsAny(name, " \t\r\n/\\\x00") {
		return errors.New("name cannot contain whitespace or path characters")
	}
	return nil
}

func randomHex6() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m Model) submitNewSession() (tea.Model, tea.Cmd) {
	if !m.sessionsLoaded {
		m.modal = modalNone
		return m, m.setToast(toastWarn, "wait for sessions to load before creating")
	}

	name := strings.TrimSpace(m.newModal.nameInput.Value())
	if name == "" {
		for range 8 {
			cand := randomHex6()
			if !m.sessionNameExists(cand) {
				name = cand
				break
			}
		}
		if name == "" {
			name = randomHex6()
		}
	} else {
		if err := validateNewSessionName(name); err != nil {
			m.newModal.errText = err.Error()
			m.newModal.focus = newFieldName
			return m, m.syncNewModalFocus()
		}
		if m.sessionNameExists(name) {
			m.newModal.errText = fmt.Sprintf("session %q already exists", name)
			m.newModal.focus = newFieldName
			return m, m.syncNewModalFocus()
		}
	}

	preset := m.newModal.preset()
	displayShape := cli.ShapeStandard
	if m.newModal.highMem || cli.IsHighMemOnly(preset.Accelerator) {
		displayShape = cli.ShapeHighRAM
	}

	m.modal = modalNone
	m.nextPendingID++
	pendingID := fmt.Sprintf("new-%d", m.nextPendingID)

	m.pending = append(m.pending, SessionRow{
		Kind:         RowProvisioning,
		PendingID:    pendingID,
		Name:         name,
		Accelerator:  preset.Accelerator,
		Variant:      preset.Variant,
		MachineShape: displayShape,
	})
	m.selectedKey = "pending:" + pendingID
	m.rebuildRows()

	opts := cli.CreateOpts{
		Name:        name,
		Variant:     preset.Variant,
		Accelerator: preset.Accelerator,
		HighMem:     m.newModal.highMem,
	}

	return m, tea.Batch(m.createSessionCmd(pendingID, opts), m.spinner.Tick)
}

func (m Model) createSessionCmd(pendingID string, opts cli.CreateOpts) tea.Cmd {
	backend := m.deps.Backend
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), createTimeout)
		defer cancel()
		err := backend.CreateSession(ctx, opts)
		return sessionCreatedMsg{
			pendingID: pendingID,
			name:      opts.Name,
			opts:      opts,
			err:       err,
		}
	}
}

func (m Model) handleSessionCreated(msg sessionCreatedMsg) (tea.Model, tea.Cmd) {
	filtered := m.pending[:0]
	for _, p := range m.pending {
		if p.PendingID != msg.pendingID {
			filtered = append(filtered, p)
		}
	}
	m.pending = filtered

	if msg.err != nil {
		m.rebuildRows()
		var cmds []tea.Cmd
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		} else {
			cmds = append(cmds, m.setToast(toastError, fmt.Sprintf("create %q failed: %v", msg.name, msg.err)))
		}
		if m.quitting {
			m.quitting = false
			if !isAuthOrMissingError(msg.err) {
				cmds = append(cmds, m.schedulePoll())
			}
		}
		return m, tea.Batch(cmds...)
	}

	toastCmd := m.setToast(toastInfo, fmt.Sprintf("session %q ready", msg.name))
	if m.quitting {
		if !m.hasPendingMutations() {
			return m, tea.Quit
		}
		return m, toastCmd
	}

	m.pollGen++
	m.rebuildRows()
	return m, tea.Batch(toastCmd, m.startRefreshCmd(), m.spinner.Tick)
}

func (m Model) renderNewModal(termWidth int) string {
	boxW := min(68, max(44, termWidth-6))
	preset := m.newModal.preset()

	label := func(idx int, text string) string {
		if m.newModal.focus == idx {
			return m.styles.fieldActive.Render("▸ " + text)
		}
		return m.styles.fieldLabel.Render("  " + text)
	}

	renderPill := func(idx int) string {
		p := cli.HardwarePresets[idx]
		if idx == m.newModal.presetIdx {
			return m.styles.pillActive.Render(p.Label)
		}
		return m.styles.pillInactive.Render(p.Label)
	}

	var cpuPills, gpuPills, tpuPills []string
	for i, p := range cli.HardwarePresets {
		switch p.Variant {
		case cli.VariantDefault:
			cpuPills = append(cpuPills, renderPill(i))
		case cli.VariantGPU:
			gpuPills = append(gpuPills, renderPill(i))
		case cli.VariantTPU:
			tpuPills = append(tpuPills, renderPill(i))
		}
	}

	var shapeLine string
	if cli.IsHighMemOnly(preset.Accelerator) {
		shapeLine = "  " + m.styles.muted.Render("High-RAM (only shape for "+preset.Label+")")
	} else if m.newModal.highMem {
		shapeLine = "  " + m.styles.pillInactive.Render("Standard") + "  " + m.styles.pillActive.Render("High-RAM")
	} else {
		shapeLine = "  " + m.styles.pillActive.Render("Standard") + "  " + m.styles.pillInactive.Render("High-RAM")
	}

	lines := []string{
		m.styles.modalTitle.Render("NEW COLAB SESSION"),
		"",
		label(newFieldName, "Session Name (optional)"),
		"  " + m.newModal.nameInput.View(),
		"",
		label(newFieldHardware, "Hardware  (←/→ or space)"),
		"  " + m.styles.muted.Render("CPU ") + strings.Join(cpuPills, " "),
		"  " + m.styles.muted.Render("GPU ") + strings.Join(gpuPills, " "),
		"  " + m.styles.muted.Render("TPU ") + strings.Join(tpuPills, " "),
		"",
		label(newFieldShape, "Memory Shape  (←/→ or space)"),
		shapeLine,
	}
	if m.newModal.errText != "" {
		lines = append(lines, "", "  "+m.styles.toastError.Render(m.newModal.errText))
	}
	lines = append(lines, "", m.styles.muted.Render("Tab/↑↓ field · ←/→ pick · Enter create · Esc cancel"))
	return m.styles.modalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

type confirmModal struct {
	focusConfirm bool
	target       SessionRow
}

func (m Model) openStopModal() (tea.Model, tea.Cmd) {
	row, ok := m.selectedRow()
	if !ok {
		return m, nil
	}
	if row.IsOrphan() {
		return m, m.setToast(toastWarn, "orphan sessions cannot be stopped via colab-cli, press o to open in browser")
	}
	if row.Kind != RowTracked {
		return m, nil
	}
	m.confirm = confirmModal{focusConfirm: false, target: row}
	m.modal = modalConfirm
	return m, nil
}

func (m Model) updateConfirmModal(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "n", "N":
		m.modal = modalNone
		return m, nil
	case "left", "right", "h", "l", "tab", "shift+tab":
		m.confirm.focusConfirm = !m.confirm.focusConfirm
		return m, nil
	case "y", "Y":
		return m.executeStopConfirm()
	case "enter":
		if !m.confirm.focusConfirm {
			m.modal = modalNone
			return m, nil
		}
		return m.executeStopConfirm()
	}
	return m, nil
}

func (m Model) executeStopConfirm() (tea.Model, tea.Cmd) {
	target := m.confirm.target
	m.modal = modalNone
	m.stopping[target.Endpoint] = true
	m.rebuildRows()
	return m, tea.Batch(m.stopSessionCmd(target), m.spinner.Tick)
}

func (m Model) stopSessionCmd(target SessionRow) tea.Cmd {
	backend := m.deps.Backend
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		return sessionStoppedMsg{target: target, err: backend.StopSession(ctx, target.Name)}
	}
}

func (m Model) handleSessionStopped(msg sessionStoppedMsg) (tea.Model, tea.Cmd) {
	delete(m.stopping, msg.target.Endpoint)

	if msg.err != nil {
		m.rebuildRows()
		var cmds []tea.Cmd
		if isAuthOrMissingError(msg.err) {
			m.authErr = msg.err
		} else {
			cmds = append(cmds, m.setToast(toastError, fmt.Sprintf("stop %s failed: %v", msg.target.DisplayName(), msg.err)))
		}
		if m.quitting {
			m.quitting = false
			if !isAuthOrMissingError(msg.err) {
				cmds = append(cmds, m.schedulePoll())
			}
		}
		return m, tea.Batch(cmds...)
	}

	kept := m.lastSessions[:0]
	for _, s := range m.lastSessions {
		if s.Endpoint != msg.target.Endpoint {
			kept = append(kept, s)
		}
	}
	m.lastSessions = kept
	delete(m.lastLocal, msg.target.Name)
	m.rebuildRows()

	toastCmd := m.setToast(toastInfo, fmt.Sprintf("stopped %s", msg.target.DisplayName()))
	if m.quitting {
		if !m.hasPendingMutations() {
			return m, tea.Quit
		}
		return m, toastCmd
	}

	m.pollGen++
	return m, tea.Batch(toastCmd, m.startRefreshCmd(), m.spinner.Tick)
}

func (m Model) renderConfirmModal(termWidth int) string {
	boxW := min(64, max(44, termWidth-6))
	t := m.confirm.target

	body := []string{
		m.styles.detailLabel.Render("Session:  ") + " " + m.styles.email.Render(t.DisplayName()),
		m.styles.detailLabel.Render("Hardware: ") + " " + m.styles.detailValue.Render(
			fmt.Sprintf("%s (%s) · %s", cli.HardwareDisplayLabel(t.Accelerator), t.Variant, t.MachineShape),
		),
		m.styles.detailLabel.Render("Endpoint: ") + " " + m.styles.muted.Render(truncateDisplay(t.Endpoint, boxW-18)),
	}
	if t.Running != "" {
		body = append(body, "", m.styles.toastWarn.Render("warning: session is currently BUSY ("+t.Running+")"))
	}

	var cancelBtn, okBtn string
	if m.confirm.focusConfirm {
		cancelBtn = m.styles.buttonInactive.Render("[ Cancel ]")
		okBtn = m.styles.buttonDanger.Render("[ Stop ]")
	} else {
		cancelBtn = m.styles.buttonActive.Render("[ Cancel ]")
		okBtn = m.styles.buttonInactive.Render("[ Stop ]")
	}

	lines := []string{m.styles.modalDanger.Render("STOP COLAB SESSION?"), ""}
	lines = append(lines, body...)
	lines = append(lines,
		"",
		cancelBtn+"   "+okBtn,
		"",
		m.styles.muted.Render("←/→ or Tab switch · Enter confirm · y/n · Esc cancel"),
	)
	return m.styles.modalDangerBox.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) renderHelpModal(termWidth int) string {
	boxW := min(68, max(46, termWidth-6))

	entry := func(key, desc string) string {
		return "  " + m.styles.keyKey.Render(padRight(key, 14)) + " " + m.styles.detailValue.Render(desc)
	}

	lines := []string{
		m.styles.modalTitle.Render("COLAB-TUI KEYBINDINGS"),
		"",
		m.styles.fieldActive.Render("Dashboard"),
		entry("j / k, ↓ / ↑", "Move selection (or mouse wheel / click)"),
		entry("g / G", "Jump to first / last session"),
		entry("i", "Toggle session detail pane"),
		entry("l", "Open logs view (History + Live Tail)"),
		entry("n", "Create a new Colab session"),
		entry("d / x", "Stop selected tracked session"),
		entry("s / Enter", "Open interactive SSH shell (tracked)"),
		entry("o / c", "Open or copy session connect URL"),
		entry("r", "Refresh sessions and CU balance"),
		entry("a", "Sign in via colab whoami when signed out"),
		"",
		m.styles.fieldActive.Render("Logs View"),
		entry("Tab", "Switch between History and Live Tail"),
		entry("p", "Edit remote log path (Live Tail tab)"),
		entry("r", "Reload history or reconnect live tail"),
		entry("f", "Toggle follow mode"),
		entry("g / G", "Jump to top / bottom"),
		entry("Esc / l", "Close logs and stop SSH tail"),
		"",
		m.styles.fieldActive.Render("App"),
		entry("?", "Toggle this help overlay"),
		entry("q / Ctrl+C", "Quit colab-tui"),
		"",
		m.styles.muted.Render("Press ? or Esc to close"),
	}

	return m.styles.modalBox.Width(boxW).Render(strings.Join(lines, "\n"))
}
