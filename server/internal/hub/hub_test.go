package hub

import (
	"fmt"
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

func TestSnapshotReadOnlyEmptyRoomReapingAndMaxRooms(t *testing.T) {
	h := New("serve")
	h.memberTTL = 50 * time.Millisecond

	// Snapshot on non-existent rooms must be read-only and never allocate in h.rooms.
	for i := 0; i < 10; i++ {
		snap := h.Snapshot(fmt.Sprintf("ghost-%d", i))
		if snap.Room != fmt.Sprintf("ghost-%d", i) || snap.Agents == nil || len(snap.Agents) != 0 {
			t.Fatalf("unexpected ghost snapshot: %+v", snap)
		}
	}
	h.mu.Lock()
	roomCount := len(h.rooms)
	h.mu.Unlock()
	if roomCount != 0 {
		t.Fatalf("expected 0 allocated rooms after Snapshot calls, got %d", roomCount)
	}

	// Ephemeral room with expired member and unsubscribed viewer must be deleted by reapExpired.
	_, _, unsub := h.Subscribe("ephemeral")
	h.SetMemberAgents("ephemeral", "pub-1", "bob", []protocol.AgentSnapshot{
		{ID: "a1", Provider: protocol.ProviderCodex, Name: "proj", State: protocol.StateRunning, ToolKind: "Bash"},
	}, false)
	unsub()

	h.reapExpired(time.Now().Add(100 * time.Millisecond))
	h.mu.Lock()
	_, exists := h.rooms["ephemeral"]
	h.mu.Unlock()
	if exists {
		t.Fatal("expected empty ephemeral room to be deleted from h.rooms")
	}

	// Enforce maxRooms cap against unbounded room creation.
	for i := 0; i < maxRooms+20; i++ {
		h.SetMemberAgents(fmt.Sprintf("room-%d", i), "pub", "owner", []protocol.AgentSnapshot{
			{ID: "a1", Provider: protocol.ProviderClaude, Name: "work", State: protocol.StateThinking},
		}, true)
	}
	h.mu.Lock()
	cappedCount := len(h.rooms)
	h.mu.Unlock()
	if cappedCount != maxRooms {
		t.Fatalf("expected rooms capped at %d, got %d", maxRooms, cappedCount)
	}
}

func TestHeartbeatDeduplicationSkipsRedundantBroadcasts(t *testing.T) {
	h := New("serve")
	h.memberTTL = 80 * time.Millisecond

	_, ch, unsub := h.Subscribe("studio")
	defer unsub()

	payload := []protocol.AgentSnapshot{
		{
			ID:           "a1",
			Provider:     protocol.ProviderClaude,
			Name:         "deskclub",
			State:        protocol.StateEditing,
			ToolKind:     "Edit",
			Intensity:    2,
			RecentTokens: 500,
		},
	}

	h.SetMemberAgents("studio", "pub-1", "kai", payload, false)
	first := <-ch
	if first.Revision != 1 {
		t.Fatalf("expected revision 1, got %d", first.Revision)
	}

	// Wait 40ms, send identical heartbeats, then reap at +60ms from start (20ms after heartbeat < 80ms TTL).
	time.Sleep(40 * time.Millisecond)
	for i := 0; i < 3; i++ {
		h.SetMemberAgents("studio", "pub-1", "kai", payload, false)
	}

	select {
	case unexpected := <-ch:
		t.Fatalf("expected no broadcast on identical heartbeat, got %+v", unexpected)
	default:
	}

	if snap := h.Snapshot("studio"); snap.Revision != 1 {
		t.Fatalf("expected revision to stay 1 on heartbeats, got %d", snap.Revision)
	}

	// Verify lastSeen was refreshed by the deduplicated heartbeat.
	h.reapExpired(time.Now().Add(20 * time.Millisecond))
	if snap := h.Snapshot("studio"); len(snap.Agents) != 1 {
		t.Fatalf("expected publisher lastSeen refreshed on heartbeat, got %+v", snap)
	}

	// Changing state must increment revision and broadcast.
	payload[0].State = protocol.StateWaiting
	payload[0].ToolKind = "Wait"
	h.SetMemberAgents("studio", "pub-1", "kai", payload, false)
	second := <-ch
	if second.Revision != 2 || second.Agents[0].State != protocol.StateWaiting {
		t.Fatalf("expected revision 2 waiting broadcast, got %+v", second)
	}
}

func TestDuplicateAndLongAgentIDsAreDisambiguatedWithoutFeedSpam(t *testing.T) {
	h := New("serve")
	_, ch, unsub := h.Subscribe("studio")
	defer unsub()

	payload := []protocol.AgentSnapshot{
		{ID: "workspace-organization-service-a1", Provider: protocol.ProviderClaude, Name: "svc-a1", State: protocol.StateEditing, ToolKind: "Edit", RecentTokens: 100},
		{ID: "workspace-organization-service-a2", Provider: protocol.ProviderCodex, Name: "svc-a2", State: protocol.StateRunning, ToolKind: "Bash", RecentTokens: 200},
		{ID: "dup", Provider: protocol.ProviderClaude, Name: "first", State: protocol.StateReading, ToolKind: "Read", RecentTokens: 300},
		{ID: "dup", Provider: protocol.ProviderCodex, Name: "second", State: protocol.StateWaiting, ToolKind: "Wait", RecentTokens: 400},
	}

	h.SetMemberAgents("studio", "pub-1", "kai", payload, false)
	first := <-ch
	if len(first.Agents) != 4 {
		t.Fatalf("expected 4 agents, got %d", len(first.Agents))
	}
	seen := make(map[string]struct{}, 4)
	for _, a := range first.Agents {
		if _, exists := seen[a.ID]; exists {
			t.Fatalf("duplicate sanitized agent ID %q in snapshot: %+v", a.ID, first.Agents)
		}
		seen[a.ID] = struct{}{}
	}
	if len(first.Feed) != 4 {
		t.Fatalf("expected 4 initial feed entries, got %d", len(first.Feed))
	}

	// Updating token count without changing any ActivityState must NOT emit phantom feed transitions.
	payload[0].RecentTokens = 150
	h.SetMemberAgents("studio", "pub-1", "kai", payload, false)
	second := <-ch
	if len(second.Feed) != 4 || second.Feed[0].ID != first.Feed[0].ID {
		t.Fatalf("expected no phantom feed transitions when states are unchanged, got %+v vs %+v", second.Feed, first.Feed)
	}
}

