// Command basecamper is a chat-first terminal UI for Basecamp.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/ciryon/basecamper/internal/auth"
	"github.com/ciryon/basecamper/internal/bc"
	"github.com/ciryon/basecamper/internal/config"
	"github.com/ciryon/basecamper/internal/demo"
)

func main() {
	check := flag.Bool("check", false, "verify auth and print account counts, then exit")
	demoMode := flag.Bool("demo", false, "try basecamper with a made-up account; nothing reaches Basecamp")
	flag.Parse()

	if *demoMode {
		cfg, _ := config.Load() // theme and picture settings still apply
		cfg.WriteAllow = nil
		if err := run(demo.New(), cfg); err != nil {
			fatal("%v", err)
		}
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fatal("config %s: %v", config.Path(), err)
	}
	if cfg.Account == "" {
		fatal("no account set: add `account = \"<id>\"` to %s (see `basecamp auth status`)", config.Path())
	}
	client := bc.Guard(bc.NewSDK(cfg.BaseURL, cfg.Account, config.CacheDir(), auth.New(cfg.TokenCommand)), cfg.WriteAllow)

	if *check {
		if err := runCheck(client); err != nil {
			fatal("%v", err)
		}
		return
	}
	if err := run(client, cfg); err != nil {
		fatal("%v", err)
	}
}

func runCheck(c bc.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	me, err := c.Me(ctx)
	if err != nil {
		return err
	}
	projects, err := c.Projects(ctx)
	if err != nil {
		return err
	}
	fires, err := c.Campfires(ctx)
	if err != nil {
		return err
	}
	pings, err := c.Pings(ctx)
	if err != nil {
		return err
	}
	unreads, err := c.Unreads(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("signed in as %s (%d)\n%d projects, %d campfires, %d pings, %d unread rooms\n",
		me.Name, me.ID, len(projects), len(fires), len(pings), len(unreads))
	return nil
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "basecamper: "+format+"\n", a...)
	os.Exit(1)
}
