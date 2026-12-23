package tui

import (
	"cmp"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
)

type Backend interface {
	ListSessions(ctx context.Context) ([]cli.Session, error)
	GetUsage(ctx context.Context) (cli.Usage, error)
	Whoami(ctx context.Context) (cli.Account, error)
	CreateSession(ctx context.Context, opts cli.CreateOpts) error
	StopSession(ctx context.Context, name string) error
	SSHCommand(name string) (*exec.Cmd, error)
	LoginCommand() (*exec.Cmd, error)
	StartTail(ctx context.Context, session, remotePath string) (<-chan cli.TailEvent, error)
}

type LocalReader interface {
	ReadSessions() (map[string]local.SessionMeta, error)
	ReadHistoryLines(session string, maxLines int) ([]string, error)
}

type RowKind int

const (
	RowTracked RowKind = iota
	RowOrphan
	RowProvisioning
	RowStopping
)

type SessionRow struct {
	Kind           RowKind
	PendingID      string
	Name           string
	Endpoint       string
	Accelerator    string
	Variant        string
	MachineShape   string
	Running        string
	LastExecution  *local.LastExecution
	TokenExpiresAt *time.Time
	ConnectURL     string
}

func (r SessionRow) SelectionKey() string {
	if r.Endpoint != "" {
		return r.Endpoint
	}
	return "pending:" + r.PendingID
}

func (r SessionRow) DisplayName() string {
	if r.Kind == RowOrphan || r.Name == "" || r.Name == "?" {
		return "[?]"
	}
	return r.Name
}

func (r SessionRow) IsOrphan() bool {
	return r.Kind == RowOrphan || (r.Kind == RowStopping && (r.Name == "" || r.Name == "?" || r.Name == "[?]"))
}

func (r SessionRow) StatusText() string {
	switch r.Kind {
	case RowProvisioning:
		return "Provisioning..."
	case RowStopping:
		return "Stopping..."
	case RowOrphan:
		return "ORPHAN"
	default:
		if r.Running != "" {
			return fmt.Sprintf("BUSY (%s)", r.Running)
		}
		return "IDLE"
	}
}

func buildRows(
	remote []cli.Session,
	meta map[string]local.SessionMeta,
	pending []SessionRow,
	stopping map[string]bool,
) []SessionRow {
	// match local metadata by endpoint so reused session names never bleed across VMs
	metaByEndpoint := make(map[string]local.SessionMeta, len(meta))
	for _, s := range meta {
		if s.Endpoint != "" {
			metaByEndpoint[s.Endpoint] = s
		}
	}

	rows := make([]SessionRow, 0, len(remote)+len(pending))
	for _, s := range remote {
		row := SessionRow{
			Endpoint:     s.Endpoint,
			Accelerator:  s.Accelerator,
			Variant:      s.Variant,
			MachineShape: s.MachineShape,
			ConnectURL:   cli.ConnectURL(s.Endpoint),
		}
		if s.IsOrphan() {
			row.Kind = RowOrphan
			row.Name = "?"
		} else {
			row.Kind = RowTracked
			row.Name = s.Name
		}
		if m, ok := metaByEndpoint[s.Endpoint]; ok {
			row.Running = m.Running
			row.LastExecution = m.LastExecution
			row.TokenExpiresAt = m.TokenExpiresAt
		}
		if stopping[s.Endpoint] {
			row.Kind = RowStopping
		}
		rows = append(rows, row)
	}

	rows = append(rows, pending...)

	slices.SortStableFunc(rows, func(a, b SessionRow) int {
		if r := cmp.Compare(rowSortGroup(a), rowSortGroup(b)); r != 0 {
			return r
		}
		switch rowSortGroup(a) {
		case 0:
			if r := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); r != 0 {
				return r
			}
			if r := cmp.Compare(a.Name, b.Name); r != 0 {
				return r
			}
			return cmp.Compare(a.Endpoint, b.Endpoint)
		case 1:
			return cmp.Compare(a.Endpoint, b.Endpoint)
		default:
			return cmp.Compare(a.PendingID, b.PendingID)
		}
	})

	return rows
}

func rowSortGroup(r SessionRow) int {
	switch r.Kind {
	case RowProvisioning:
		return 2
	case RowOrphan:
		return 1
	case RowStopping:
		if r.Name == "" || r.Name == "?" || r.Name == "[?]" {
			return 1
		}
		return 0
	default:
		return 0
	}
}

type toastLevel int

const (
	toastInfo toastLevel = iota
	toastWarn
	toastError
)

type viewMode int

const (
	viewDashboard viewMode = iota
	viewLogs
)

type modalKind int

const (
	modalNone modalKind = iota
	modalNew
	modalConfirm
	modalHelp
)

type sessionsLoadedMsg struct {
	gen      int
	sessions []cli.Session
	local    map[string]local.SessionMeta
	syncedAt time.Time
	err      error
}

type usageLoadedMsg struct {
	gen   int
	usage cli.Usage
	err   error
}

type identityLoadedMsg struct {
	gen     int
	account cli.Account
	err     error
}

type pollTickMsg struct {
	gen int
}

type uiTickMsg time.Time

type toastClearMsg struct {
	gen int
}

type sessionCreatedMsg struct {
	pendingID string
	name      string
	opts      cli.CreateOpts
	err       error
}

type sessionStoppedMsg struct {
	target SessionRow
	err    error
}

type sshFinishedMsg struct {
	name string
	err  error
}

type loginFinishedMsg struct {
	err error
}

type urlOpenedMsg struct {
	err error
}

type historyLoadedMsg struct {
	session string
	lines   []string
	err     error
}

type tailStartedMsg struct {
	gen int
	ch  <-chan cli.TailEvent
	err error
}

type tailEventMsg struct {
	gen    int
	event  cli.TailEvent
	closed bool
}
