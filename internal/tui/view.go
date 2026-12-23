package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
)

const (
	defaultWidth   = 80
	defaultHeight  = 24
	wideSplitCols  = 110
	stackedDetailH = 10
)

type keyHint struct {
	key     string
	label   string
	enabled bool
}

type layoutMetrics struct {
	width         int
	height        int
	sideBySide    bool
	stackedDetail bool
	tableWidth    int
	tableHeight   int
	detailWidth   int
	detailHeight  int
	tableFirstY   int
	visibleRows   int
	scrollOffset  int
}

func (m Model) effectiveSize() (int, int) {
	w, h := m.width, m.height
	if w <= 0 {
		w = defaultWidth
	}
	if h <= 0 {
		h = defaultHeight
	}
	return w, h
}

func (m Model) computeLayout() layoutMetrics {
	w, h := m.effectiveSize()
	headerH := lipgloss.Height(m.renderHeader(w))
	authH := 0
	if m.authErr != nil {
		authH = lipgloss.Height(m.renderAuthBanner(w))
	}
	footerH := lipgloss.Height(m.renderFooter(w))
	return m.computeLayoutForHeights(w, h, headerH, authH, footerH)
}

func (m Model) computeLayoutForHeights(w, h, headerH, authH, footerH int) layoutMetrics {
	bodyH := h - headerH - authH - footerH
	if bodyH < 5 {
		bodyH = 5
	}

	lm := layoutMetrics{
		width:       w,
		height:      h,
		tableWidth:  w,
		tableHeight: bodyH,
		// top border (1) + table column header (1) + separator (1)
		tableFirstY: headerH + authH + 3,
	}

	if m.showDetail {
		if w >= wideSplitCols {
			lm.sideBySide = true
			lm.tableWidth = (w * 62) / 100
			lm.detailWidth = w - lm.tableWidth
			lm.tableHeight = bodyH
			lm.detailHeight = bodyH
		} else if bodyH >= stackedDetailH+6 {
			lm.stackedDetail = true
			lm.detailWidth = w
			lm.detailHeight = stackedDetailH
			lm.tableHeight = bodyH - stackedDetailH
		}
	}

	// border top/bottom (2) + column header (1) + separator (1)
	lm.visibleRows = lm.tableHeight - 4
	if lm.visibleRows < 1 {
		lm.visibleRows = 1
	}

	if m.selected >= lm.visibleRows {
		lm.scrollOffset = m.selected - lm.visibleRows + 1
	}
	maxOffset := len(m.rows) - lm.visibleRows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if lm.scrollOffset > maxOffset {
		lm.scrollOffset = maxOffset
	}
	return lm
}

func (m Model) hitTestTableRow(x, y int) (int, bool) {
	if m.view != viewDashboard || m.modal != modalNone || len(m.rows) == 0 {
		return 0, false
	}
	lm := m.computeLayout()
	if x < 0 || x >= lm.tableWidth {
		return 0, false
	}
	rel := y - lm.tableFirstY
	if rel < 0 || rel >= lm.visibleRows {
		return 0, false
	}
	idx := lm.scrollOffset + rel
	if idx < 0 || idx >= len(m.rows) {
		return 0, false
	}
	return idx, true
}

func (m Model) View() tea.View {
	w, h := m.effectiveSize()

	var content string
	switch {
	case m.modal == modalNew:
		content = lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.renderNewModal(w))
	case m.modal == modalConfirm:
		content = lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.renderConfirmModal(w))
	case m.modal == modalHelp:
		content = lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.renderHelpModal(w))
	case m.view == viewLogs:
		content = m.renderLogsView(w, h)
	default:
		header := m.renderHeader(w)
		var authBanner string
		authH := 0
		if m.authErr != nil {
			authBanner = m.renderAuthBanner(w)
			authH = lipgloss.Height(authBanner)
		}
		footer := m.renderFooter(w)
		lm := m.computeLayoutForHeights(w, h, lipgloss.Height(header), authH, lipgloss.Height(footer))
		content = m.renderDashboard(lm, header, authBanner, footer)
	}

	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "colab-tui"
	return v
}

