package main

import (
	tea "charm.land/bubbletea/v2"

	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/config"
	"github.com/ciryon/basecamper/internal/ui"
)

func run(c bc.Client, cfg config.Config) error {
	m := ui.New(c, cfg.WriteAllow, cfg.Theme)
	m.Images = !cfg.NoImages
	var opts []tea.ProgramOption
	switch cfg.ImageProtocol {
	case "kitty":
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolKitty))
	case "sixel":
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolSixel))
	case "iterm2":
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolITerm2))
	case "halfblocks":
		opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolHalfBlocks))
	}
	_, err := tea.NewProgram(m, opts...).Run()
	return err
}
