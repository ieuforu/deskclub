package protocol

import (
	"regexp"
	"strings"
)

// Provider identifies the backing coding agent CLI.
type Provider string

const (
	ProviderClaude Provider = "claude"
	ProviderCodex  Provider = "codex"
)

// ActivityState is a strictly sanitized, coarse-grained agent status.
type ActivityState string

const (
	StateThinking ActivityState = "thinking"
	StateReading  ActivityState = "reading"
	StateEditing  ActivityState = "editing"
	StateRunning  ActivityState = "running"
	StateWaiting  ActivityState = "waiting"
	StateError    ActivityState = "error"
	StateIdle     ActivityState = "idle"
)

// AgentSnapshot represents one agent desk in the studio.
// It never contains file paths, source code, prompts, or raw tool outputs.
type AgentSnapshot struct {
	ID           string        `json:"id"`
	Owner        string        `json:"owner"`
	Provider     Provider      `json:"provider"`
	Name         string        `json:"name"`
	State        ActivityState `json:"state"`
	ToolKind     string        `json:"toolKind"`
	StatusText   string        `json:"statusText"`
	Intensity    int           `json:"intensity"`
	RecentTokens int64         `json:"recentTokens"`
	StartedAt    int64         `json:"startedAt"`
	UpdatedAt    int64         `json:"updatedAt"`
	IsDemo       bool          `json:"isDemo,omitempty"`
}

// EventLogEntry is a sanitized activity feed item for the room ticker.
type EventLogEntry struct {
	ID        string        `json:"id"`
	Timestamp int64         `json:"timestamp"`
	Owner     string        `json:"owner"`
	AgentName string        `json:"agentName"`
	Provider  Provider      `json:"provider"`
	State     ActivityState `json:"state"`
	Summary   string        `json:"summary"`
}

// RoomSnapshot is the authoritative state broadcast to all room viewers.
type RoomSnapshot struct {
	Room        string          `json:"room"`
	Mode        string          `json:"mode"`
	Revision    int64           `json:"revision"`
	ServerTime  int64           `json:"serverTime"`
	DemoEnabled bool            `json:"demoEnabled"`
	Agents      []AgentSnapshot `json:"agents"`
	Feed        []EventLogEntry `json:"feed"`
}

// PublishPayload is sent by `deskclub join` clients to update their agents in a room.
type PublishPayload struct {
	Owner  string          `json:"owner"`
	Agents []AgentSnapshot `json:"agents"`
}

var (
	roomSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)
	allowedTools    = map[string]string{
		"Read":       "Read",
		"Grep":       "Grep",
		"Glob":       "Glob",
		"LS":         "LS",
		"WebFetch":   "WebFetch",
		"WebSearch":  "WebSearch",
		"Edit":       "Edit",
		"Write":      "Write",
		"MultiEdit":  "Edit",
		"ApplyPatch": "Edit",
		"Bash":       "Bash",
		"Shell":      "Shell",
		"Think":      "Think",
		"Wait":       "Wait",
		"Err":        "Err",
	}
)

// NormalizeRoom validates and normalizes a room slug, defaulting to "studio".
func NormalizeRoom(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "studio", true
	}
	if !roomSlugPattern.MatchString(s) {
		return "", false
	}
	return s, true
}

// SanitizeHandle cleans a teammate handle or label to printable single-line ASCII/UTF-8, bounded to maxLen runes.
func SanitizeHandle(raw string, fallback string, maxLen int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxLen {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return fallback
	}
	return out
}

// NormalizeProvider ensures Provider is one of the known enums.
func NormalizeProvider(p Provider) Provider {
	if p == ProviderCodex {
		return ProviderCodex
	}
	return ProviderClaude
}

// NormalizeState ensures ActivityState is one of the known enums.
func NormalizeState(s ActivityState) ActivityState {
	switch s {
	case StateThinking, StateReading, StateEditing, StateRunning, StateWaiting, StateError, StateIdle:
		return s
	default:
		return StateIdle
	}
}

// NormalizeToolKind maps a tool string to a known safe short verb or "".
func NormalizeToolKind(raw string) string {
	if v, ok := allowedTools[strings.TrimSpace(raw)]; ok {
		return v
	}
	return ""
}

// StatusTextFor returns a strictly templated status string for a state + toolKind.
func StatusTextFor(state ActivityState, toolKind string) string {
	switch state {
	case StateEditing:
		return "Editing files"
	case StateReading:
		switch toolKind {
		case "Grep", "Glob":
			return "Searching codebase"
		case "WebFetch", "WebSearch":
			return "Reading docs"
		default:
			return "Reading files"
		}
	case StateRunning:
		return "Running shell command"
	case StateThinking:
		return "Thinking through next step"
	case StateWaiting:
		return "Waiting for input"
	case StateError:
		return "Command failed"
	default:
		return "Taking a coffee break"
	}
}

// FeedSummaryFor returns a sanitized action summary for the live ticker.
func FeedSummaryFor(state ActivityState, toolKind string) string {
	switch state {
	case StateEditing:
		return "started editing files"
	case StateReading:
		if toolKind == "Grep" || toolKind == "Glob" {
			return "is searching the codebase"
		}
		return "is reading files"
	case StateRunning:
		return "is running a command"
	case StateThinking:
		return "is thinking"
	case StateWaiting:
		return "is waiting for input"
	case StateError:
		return "hit a command error"
	default:
		return "stepped away for coffee"
	}
}

// ClampIntensity keeps intensity within [0, 3].
func ClampIntensity(v int) int {
	if v < 0 {
		return 0
	}
	if v > 3 {
		return 3
	}
	return v
}
