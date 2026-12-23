package cli

import (
	"errors"
	"net/url"
	"strings"
)

const (
	DefaultBaseURL       = "https://colab.research.google.com"
	DefaultRemoteLogPath = "/content/debug.log"

	VariantDefault = "DEFAULT"
	VariantGPU     = "GPU"
	VariantTPU     = "TPU"

	AcceleratorNone = "NONE"
	AcceleratorT4   = "T4"
	AcceleratorL4   = "L4"
	AcceleratorG4   = "G4"
	AcceleratorA100 = "A100"
	AcceleratorH100 = "H100"
	AcceleratorV5E1 = "V5E1"
	AcceleratorV6E1 = "V6E1"

	ShapeStandard = "Standard"
	ShapeHighRAM  = "High-RAM"
)

var (
	ErrNotInstalled     = errors.New("colab-cli is not installed")
	ErrNotAuthenticated = errors.New("colab-cli authentication required")
)

type HardwarePreset struct {
	Label       string
	Variant     string
	Accelerator string
}

var HardwarePresets = []HardwarePreset{
	{Label: "CPU", Variant: VariantDefault, Accelerator: AcceleratorNone},
	{Label: "T4", Variant: VariantGPU, Accelerator: AcceleratorT4},
	{Label: "L4", Variant: VariantGPU, Accelerator: AcceleratorL4},
	{Label: "G4", Variant: VariantGPU, Accelerator: AcceleratorG4},
	{Label: "A100", Variant: VariantGPU, Accelerator: AcceleratorA100},
	{Label: "H100", Variant: VariantGPU, Accelerator: AcceleratorH100},
	{Label: "V5E1", Variant: VariantTPU, Accelerator: AcceleratorV5E1},
	{Label: "V6E1", Variant: VariantTPU, Accelerator: AcceleratorV6E1},
}

func IsHighMemOnly(accelerator string) bool {
	switch strings.ToUpper(strings.TrimSpace(accelerator)) {
	case AcceleratorL4, AcceleratorV5E1, AcceleratorV6E1:
		return true
	default:
		return false
	}
}

func HardwareDisplayLabel(accelerator string) string {
	acc := strings.ToUpper(strings.TrimSpace(accelerator))
	if acc == "" || acc == AcceleratorNone {
		return "CPU"
	}
	return acc
}

type Session struct {
	Name         string
	Endpoint     string
	Accelerator  string
	Variant      string
	MachineShape string
}

func (s Session) IsOrphan() bool {
	return s.Name == "" || s.Name == "?"
}

type Usage struct {
	Balance     float64
	RateHourly  float64
	ActiveCount int
}

func (u Usage) HoursRemaining() (float64, bool) {
	if u.RateHourly <= 0 {
		return 0, false
	}
	return u.Balance / u.RateHourly, true
}

type Account struct {
	Provider  string
	Email     string
	ExpiresIn string
}

type CreateOpts struct {
	Name        string
	Variant     string
	Accelerator string
	HighMem     bool
}

func ConnectURL(endpoint string) string {
	if endpoint == "" {
		return ""
	}
	tunPath := "/tun/m/" + endpoint
	return DefaultBaseURL + "/notebooks/empty.ipynb?dbu=" + url.PathEscape(tunPath) + "#datalabBackendUrl=" + DefaultBaseURL + tunPath
}
