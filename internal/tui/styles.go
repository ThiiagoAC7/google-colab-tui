package tui

import "charm.land/lipgloss/v2"

type uiStyles struct {
	appBadge       lipgloss.Style
	headerBox      lipgloss.Style
	panelBox       lipgloss.Style
	panelTitle     lipgloss.Style
	email          lipgloss.Style
	muted          lipgloss.Style
	cuBalance      lipgloss.Style
	cuLow          lipgloss.Style
	cuBurning      lipgloss.Style
	tableHeader    lipgloss.Style
	rowCaret       lipgloss.Style
	rowSelected    lipgloss.Style
	rowNormal      lipgloss.Style
	badgeIdle      lipgloss.Style
	badgeBusy      lipgloss.Style
	badgeOrphan    lipgloss.Style
	badgePending   lipgloss.Style
	badgeGPU       lipgloss.Style
	badgeTPU       lipgloss.Style
	badgeCPU       lipgloss.Style
	badgeHighRAM   lipgloss.Style
	badgeStandard  lipgloss.Style
	authBanner     lipgloss.Style
	toastInfo      lipgloss.Style
	toastWarn      lipgloss.Style
	toastError     lipgloss.Style
	keyKey         lipgloss.Style
	keyLabel       lipgloss.Style
	keyDim         lipgloss.Style
	detailLabel    lipgloss.Style
	detailValue    lipgloss.Style
	trackedTag     lipgloss.Style
	orphanTag      lipgloss.Style
	tabActive      lipgloss.Style
	tabInactive    lipgloss.Style
	modalBox       lipgloss.Style
	modalDangerBox lipgloss.Style
	modalTitle     lipgloss.Style
	modalDanger    lipgloss.Style
	fieldActive    lipgloss.Style
	fieldLabel     lipgloss.Style
	pillActive     lipgloss.Style
	pillInactive   lipgloss.Style
	buttonActive   lipgloss.Style
	buttonDanger   lipgloss.Style
	buttonInactive lipgloss.Style
}

func defaultStyles() uiStyles {
	return uiStyles{
		appBadge: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Black).
			Background(lipgloss.BrightCyan).
			Padding(0, 1),
		headerBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.BrightBlack).
			Padding(0, 1),
		panelBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.BrightBlack).
			Padding(0, 1),
		panelTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		email: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.White),
		muted: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack),
		cuBalance: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Green),
		cuLow: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightRed),
		cuBurning: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Yellow),
		tableHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightBlack),
		rowCaret: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		rowSelected: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		rowNormal: lipgloss.NewStyle().
			Foreground(lipgloss.White),
		badgeIdle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Green),
		badgeBusy: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Yellow),
		badgeOrphan: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Red),
		badgePending: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		badgeGPU: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Magenta),
		badgeTPU: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightBlue),
		badgeCPU: lipgloss.NewStyle().
			Foreground(lipgloss.White),
		badgeHighRAM: lipgloss.NewStyle().
			Foreground(lipgloss.Yellow),
		badgeStandard: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack),
		authBanner: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Red).
			Foreground(lipgloss.BrightRed).
			Bold(true).
			Padding(0, 1),
		toastInfo: lipgloss.NewStyle().
			Foreground(lipgloss.BrightCyan),
		toastWarn: lipgloss.NewStyle().
			Foreground(lipgloss.Yellow),
		toastError: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightRed),
		keyKey: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		keyLabel: lipgloss.NewStyle().
			Foreground(lipgloss.White),
		keyDim: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack),
		detailLabel: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack),
		detailValue: lipgloss.NewStyle().
			Foreground(lipgloss.White),
		trackedTag: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Green),
		orphanTag: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Red),
		tabActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Black).
			Background(lipgloss.BrightCyan).
			Padding(0, 1),
		tabInactive: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack).
			Padding(0, 1),
		modalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.BrightCyan).
			Padding(1, 2),
		modalDangerBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Red).
			Padding(1, 2),
		modalTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		modalDanger: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightRed),
		fieldActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.BrightCyan),
		fieldLabel: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack),
		pillActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Black).
			Background(lipgloss.BrightCyan).
			Padding(0, 1),
		pillInactive: lipgloss.NewStyle().
			Foreground(lipgloss.White).
			Padding(0, 1),
		buttonActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Black).
			Background(lipgloss.BrightCyan).
			Padding(0, 1),
		buttonDanger: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.White).
			Background(lipgloss.Red).
			Padding(0, 1),
		buttonInactive: lipgloss.NewStyle().
			Foreground(lipgloss.BrightBlack).
			Padding(0, 1),
	}
}
