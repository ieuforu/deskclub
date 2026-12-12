package hub

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

const (
	subscriberQueueSize = 32
	maxFeedEntries      = 20
	maxAgentsPerMember  = 16
	maxRooms            = 256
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
	maxRooms  int
	rooms     map[string]*roomState
	seq       int64
}

// New creates a Hub configured with a serving mode ("solo", "serve", or "demo").
func New(mode string) *Hub {
	return &Hub{
		mode:      mode,
		memberTTL: defaultMemberTTL,
		maxRooms:  maxRooms,
		rooms:     make(map[string]*roomState),
	}
}

func (h *Hub) getOrCreateRoomLocked(name string, force bool) *roomState {
	if r, ok := h.rooms[name]; ok {
		return r
	}
	if !force && h.maxRooms > 0 && len(h.rooms) >= h.maxRooms {
		for k, rm := range h.rooms {
			if !rm.demoEnabled && len(rm.members) == 0 && len(rm.subscribers) == 0 {
				delete(h.rooms, k)
			}
		}
		if len(h.rooms) >= h.maxRooms {
			return nil
		}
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
	r := h.getOrCreateRoomLocked(roomName, true)
	r.demoEnabled = enabled
}

// SetMemberAgents replaces the agents published by sourceID in roomName and broadcasts on change.
func (h *Hub) SetMemberAgents(roomName, sourceID, owner string, agents []protocol.AgentSnapshot, persistent bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	r := h.getOrCreateRoomLocked(roomName, false)
	if r == nil {
		return
	}
	now := time.Now()
	sanitizedOwner := protocol.SanitizeHandle(owner, "member", 24)
	existing := r.members[sourceID]
	var prevAgents []protocol.AgentSnapshot
	if existing != nil {
		prevAgents = existing.agents
	}
	clean := sanitizeAgentList(sourceID, sanitizedOwner, agents, now.UnixMilli(), prevAgents)

	if existing != nil &&
		existing.owner == sanitizedOwner &&
		existing.persistent == persistent &&
		reflect.DeepEqual(existing.agents, clean) {
		existing.lastSeen = now
		return
	}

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

// Snapshot returns the current snapshot for roomName without allocating a new room entry.
func (h *Hub) Snapshot(roomName string) protocol.RoomSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	r, ok := h.rooms[roomName]
	if !ok {
		return protocol.RoomSnapshot{
			Room:       roomName,
			Mode:       h.mode,
			Revision:   0,
			ServerTime: now.UnixMilli(),
			Agents:     []protocol.AgentSnapshot{},
			Feed:       []protocol.EventLogEntry{},
		}
	}
	return h.buildSnapshotLocked(r, now)
}

// Subscribe atomically registers a subscriber and delivers the current snapshot without missing updates.
func (h *Hub) Subscribe(roomName string) (protocol.RoomSnapshot, <-chan protocol.RoomSnapshot, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := time.Now()
	r := h.getOrCreateRoomLocked(roomName, false)
	if r == nil {
		ch := make(chan protocol.RoomSnapshot)
		close(ch)
		return protocol.RoomSnapshot{
			Room:       roomName,
			Mode:       h.mode,
			Revision:   0,
			ServerTime: now.UnixMilli(),
			Agents:     []protocol.AgentSnapshot{},
			Feed:       []protocol.EventLogEntry{},
		}, ch, func() {}
	}

	ch := make(chan protocol.RoomSnapshot, subscriberQueueSize)
	r.subscribers[ch] = struct{}{}
	snap := h.buildSnapshotLocked(r, now)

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

// RunReaper periodically evicts stale non-persistent remote publisher buckets and empty rooms.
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

	for name, r := range h.rooms {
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
		if !r.demoEnabled && len(r.members) == 0 && len(r.subscribers) == 0 {
			delete(h.rooms, name)
		}
	}
}

func (h *Hub) commitAndBroadcastLocked(r *roomState, now time.Time) {
	r.revision++
	agents := h.collectAgentsLocked(r)
	h.appendFeedTransitionsLocked(r, agents, now)

	feed := make([]protocol.EventLogEntry, len(r.feed))
	copy(feed, r.feed)

	snap := protocol.RoomSnapshot{
		Room:        r.name,
		Mode:        h.mode,
		Revision:    r.revision,
		ServerTime:  now.UnixMilli(),
		DemoEnabled: r.demoEnabled,
		Agents:      agents,
		Feed:        feed,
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
	feed := make([]protocol.EventLogEntry, len(r.feed))
	copy(feed, r.feed)

	return protocol.RoomSnapshot{
		Room:        r.name,
		Mode:        h.mode,
		Revision:    r.revision,
		ServerTime:  now.UnixMilli(),
		DemoEnabled: r.demoEnabled,
		Agents:      h.collectAgentsLocked(r),
		Feed:        feed,
	}
}

func (h *Hub) collectAgentsLocked(r *roomState) []protocol.AgentSnapshot {
	all := make([]protocol.AgentSnapshot, 0)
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

func sanitizeAgentList(sourceID, owner string, agents []protocol.AgentSnapshot, nowMs int64, prevAgents []protocol.AgentSnapshot) []protocol.AgentSnapshot {
	if len(agents) > maxAgentsPerMember {
		agents = agents[:maxAgentsPerMember]
	}
	var prevByID map[string]protocol.AgentSnapshot
	if len(prevAgents) > 0 {
		prevByID = make(map[string]protocol.AgentSnapshot, len(prevAgents))
		for _, p := range prevAgents {
			prevByID[p.ID] = p
		}
	}

	seenIDs := make(map[string]struct{}, len(agents))
	out := make([]protocol.AgentSnapshot, 0, len(agents))
	for i, a := range agents {
		state := protocol.NormalizeState(a.State)
		tool := protocol.NormalizeToolKind(a.ToolKind)
		id := protocol.SanitizeHandle(a.ID, fmt.Sprintf("%s-%d", sourceID, i), 64)
		if sourceID != "local" && sourceID != "demo" {
			id = sourceID + ":" + id
		}
		if _, exists := seenIDs[id]; exists {
			baseID := id
			for suffix := 2; ; suffix++ {
				candidateID := fmt.Sprintf("%s-%d", baseID, suffix)
				if _, taken := seenIDs[candidateID]; !taken {
					id = candidateID
					break
				}
			}
		}
		seenIDs[id] = struct{}{}
		agentOwner := owner
		if a.Owner != "" && (sourceID == "local" || sourceID == "demo") {
			agentOwner = protocol.SanitizeHandle(a.Owner, owner, 24)
		}
		prev, hasPrev := prevByID[id]
		startedAt := a.StartedAt
		if startedAt <= 0 {
			if hasPrev {
				startedAt = prev.StartedAt
			} else {
				startedAt = nowMs
			}
		}
		tokens := a.RecentTokens
		if tokens < 0 {
			tokens = 0
		}
		candidate := protocol.AgentSnapshot{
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
			UpdatedAt:    a.UpdatedAt,
			IsDemo:       a.IsDemo,
		}
		if candidate.UpdatedAt <= 0 {
			if hasPrev && sameAgentSemanticFields(prev, candidate) {
				candidate.UpdatedAt = prev.UpdatedAt
			} else {
				candidate.UpdatedAt = nowMs
			}
		}
		out = append(out, candidate)
	}
	return out
}

func sameAgentSemanticFields(a, b protocol.AgentSnapshot) bool {
	return a.ID == b.ID &&
		a.Owner == b.Owner &&
		a.Provider == b.Provider &&
		a.Name == b.Name &&
		a.State == b.State &&
		a.ToolKind == b.ToolKind &&
		a.StatusText == b.StatusText &&
		a.Intensity == b.Intensity &&
		a.RecentTokens == b.RecentTokens &&
		a.StartedAt == b.StartedAt &&
		a.IsDemo == b.IsDemo
}
