package hub

import (
	"testing"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

func TestHubAtomicSubscribeSanitizationAndReap(t *testing.T) {
	h := New("serve")
	h.memberTTL = 50 * time.Millisecond

	snap, ch, unsub := h.Subscribe("studio")
	defer unsub()
	if snap.Revision != 0 || len(snap.Agents) != 0 {
		t.Fatalf("expected empty initial room, got %+v", snap)
	}

	h.SetMemberAgents("studio", "pub-1", "alice/bad", []protocol.AgentSnapshot{
		{
			ID:         "a1",
			Provider:   protocol.ProviderClaude,
			Name:       "my/repo",
			State:      protocol.StateEditing,
			ToolKind:   "Edit",
			StatusText: "SHOULD_BE_REPLACED_BY_TEMPLATE",
			Intensity:  99,
		},
	}, false)

	update := <-ch
	if update.Revision != 1 || len(update.Agents) != 1 {
		t.Fatalf("unexpected update: %+v", update)
	}
	agent := update.Agents[0]
	if agent.StatusText != "Editing files" {
		t.Fatalf("expected templated status text, got %q", agent.StatusText)
	}
	if agent.Intensity != 3 {
		t.Fatalf("expected clamped intensity 3, got %d", agent.Intensity)
	}
	if agent.Owner != "alicebad" || agent.Name != "myrepo" {
		t.Fatalf("expected sanitized owner/name, got %q / %q", agent.Owner, agent.Name)
	}
	if len(update.Feed) != 1 {
		t.Fatalf("expected 1 feed entry, got %d", len(update.Feed))
	}

	// Reap expired publisher.
	h.reapExpired(time.Now().Add(100 * time.Millisecond))
	afterReap := <-ch
	if len(afterReap.Agents) != 0 {
		t.Fatalf("expected agents reaped after TTL, got %+v", afterReap.Agents)
	}
}