func (m Model) renderDashboard(lm layoutMetrics, header, authBanner, footer string) string {
	var sections []string
	sections = append(sections, header)
	if authBanner != "" {
		sections = append(sections, authBanner)
	}

	table := m.renderTable(lm)
	switch {
	case lm.sideBySide:
		detail := m.renderDetail(lm.detailWidth, lm.detailHeight)
		sections = append(sections, lipgloss.JoinHorizontal(lipgloss.Top, table, detail))
	case lm.stackedDetail:
		detail := m.renderDetail(lm.detailWidth, lm.detailHeight)
		sections = append(sections, table, detail)
	default:
		sections = append(sections, table)
	}

	sections = append(sections, footer)
	return strings.Join(sections, "\n")
}

func (m Model) renderHeader(width int) string {
	innerW := max(1, width-4)
	left := m.styles.appBadge.Render("colab-tui") + " " + m.renderIdentitySummary()
	right := m.renderHeaderStats()

	var content string
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= innerW {
		gap := innerW - lipgloss.Width(left) - lipgloss.Width(right)
		content = left + strings.Repeat(" ", gap) + right
	} else {
		content = truncateDisplay(left, innerW) + "\n" + truncateDisplay(right, innerW)
	}
	return m.styles.headerBox.Width(width).Render(content)
}

func (m Model) renderIdentitySummary() string {
	switch {
	case errors.Is(m.authErr, cli.ErrNotInstalled):
		return m.styles.toastError.Render("colab CLI missing")
	case errors.Is(m.authErr, cli.ErrNotAuthenticated):
		return m.styles.toastError.Render("not signed in")
	case m.identityKnown && m.account.Email != "":
		return m.styles.email.Render(m.account.Email)
	case m.identityKnown:
		return m.styles.muted.Render("email unavailable")
	case m.identityLoading:
		return m.styles.muted.Render("checking account...")
	default:
		return m.styles.muted.Render("account unknown")
	}
}

func (m Model) renderHeaderStats() string {
	var parts []string

	if m.usageLoaded {
		balStyle := m.styles.cuBalance
		if m.usage.Balance < 10 {
			balStyle = m.styles.cuLow
		}
		parts = append(parts, balStyle.Render(fmt.Sprintf("%.2f CU", m.usage.Balance)))

		if eta, ok := m.usage.HoursRemaining(); ok {
			parts = append(parts,
				m.styles.cuBurning.Render(fmt.Sprintf("%.2f CU/hr", m.usage.RateHourly)),
				m.styles.muted.Render("~"+formatETA(eta)),
			)
		} else {
			parts = append(parts, m.styles.muted.Render("idle"))
		}
	} else if m.usageErr != nil {
		parts = append(parts, m.styles.toastWarn.Render("CU unavailable"))
	}

	if m.sessionsLoaded {
		parts = append(parts, m.styles.detailValue.Render(fmt.Sprintf("%d active", m.activeSessionCount())))
	}

	if m.loading || m.sessionsRefreshing || m.usageRefreshing {
		parts = append(parts, m.spinner.View()+" "+m.styles.muted.Render("syncing"))
	} else if !m.lastSyncedAt.IsZero() {
		parts = append(parts, m.styles.muted.Render("synced "+formatAge(m.deps.Now().Sub(m.lastSyncedAt))))
	}

	return strings.Join(parts, m.styles.muted.Render(" · "))
}

func (m Model) activeSessionCount() int {
	count := 0
	for _, r := range m.rows {
		if r.Kind != RowProvisioning {
			count++
		}
	}
	return count
}

func (m Model) renderAuthBanner(width int) string {
	var msg string
	switch {
	case errors.Is(m.authErr, cli.ErrNotInstalled):
		msg = "colab CLI not found on PATH — install google-colab-cli and restart"
	case errors.Is(m.authErr, cli.ErrNotAuthenticated):
		msg = "Not signed in — press a to run colab login"
	default:
		msg = "Authentication error: " + m.authErr.Error()
	}
	return m.styles.authBanner.Width(width).Render(msg)
}

