package hub

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

const (
	subscriberQueueSize = 32
	maxFeedEntries      = 20
	maxAgentsPerMember  = 16
	defaultMemberTTL    = 15 * time.Second
)

type memberBucket struct {
	owner      string
	persistent bool
	lastSeen   time.Time
	agents     []protocol.AgentSnapshot
}

type roomState struct {
	name        string
	revision    int64
	demoEnabled bool
	members     map[string]*memberBucket
	lastStates  map[string]protocol.ActivityState
	feed        []protocol.EventLogEntry
	subscribers map[chan protocol.RoomSnapshot]struct{}
}

// Hub manages rooms, publisher member buckets, event feeds, and atomic WebSocket broadcasts.
type Hub struct {
	mu        sync.Mutex
	mode      string
	memberTTL time.Duration
	rooms     map[string]*roomState
	seq       int64
}

// New creates a Hub configured with a serving mode ("solo", "serve", or "demo").
func New(mode string) *Hub {
	return &Hub{
		mode:      mode,
		memberTTL: defaultMemberTTL,
		rooms:     make(map[string]*roomState),
	}
}

func (h *Hub) getOrCreateRoomLocked(name string) *roomState {
	if r, ok := h.rooms[name]; ok {
		return r
	}
	r := &roomState{
		name:        name,
		members:     make(map[string]*memberBucket),
		lastStates:  make(map[string]protocol.ActivityState),
		subscribers: make(map[chan protocol.RoomSnapshot]struct{}),
	}
	h.rooms[name] = r
	return r
}

// EnableDemo marks a room as having interactive demo controls available.
func (h *Hub) EnableDemo(roomName string, enabled bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.getOrCreateRoomLocked(roomName)
	r.demoEnabled = enabled
}

// SetMemberAgents replaces the agents published by sourceID in roomName and broadcasts on change.
func (h *Hub) SetMemberAgents(roomName, sourceID, owner string, agents []protocol.AgentSnapshot, persistent bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := h.getOrCreateRoomLocked(roomName)
	now := time.Now()
	sanitizedOwner := protocol.SanitizeHandle(owner, "member", 24)
	clean := sanitizeAgentList(sourceID, sanitizedOwner, agents, now.UnixMilli())

	r.members[sourceID] = &memberBucket{
		owner:      sanitizedOwner,
		persistent: persistent,
		lastSeen:   now,
		agents:     clean,
	}
	h.commitAndBroadcastLocked(r, now)
}

// RemoveMember drops a publisher bucket from a room and broadcasts the updated snapshot.
func (h *Hub) RemoveMember(roomName, sourceID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r, ok := h.rooms[roomName]
	if !ok {
		return
	}
	if _, exists := r.members[sourceID]; !exists {
		return
	}
	delete(r.members, sourceID)
	h.commitAndBroadcastLocked(r, time.Now())
}

// Snapshot returns the current snapshot for roomName.
func (h *Hub) Snapshot(roomName string) protocol.RoomSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.getOrCreateRoomLocked(roomName)
	return h.buildSnapshotLocked(r, time.Now())
}

// Subscribe atomically registers a subscriber and delivers the current snapshot without missing updates.
func (h *Hub) Subscribe(roomName string) (protocol.RoomSnapshot, <-chan protocol.RoomSnapshot, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := h.getOrCreateRoomLocked(roomName)
	ch := make(chan protocol.RoomSnapshot, subscriberQueueSize)
	r.subscribers[ch] = struct{}{}
	snap := h.buildSnapshotLocked(r, time.Now())

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := r.subscribers[ch]; ok {
			delete(r.subscribers, ch)
			close(ch)
		}
	}
	return snap, ch, unsubscribe
}

// RunReaper periodically evicts stale non-persistent remote publisher buckets.
func (h *Hub) RunReaper(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			h.reapExpired(now)
		}
	}
}

func (h *Hub) reapExpired(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, r := range h.rooms {
		removed := false
		for id, bucket := range r.members {
			if bucket.persistent {
				continue
			}
			if now.Sub(bucket.lastSeen) > h.memberTTL {
				delete(r.members, id)
				removed = true
			}
		}
		if removed {
			h.commitAndBroadcastLocked(r, now)
		}
	}
}

