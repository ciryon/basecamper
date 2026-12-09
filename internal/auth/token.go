// Package auth obtains Basecamp access tokens by running a command.
package auth

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ttl is how long a fetched token is reused. Access tokens are short-lived
// and the command (basecamp auth token) refreshes them itself, so we simply
// ask again every few minutes.
const ttl = 5 * time.Minute

// CommandProvider implements the SDK's TokenProvider by running a shell command.
type CommandProvider struct {
	Command string

	mu      sync.Mutex
	token   string
	fetched time.Time
	now     func() time.Time
	run     func(ctx context.Context, command string) (string, error)
}

// New returns a provider for the given command. If BASECAMP_TOKEN is set it
// is used as-is and the command is never run.
func New(command string) *CommandProvider {
	return &CommandProvider{Command: command, now: time.Now, run: runShell}
}

// AccessToken returns a cached token or runs the command for a new one.
func (p *CommandProvider) AccessToken(ctx context.Context) (string, error) {
	if t := os.Getenv("BASECAMP_TOKEN"); t != "" {
		return t, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && p.now().Sub(p.fetched) < ttl {
		return p.token, nil
	}
	t, err := p.run(ctx, p.Command)
	if err != nil {
		if p.token != "" {
			// Keep going on the old token; it may still be valid.
			return p.token, nil
		}
		return "", err
	}
	p.token, p.fetched = t, p.now()
	return t, nil
}

// Invalidate drops the cached token so the next call fetches a new one.
func (p *CommandProvider) Invalidate() {
	p.mu.Lock()
	p.token = ""
	p.mu.Unlock()
}

func runShell(ctx context.Context, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("token command %q failed: %s", command, msg)
	}
	t := strings.TrimSpace(string(out))
	if t == "" {
		return "", fmt.Errorf("token command %q printed nothing", command)
	}
	return t, nil
}