func (m Model) renderTable(lm layoutMetrics) string {
	innerW := max(1, lm.tableWidth-4)
	nameW, hwW, memW, statusW, actW := computeTableColumns(innerW)

	var headerCols []string
	if nameW > 0 {
		headerCols = append(headerCols, "  "+padRight(truncateDisplay("NAME", nameW), nameW))
	} else {
		headerCols = append(headerCols, truncateDisplay("NAME", innerW))
	}
	if hwW > 0 {
		headerCols = append(headerCols, padRight(truncateDisplay("HARDWARE", hwW), hwW))
	}
	if memW > 0 {
		headerCols = append(headerCols, padRight(truncateDisplay("MEMORY", memW), memW))
	}
	if statusW > 0 {
		headerCols = append(headerCols, padRight(truncateDisplay("STATUS", statusW), statusW))
	}
	if actW > 0 {
		headerCols = append(headerCols, padRight(truncateDisplay("ACTIVITY", actW), actW))
	}

	lines := make([]string, 0, lm.visibleRows+2)
	lines = append(lines, m.styles.tableHeader.Render(truncateDisplay(strings.Join(headerCols, " "), innerW)))
	lines = append(lines, m.styles.muted.Render(strings.Repeat("─", innerW)))

	if len(m.rows) == 0 {
		var empty string
		if m.loading {
			prefix := m.spinner.View() + " "
			prefixW := lipgloss.Width(prefix)
			if innerW > prefixW {
				empty = prefix + m.styles.muted.Render(truncateDisplay("Loading Colab sessions...", innerW-prefixW))
			} else {
				empty = m.styles.muted.Render(truncateDisplay("Loading...", innerW))
			}
		} else {
			empty = m.styles.muted.Render(truncateDisplay("No active Colab sessions, press n to create one", innerW))
		}
		lines = append(lines, empty)
	} else {
		end := min(len(m.rows), lm.scrollOffset+lm.visibleRows)
		for i := lm.scrollOffset; i < end; i++ {
			lines = append(lines, m.renderTableRow(m.rows[i], i == m.selected, innerW, nameW, hwW, memW, statusW, actW))
		}
	}

	return m.styles.panelBox.
		Width(lm.tableWidth).
		Height(lm.tableHeight).
		Render(strings.Join(lines, "\n"))
}

// computeTableColumns keeps every row on a single line by dropping ACTIVITY, MEMORY, HARDWARE, then STATUS as width shrinks.
func computeTableColumns(innerW int) (nameW, hwW, memW, statusW, actW int) {
	const (
		caretW     = 2
		colHW      = 8
		colMem     = 8
		colStatus  = 15
		minNameAll = 12
		minNameSt  = 8
		minActBand = 30
	)

	fixedAll := caretW + 1 + colHW + 1 + colMem + 1 + colStatus
	if rem := innerW - fixedAll; rem >= minActBand {
		nameW = min(22, rem/2)
		actW = rem - nameW - 1
		return nameW, colHW, colMem, colStatus, actW
	} else if rem >= minNameAll {
		return rem, colHW, colMem, colStatus, 0
	}

	fixedNoMem := caretW + 1 + colHW + 1 + colStatus
	if rem := innerW - fixedNoMem; rem >= minNameAll {
		return rem, colHW, 0, colStatus, 0
	}

	fixedStatusOnly := caretW + 1 + colStatus
	if rem := innerW - fixedStatusOnly; rem >= minNameSt {
		return rem, 0, 0, colStatus, 0
	}

	return max(0, innerW-caretW), 0, 0, 0, 0
}

