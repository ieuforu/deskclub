package demo

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

type crewSpec struct {
	id       string
	owner    string
	provider protocol.Provider
	name     string
	state    protocol.ActivityState
	tool     string
	tokens   int64
}

var defaultCrew = []crewSpec{
	{id: "demo-claude-1", owner: "ieuforu", provider: protocol.ProviderClaude, name: "deskclub", state: protocol.StateEditing, tool: "Edit", tokens: 18420},
	{id: "demo-codex-1", owner: "ieuforu", provider: protocol.ProviderCodex, name: "simulator-re", state: protocol.StateRunning, tool: "Bash", tokens: 9640},
	{id: "demo-claude-2", owner: "mika", provider: protocol.ProviderClaude, name: "honobox", state: protocol.StateReading, tool: "Grep", tokens: 12300},
	{id: "demo-codex-2", owner: "kai", provider: protocol.ProviderCodex, name: "frontend-labs", state: protocol.StateThinking, tool: "Think", tokens: 6150},
	{id: "demo-claude-3", owner: "mika", provider: protocol.ProviderClaude, name: "little-garden", state: protocol.StateIdle, tool: "", tokens: 4320},
}

var extraSpecs = []crewSpec{
	{id: "demo-extra-1", owner: "soren", provider: protocol.ProviderCodex, name: "edgekit", state: protocol.StateEditing, tool: "Edit", tokens: 7800},
	{id: "demo-extra-2", owner: "aria", provider: protocol.ProviderClaude, name: "amnesia", state: protocol.StateReading, tool: "Read", tokens: 5400},
	{id: "demo-extra-3", owner: "kai", provider: protocol.ProviderClaude, name: "comic-chat", state: protocol.StateRunning, tool: "Bash", tokens: 11200},
	{id: "demo-extra-4", owner: "neo", provider: protocol.ProviderCodex, name: "research-agent", state: protocol.StateWaiting, tool: "Wait", tokens: 8900},
	{id: "demo-extra-5", owner: "soren", provider: protocol.ProviderClaude, name: "create-lve", state: protocol.StateThinking, tool: "Think", tokens: 3100},
}

// Simulator drives realistic multi-agent activity for live previews and tweet demos.
type Simulator struct {
	mu     sync.Mutex
	agents []protocol.AgentSnapshot
	rng    *rand.Rand
	onEmit func([]protocol.AgentSnapshot)
}

// NewSimulator constructs a demo Simulator with 5 starter crew agents.
func NewSimulator(onEmit func([]protocol.AgentSnapshot)) *Simulator {
	sim := &Simulator{
		rng:    rand.New(rand.NewSource(time.Now().UnixNano())),
		onEmit: onEmit,
	}
	sim.resetLocked(time.Now())
	return sim
}

func (s *Simulator) resetLocked(now time.Time) {
	nowMs := now.UnixMilli()
	s.agents = make([]protocol.AgentSnapshot, 0, len(defaultCrew))
	for i, spec := range defaultCrew {
		intensity := 2
		if spec.state == protocol.StateIdle {
			intensity = 0
		} else if spec.state == protocol.StateReading || spec.state == protocol.StateThinking {
			intensity = 1
		}
		s.agents = append(s.agents, protocol.AgentSnapshot{
			ID:           spec.id,
			Owner:        spec.owner,
			Provider:     spec.provider,
			Name:         spec.name,
			State:        spec.state,
			ToolKind:     spec.tool,
			StatusText:   protocol.StatusTextFor(spec.state, spec.tool),
			Intensity:    intensity,
			RecentTokens: spec.tokens,
			StartedAt:    nowMs - int64((i+2)*4*60*1000),
			UpdatedAt:    nowMs,
			IsDemo:       true,
		})
	}
}

// Snapshot returns a copy of current simulated agents.
func (s *Simulator) Snapshot() []protocol.AgentSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.AgentSnapshot, len(s.agents))
	copy(out, s.agents)
	return out
}

// Run ticks every 2.2 seconds until ctx is cancelled.
func (s *Simulator) Run(ctx context.Context) {
	s.emitCurrent()
	ticker := time.NewTicker(2200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.step()
		}
	}
}

func (s *Simulator) emitCurrent() {
	if s.onEmit != nil {
		s.onEmit(s.Snapshot())
	}
}

func (s *Simulator) step() {
	s.mu.Lock()
	nowMs := time.Now().UnixMilli()
	if len(s.agents) > 0 {
		picks := 1
		if len(s.agents) >= 4 && s.rng.Intn(2) == 0 {
			picks = 2
		}
		for p := 0; p < picks; p++ {
			idx := s.rng.Intn(len(s.agents))
			s.advanceAgent(&s.agents[idx], nowMs)
		}
	}
	out := make([]protocol.AgentSnapshot, len(s.agents))
	copy(out, s.agents)
	s.mu.Unlock()

	if s.onEmit != nil {
		s.onEmit(out)
	}
}

