// Package config loads basecamper's settings.
package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Config is the content of ~/.config/basecamper/config.toml.
type Config struct {
	// TokenCommand prints a Basecamp access token on stdout. It is run through
	// sh -c, so it can be e.g. "ssh somehost basecamp auth token".
	TokenCommand string `toml:"token_command"`
	// Account is the numeric Basecamp account ID.
	Account string `toml:"account"`
	// BaseURL of the API; empty means the SDK default.
	BaseURL string `toml:"base_url"`
	// Theme is auto (Omarchy's current theme, else the terminal's colours),
	// terminal, or a built-in palette: ember, moss, dusk.
	Theme string `toml:"theme"`
	// WriteAllow lists the project IDs basecamper may post in. Empty means
	// no restriction. When set, posting anywhere else (including pings) is
	// refused before any request is made.
	WriteAllow []int64 `toml:"write_allow"`
	// NoImages turns off image thumbnails in chats.
	NoImages bool `toml:"no_images"`
	// NoAvatars turns off people's pictures next to their names.
	NoAvatars bool `toml:"no_avatars"`
	// ImageProtocol forces how pictures are drawn: kitty, sixel, iterm2 or
	// halfblocks. Empty lets the terminal be detected.
	ImageProtocol string `toml:"image_protocol"`
}

// Path returns the config file location.
func Path() string {
	if p := os.Getenv("BASECAMPER_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "basecamper", "config.toml")
}

// Load reads the config file; a missing file yields the defaults.
func Load() (Config, error) {
	c := Config{TokenCommand: "basecamp auth token", Theme: "auto"}
	_, err := toml.DecodeFile(Path(), &c)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if v := os.Getenv("BASECAMPER_ACCOUNT"); v != "" {
		c.Account = v
	}
	return c, nil
}

// CacheDir is where HTTP cache entries are kept.
func CacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "basecamper")
}