func (m Model) renderTableRow(r SessionRow, selected bool, innerW, nameW, hwW, memW, statusW, actW int) string {
	caret := "  "
	nameStyle := m.styles.rowNormal
	if r.IsOrphan() {
		nameStyle = m.styles.badgeOrphan
	}
	if selected {
		caret = m.styles.rowCaret.Render("▸ ")
		nameStyle = m.styles.rowSelected
	}

	if nameW == 0 {
		plain := " "
		if selected {
			plain = "▸"
		}
		return nameStyle.Render(truncateDisplay(plain, innerW))
	}

	cols := []string{caret + nameStyle.Render(padRight(truncateDisplay(r.DisplayName(), nameW), nameW))}
	if hwW > 0 {
		cols = append(cols, m.styleHardware(r.Accelerator, r.Variant, hwW))
	}
	if memW > 0 {
		cols = append(cols, m.styleShape(r.MachineShape, memW))
	}
	if statusW > 0 {
		cols = append(cols, m.styleStatus(r, statusW))
	}
	if actW > 0 {
		actText := "—"
		if r.LastExecution != nil {
			actText = r.LastExecution.File
			if r.LastExecution.Cell != "" {
				actText += " (" + r.LastExecution.Cell + ")"
			}
		} else if r.Kind == RowOrphan {
			actText = r.Endpoint
		}
		cols = append(cols, m.styles.muted.Render(padRight(truncateDisplay(actText, actW), actW)))
	}
	return strings.Join(cols, " ")
}

func (m Model) styleHardware(acc, variant string, width int) string {
	label := padRight(truncateDisplay(cli.HardwareDisplayLabel(acc), width), width)
	switch variant {
	case cli.VariantGPU:
		return m.styles.badgeGPU.Render(label)
	case cli.VariantTPU:
		return m.styles.badgeTPU.Render(label)
	default:
		return m.styles.badgeCPU.Render(label)
	}
}

func (m Model) styleShape(shape string, width int) string {
	label := padRight(truncateDisplay(shape, width), width)
	if strings.EqualFold(shape, cli.ShapeHighRAM) {
		return m.styles.badgeHighRAM.Render(label)
	}
	return m.styles.badgeStandard.Render(label)
}

func (m Model) styleStatus(r SessionRow, width int) string {
	text := r.StatusText()
	switch r.Kind {
	case RowProvisioning, RowStopping:
		prefix := m.spinner.View() + " "
		prefixW := lipgloss.Width(prefix)
		if width <= prefixW {
			return m.styles.badgePending.Render(padRight(truncateDisplay(text, width), width))
		}
		avail := width - prefixW
		return prefix + m.styles.badgePending.Render(padRight(truncateDisplay(text, avail), avail))
	case RowOrphan:
		return m.styles.badgeOrphan.Render(padRight(truncateDisplay(text, width), width))
	default:
		if r.Running != "" {
			return m.styles.badgeBusy.Render(padRight(truncateDisplay(text, width), width))
		}
		return m.styles.badgeIdle.Render(padRight(truncateDisplay(text, width), width))
	}
}