func (s *Simulator) advanceAgent(a *protocol.AgentSnapshot, nowMs int64) {
	roll := s.rng.Intn(100)
	var nextState protocol.ActivityState
	var tool string
	intensity := 1

	switch a.State {
	case protocol.StateReading:
		if roll < 55 {
			nextState, tool, intensity = protocol.StateThinking, "Think", 1
		} else {
			nextState, tool, intensity = protocol.StateEditing, "Edit", 2
		}
	case protocol.StateThinking:
		if roll < 50 {
			nextState, tool, intensity = protocol.StateEditing, "Edit", 2
		} else if roll < 80 {
			nextState, tool, intensity = protocol.StateReading, "Grep", 1
		} else {
			nextState, tool, intensity = protocol.StateRunning, "Bash", 2
		}
	case protocol.StateEditing:
		if roll < 55 {
			nextState, tool, intensity = protocol.StateRunning, "Bash", 3
		} else if roll < 75 {
			nextState, tool, intensity = protocol.StateReading, "Read", 1
		} else if roll < 88 {
			nextState, tool, intensity = protocol.StateWaiting, "Wait", 1
		} else {
			nextState, tool, intensity = protocol.StateError, "Err", 2
		}
	case protocol.StateRunning:
		if roll < 18 {
			nextState, tool, intensity = protocol.StateError, "Err", 2
		} else if roll < 55 {
			nextState, tool, intensity = protocol.StateEditing, "Edit", 2
		} else if roll < 82 {
			nextState, tool, intensity = protocol.StateWaiting, "Wait", 1
		} else {
			nextState, tool, intensity = protocol.StateIdle, "", 0
		}
	case protocol.StateError:
		if roll < 70 {
			nextState, tool, intensity = protocol.StateEditing, "Edit", 3
		} else {
			nextState, tool, intensity = protocol.StateThinking, "Think", 2
		}
	case protocol.StateWaiting:
		if roll < 60 {
			nextState, tool, intensity = protocol.StateThinking, "Think", 1
		} else {
			nextState, tool, intensity = protocol.StateIdle, "", 0
		}
	default: // idle
		if roll < 65 {
			nextState, tool, intensity = protocol.StateReading, "Read", 1
		} else {
			nextState, tool, intensity = protocol.StateEditing, "Edit", 2
		}
	}

	a.State = nextState
	a.ToolKind = tool
	a.StatusText = protocol.StatusTextFor(nextState, tool)
	a.Intensity = intensity
	if nextState != protocol.StateIdle {
		a.RecentTokens += int64(180 + s.rng.Intn(720))
	}
	a.UpdatedAt = nowMs
}

// Trigger applies an interactive demo action for live preview & video capture.
func (s *Simulator) Trigger(action string) bool {
	s.mu.Lock()
	now := time.Now()
	nowMs := now.UnixMilli()
	handled := true

	switch action {
	case "error":
		if len(s.agents) > 0 {
			target := 0
			for i, a := range s.agents {
				if a.State != protocol.StateError && a.State != protocol.StateIdle {
					target = i
					break
				}
			}
			s.agents[target].State = protocol.StateError
			s.agents[target].ToolKind = "Err"
			s.agents[target].StatusText = protocol.StatusTextFor(protocol.StateError, "Err")
			s.agents[target].Intensity = 2
			s.agents[target].UpdatedAt = nowMs
		}
	case "burst":
		for i := range s.agents {
			if i%2 == 0 {
				s.agents[i].State = protocol.StateEditing
				s.agents[i].ToolKind = "Edit"
			} else {
				s.agents[i].State = protocol.StateRunning
				s.agents[i].ToolKind = "Bash"
			}
			s.agents[i].StatusText = protocol.StatusTextFor(s.agents[i].State, s.agents[i].ToolKind)
			s.agents[i].Intensity = 3
			s.agents[i].RecentTokens += 950
			s.agents[i].UpdatedAt = nowMs
		}
	case "coffee":
		count := 0
		for i := range s.agents {
			if s.agents[i].State != protocol.StateIdle {
				s.agents[i].State = protocol.StateIdle
				s.agents[i].ToolKind = ""
				s.agents[i].StatusText = protocol.StatusTextFor(protocol.StateIdle, "")
				s.agents[i].Intensity = 0
				s.agents[i].UpdatedAt = nowMs
				count++
				if count >= 2 {
					break
				}
			}
		}
	case "spawn":
		if len(s.agents) < 10 {
			idx := len(s.agents) - len(defaultCrew)
			if idx >= 0 && idx < len(extraSpecs) {
				spec := extraSpecs[idx]
				s.agents = append(s.agents, protocol.AgentSnapshot{
					ID:           spec.id,
					Owner:        spec.owner,
					Provider:     spec.provider,
					Name:         spec.name,
					State:        spec.state,
					ToolKind:     spec.tool,
					StatusText:   protocol.StatusTextFor(spec.state, spec.tool),
					Intensity:    2,
					RecentTokens: spec.tokens,
					StartedAt:    nowMs,
					UpdatedAt:    nowMs,
					IsDemo:       true,
				})
			} else {
				n := len(s.agents) + 1
				s.agents = append(s.agents, protocol.AgentSnapshot{
					ID:           fmt.Sprintf("demo-dyn-%d", n),
					Owner:        "guest",
					Provider:     protocol.ProviderClaude,
					Name:         fmt.Sprintf("service-%d", n),
					State:        protocol.StateEditing,
					ToolKind:     "Edit",
					StatusText:   protocol.StatusTextFor(protocol.StateEditing, "Edit"),
					Intensity:    2,
					RecentTokens: 1200,
					StartedAt:    nowMs,
					UpdatedAt:    nowMs,
					IsDemo:       true,
				})
			}
		}
	case "reset":
		s.resetLocked(now)
	default:
		handled = false
	}

	out := make([]protocol.AgentSnapshot, len(s.agents))
	copy(out, s.agents)
	s.mu.Unlock()

	if handled && s.onEmit != nil {
		s.onEmit(out)
	}
	return handled
}
