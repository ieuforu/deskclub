package watcher

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

// Watcher polls local Claude Code and Codex session transcripts and emits changes.
type Watcher struct {
	scanner  *Scanner
	interval time.Duration
}

// New creates a Watcher with a 1-second polling interval.
func New(owner string, privateMode bool) *Watcher {
	return &Watcher{
		scanner:  NewScanner(DefaultAgentPaths(), owner, privateMode),
		interval: time.Second,
	}
}

// Run polls until ctx is cancelled, calling onUpdate whenever the sanitized snapshot changes.
func (w *Watcher) Run(ctx context.Context, onUpdate func([]protocol.AgentSnapshot)) {
	var lastDigest string
	emit := func() {
		agents := w.scanner.Scan(time.Now())
		b, err := json.Marshal(agents)
		if err != nil {
			return
		}
		digest := string(b)
		if digest == lastDigest {
			return
		}
		lastDigest = digest
		onUpdate(agents)
	}

	emit()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			emit()
		}
	}
}