func (m Model) renderDetail(width, height int) string {
	innerW := max(1, width-4)
	labelW := 12
	valW := max(1, innerW-labelW-1)

	row, ok := m.selectedRow()
	if !ok {
		content := m.styles.panelTitle.Render("SESSION DETAIL") + "\n\n" +
			m.styles.muted.Render("Select a session to inspect details")
		return m.styles.panelBox.Width(width).Height(height).Render(content)
	}

	var trackBadge string
	switch {
	case row.Kind == RowProvisioning:
		trackBadge = m.styles.badgePending.Render("Provisioning")
	case row.Kind == RowStopping:
		trackBadge = m.styles.badgePending.Render("Stopping")
	case row.IsOrphan():
		trackBadge = m.styles.orphanTag.Render("Orphan (untracked locally)")
	default:
		trackBadge = m.styles.trackedTag.Render("Tracked")
	}

	field := func(label, val string) string {
		return m.styles.detailLabel.Render(padRight(label, labelW)) + " " + val
	}

	hwSummary := fmt.Sprintf("%s (%s) · %s", cli.HardwareDisplayLabel(row.Accelerator), row.Variant, row.MachineShape)
	endpoint := row.Endpoint
	if endpoint == "" {
		endpoint = "—"
	}
	connectURL := row.ConnectURL
	if connectURL == "" {
		connectURL = "—"
	}

	lastExec := "—"
	if row.LastExecution != nil {
		lastExec = row.LastExecution.File
		if row.LastExecution.Cell != "" {
			lastExec += " · cell " + row.LastExecution.Cell
		}
		if row.LastExecution.Timestamp != "" {
			lastExec += " @ " + row.LastExecution.Timestamp
		}
	}

	tokenStatus := "—"
	if row.TokenExpiresAt != nil {
		rem := row.TokenExpiresAt.Sub(m.deps.Now())
		if rem <= 0 {
			tokenStatus = m.styles.toastError.Render("expired")
		} else {
			tokenStatus = m.styles.detailValue.Render("expires in " + formatDurationShort(rem))
		}
	}

	lines := []string{
		m.styles.panelTitle.Render("SESSION DETAIL"),
		field("Name", m.styles.email.Render(truncateDisplay(row.DisplayName(), valW))),
		field("Tracking", trackBadge),
		field("Hardware", m.styles.detailValue.Render(truncateDisplay(hwSummary, valW))),
		field("Status", m.styles.detailValue.Render(truncateDisplay(row.StatusText(), valW))),
		field("Endpoint", m.styles.detailValue.Render(truncateDisplay(endpoint, valW))),
		field("Connect URL", m.styles.muted.Render(truncateDisplay(connectURL, valW))),
		field("Last Exec", m.styles.detailValue.Render(truncateDisplay(lastExec, valW))),
		field("Proxy Token", tokenStatus),
	}

	maxLines := max(2, height-2)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return m.styles.panelBox.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

func (m Model) renderFooter(width int) string {
	var lines []string
	if m.toastText != "" {
		lines = append(lines, m.renderToastLine(width))
	}

	row, hasSel := m.selectedRow()
	canTracked := hasSel && row.Kind == RowTracked
	canURL := hasSel && row.ConnectURL != ""

	hints := []keyHint{
		{"j/k", "move", hasSel},
		{"l", "logs", canTracked},
		{"n", "new", true},
		{"d", "stop", canTracked},
		{"s", "ssh", canTracked},
		{"o", "open", canURL},
		{"c", "copy", canURL},
		{"i", "detail", true},
		{"r", "refresh", true},
		{"a", "login", errors.Is(m.authErr, cli.ErrNotAuthenticated)},
		{"?", "help", true},
		{"q", "quit", true},
	}
	lines = append(lines, m.renderHintsLine(width, hints))
	return strings.Join(lines, "\n")
}

func (m Model) renderToastLine(width int) string {
	st := m.styles.toastInfo
	switch m.toastLevel {
	case toastError:
		st = m.styles.toastError
	case toastWarn:
		st = m.styles.toastWarn
	}
	return " " + st.Render(truncateDisplay(m.toastText, max(10, width-2)))
}

func (m Model) renderHintsLine(width int, hints []keyHint) string {
	var rendered []string
	usedW := 1
	for _, h := range hints {
		var item string
		if h.enabled {
			item = m.styles.keyKey.Render(h.key) + " " + m.styles.keyLabel.Render(h.label)
		} else {
			item = m.styles.keyDim.Render(h.key + " " + h.label)
		}
		sepW := 0
		if len(rendered) > 0 {
			sepW = 3
		}
		itemW := lipgloss.Width(item)
		if usedW+sepW+itemW > width {
			break
		}
		rendered = append(rendered, item)
		usedW += sepW + itemW
	}
	return " " + strings.Join(rendered, m.styles.muted.Render(" · "))
}

func formatETA(hours float64) string {
	if hours < 1 {
		mins := max(1, int(hours*60))
		return fmt.Sprintf("%dm left", mins)
	}
	if hours < 10 {
		return fmt.Sprintf("%.1fh left", hours)
	}
	return fmt.Sprintf("%.0fh left", hours)
}

func formatAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	secs := int(d.Seconds())
	if secs < 2 {
		return "just now"
	}
	if secs < 60 {
		return fmt.Sprintf("%ds ago", secs)
	}
	return fmt.Sprintf("%dm ago", secs/60)
}

func formatDurationShort(d time.Duration) string {
	mins := int(d.Minutes())
	if mins < 1 {
		return fmt.Sprintf("%ds", max(1, int(d.Seconds())))
	}
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	return fmt.Sprintf("%dh%02dm", mins/60, mins%60)
}

func truncateDisplay(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	var b strings.Builder
	cur := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if cur+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	b.WriteRune('…')
	return b.String()
}

func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}
