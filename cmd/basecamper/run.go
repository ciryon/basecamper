package main

import (
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/config"
	"github.com/ciryon/basecamper/internal/ui"
)

func run(c bc.Client, cfg config.Config) error {
	m := ui.New(c, cfg.WriteAllow, cfg.Theme)
	m.Images = !cfg.NoImages
	m.Avatars = !cfg.NoAvatars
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
	default:
		if tmuxOverKitty() {
			opts = append(opts, tea.WithImageProtocol(tea.ImageProtocolKitty))
		}
	}
	_, err := tea.NewProgram(m, opts...).Run()
	return err
}

// tmuxOverKitty reports whether basecamper runs in tmux inside a terminal
// that draws Kitty graphics, going by what tmux says about its client.
//
// Bubble Tea finds this out by asking the terminal through tmux, and the
// answer goes to whichever pane is active: when that is not ours it is lost,
// and pictures are sent in a way the terminal cannot draw.
func tmuxOverKitty() bool {
	if os.Getenv("TMUX") == "" {
		return false
	}
	ask := func(args ...string) string {
		out, _ := exec.Command("tmux", args...).Output()
		return strings.ToLower(strings.TrimSpace(string(out)))
	}
	if pass := ask("show-options", "-Apv", "allow-passthrough"); pass == "" || pass == "off" {
		return false
	}
	term := ask("display-message", "-p", "#{client_termname}")
	return strings.Contains(term, "ghostty") || strings.Contains(term, "kitty")
}
