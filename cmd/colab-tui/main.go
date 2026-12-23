package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/ThiiagoAC7/google-colab-tui/internal/cli"
	"github.com/ThiiagoAC7/google-colab-tui/internal/local"
	"github.com/ThiiagoAC7/google-colab-tui/internal/tui"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("colab-tui %s\n", version)
		return
	}

	reader, err := local.DefaultReader()
	if err != nil {
		fmt.Fprintf(os.Stderr, "colab-tui: %v\n", err)
		os.Exit(1)
	}

	model := tui.NewModel(tui.Deps{
		Backend: cli.NewRunner(),
		Local:   reader,
	})

	if _, err := tea.NewProgram(model).Run(); err != nil {
		fmt.Fprintf(os.Stderr, "colab-tui: %v\n", err)
		os.Exit(1)
	}
}