func (h *Hub) commitAndBroadcastLocked(r *roomState, now time.Time) {
	r.revision++
	agents := h.collectAgentsLocked(r)
	h.appendFeedTransitionsLocked(r, agents, now)

	snap := protocol.RoomSnapshot{
		Room:        r.name,
		Mode:        h.mode,
		Revision:    r.revision,
		ServerTime:  now.UnixMilli(),
		DemoEnabled: r.demoEnabled,
		Agents:      agents,
		Feed:        append([]protocol.EventLogEntry(nil), r.feed...),
	}

	for ch := range r.subscribers {
		select {
		case ch <- snap:
		default:
			delete(r.subscribers, ch)
			close(ch)
		}
	}
}

func (h *Hub) buildSnapshotLocked(r *roomState, now time.Time) protocol.RoomSnapshot {
	return protocol.RoomSnapshot{
		Room:        r.name,
		Mode:        h.mode,
		Revision:    r.revision,
		ServerTime:  now.UnixMilli(),
		DemoEnabled: r.demoEnabled,
		Agents:      h.collectAgentsLocked(r),
		Feed:        append([]protocol.EventLogEntry(nil), r.feed...),
	}
}

func (h *Hub) collectAgentsLocked(r *roomState) []protocol.AgentSnapshot {
	var all []protocol.AgentSnapshot
	for _, bucket := range r.members {
		all = append(all, bucket.agents...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartedAt != all[j].StartedAt {
			return all[i].StartedAt < all[j].StartedAt
		}
		return all[i].ID < all[j].ID
	})
	return all
}

func (h *Hub) appendFeedTransitionsLocked(r *roomState, agents []protocol.AgentSnapshot, now time.Time) {
	present := make(map[string]struct{}, len(agents))
	for _, a := range agents {
		present[a.ID] = struct{}{}
		prev, seen := r.lastStates[a.ID]
		if seen && prev == a.State {
			continue
		}
		r.lastStates[a.ID] = a.State
		h.seq++
		entry := protocol.EventLogEntry{
			ID:        fmt.Sprintf("ev-%d", h.seq),
			Timestamp: now.UnixMilli(),
			Owner:     a.Owner,
			AgentName: a.Name,
			Provider:  a.Provider,
			State:     a.State,
			Summary:   protocol.FeedSummaryFor(a.State, a.ToolKind),
		}
		r.feed = append([]protocol.EventLogEntry{entry}, r.feed...)
		if len(r.feed) > maxFeedEntries {
			r.feed = r.feed[:maxFeedEntries]
		}
	}
	for id := range r.lastStates {
		if _, ok := present[id]; !ok {
			delete(r.lastStates, id)
		}
	}
}

func sanitizeAgentList(sourceID, owner string, agents []protocol.AgentSnapshot, nowMs int64) []protocol.AgentSnapshot {
	if len(agents) > maxAgentsPerMember {
		agents = agents[:maxAgentsPerMember]
	}
	out := make([]protocol.AgentSnapshot, 0, len(agents))
	for i, a := range agents {
		state := protocol.NormalizeState(a.State)
		tool := protocol.NormalizeToolKind(a.ToolKind)
		id := protocol.SanitizeHandle(a.ID, fmt.Sprintf("%s-%d", sourceID, i), 32)
		if sourceID != "local" && sourceID != "demo" {
			id = sourceID + ":" + id
		}
		agentOwner := owner
		if a.Owner != "" && (sourceID == "local" || sourceID == "demo") {
			agentOwner = protocol.SanitizeHandle(a.Owner, owner, 24)
		}
		startedAt := a.StartedAt
		if startedAt <= 0 {
			startedAt = nowMs
		}
		updatedAt := a.UpdatedAt
		if updatedAt <= 0 {
			updatedAt = nowMs
		}
		tokens := a.RecentTokens
		if tokens < 0 {
			tokens = 0
		}
		out = append(out, protocol.AgentSnapshot{
			ID:           id,
			Owner:        agentOwner,
			Provider:     protocol.NormalizeProvider(a.Provider),
			Name:         protocol.SanitizeHandle(a.Name, fmt.Sprintf("agent-%d", i+1), 24),
			State:        state,
			ToolKind:     tool,
			StatusText:   protocol.StatusTextFor(state, tool),
			Intensity:    protocol.ClampIntensity(a.Intensity),
			RecentTokens: tokens,
			StartedAt:    startedAt,
			UpdatedAt:    updatedAt,
			IsDemo:       a.IsDemo,
		})
	}
	return out
}
