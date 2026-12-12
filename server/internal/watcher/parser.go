package watcher

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

const (
	initialTailBytes         int64 = 64 * 1024
	defaultMaxParseLineBytes       = 8 * 1024 * 1024
	activeIdleThreshold            = 45 * time.Second
	waitingIdleThreshold           = 150 * time.Second
	intensityWindow                = 30 * time.Second
	endedGraceWindow               = 120 * time.Second
)

type sessionCursor struct {
	id           string
	provider     protocol.Provider
	filePath     string
	offset       int64
	skipPartial  bool
	state        protocol.ActivityState
	toolKind     string
	projectBase  string
	startedAt    time.Time
	hasStartedAt bool
	lastEventAt  time.Time
	lastFileMod  time.Time
	recentTokens int64
	eventTimes   []time.Time
}

// Scanner incrementally tails local Claude Code and Codex transcripts into sanitized AgentSnapshots.
type Scanner struct {
	paths        AgentPaths
	owner        string
	privateMode  bool
	maxLineBytes int
	checker      *activityChecker
	cursors      map[string]*sessionCursor
}

// NewScanner creates a local transcript scanner.
func NewScanner(paths AgentPaths, owner string, privateMode bool) *Scanner {
	return &Scanner{
		paths:        paths,
		owner:        protocol.SanitizeHandle(owner, "local", 24),
		privateMode:  privateMode,
		maxLineBytes: defaultMaxParseLineBytes,
		checker:      newActivityChecker(paths),
		cursors:      make(map[string]*sessionCursor),
	}
}

// Scan reads incremental updates from active or recently updated sessions and returns sanitized snapshots.
func (s *Scanner) Scan(now time.Time) []protocol.AgentSnapshot {
	claudeFiles := s.paths.claudeTranscripts()
	codexFiles := s.paths.codexRollouts()

	// Only pass recently modified codex rollouts to lsof to keep overhead negligible.
	var recentCodex []string
	codexInfo := make(map[string]os.FileInfo, len(codexFiles))
	for _, f := range codexFiles {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		codexInfo[f] = info
		if now.Sub(info.ModTime()) < 24*time.Hour {
			recentCodex = append(recentCodex, f)
		}
	}
	sort.Slice(recentCodex, func(i, j int) bool {
		mi, mj := codexInfo[recentCodex[i]].ModTime(), codexInfo[recentCodex[j]].ModTime()
		if !mi.Equal(mj) {
			return mi.After(mj)
		}
		return recentCodex[i] > recentCodex[j]
	})

	activity := s.checker.snapshot(now, recentCodex)
	seen := make(map[string]struct{})

	for _, f := range claudeFiles {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		rawID := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		if !looksLikeUUID(rawID) {
			continue
		}
		key := "claude:" + rawID
		if !activity.isActive(rawID, info.ModTime()) {
			continue
		}
		seen[key] = struct{}{}
		s.updateCursor(key, rawID, protocol.ProviderClaude, f, info, now)
	}

	for _, f := range codexFiles {
		info, ok := codexInfo[f]
		if !ok {
			continue
		}
		rawID := codexSessionIDFromFileName(filepath.Base(f))
		if rawID == "" {
			continue
		}
		key := "codex:" + rawID
		if !activity.isActive(rawID, info.ModTime()) {
			continue
		}
		seen[key] = struct{}{}
		s.updateCursor(key, rawID, protocol.ProviderCodex, f, info, now)
	}

	// Prune stale sessions that have been inactive beyond the grace window.
	for key, cur := range s.cursors {
		if _, ok := seen[key]; ok {
			continue
		}
		if now.Sub(cur.lastFileMod) > endedGraceWindow {
			delete(s.cursors, key)
		} else {
			cur.state = protocol.StateIdle
			cur.toolKind = ""
		}
	}

	keys := make([]string, 0, len(s.cursors))
	for k := range s.cursors {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	agents := make([]protocol.AgentSnapshot, 0, len(keys))
	for idx, key := range keys {
		cur := s.cursors[key]
		state := cur.effectiveState(now, activity.isProcessAlive(cur.rawID()))
		toolKind := cur.toolKind
		if state == protocol.StateIdle {
			toolKind = ""
		}
		name := cur.displayName(idx+1, s.privateMode)
		intensity := cur.intensity(now, state)
		agents = append(agents, protocol.AgentSnapshot{
			ID:           opaqueAgentID(key),
			Owner:        s.owner,
			Provider:     cur.provider,
			Name:         name,
			State:        state,
			ToolKind:     toolKind,
			StatusText:   protocol.StatusTextFor(state, toolKind),
			Intensity:    intensity,
			RecentTokens: cur.recentTokens,
			StartedAt:    cur.startedAt.UnixMilli(),
			UpdatedAt:    cur.lastEventAt.UnixMilli(),
		})
	}
	return agents
}

func (c *sessionCursor) rawID() string {
	if idx := strings.IndexByte(c.id, ':'); idx >= 0 {
		return c.id[idx+1:]
	}
	return c.id
}

func (c *sessionCursor) effectiveState(now time.Time, processAlive bool) protocol.ActivityState {
	elapsed := now.Sub(c.lastEventAt)
	if c.state == protocol.StateWaiting {
		if elapsed > waitingIdleThreshold {
			return protocol.StateIdle
		}
		return protocol.StateWaiting
	}
	if elapsed > activeIdleThreshold || (!processAlive && elapsed > 30*time.Second) {
		return protocol.StateIdle
	}
	return c.state
}

func (c *sessionCursor) intensity(now time.Time, state protocol.ActivityState) int {
	if state == protocol.StateIdle {
		return 0
	}
	cutoff := now.Add(-intensityWindow)
	kept := c.eventTimes[:0]
	for _, t := range c.eventTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	c.eventTimes = kept

	count := len(c.eventTimes)
	switch {
	case count >= 6:
		return 3
	case count >= 3:
		return 2
	case count >= 1 || state == protocol.StateError:
		return 1
	default:
		return 0
	}
}

func (c *sessionCursor) displayName(index int, privateMode bool) string {
	if !privateMode && c.projectBase != "" {
		return protocol.SanitizeHandle(c.projectBase, "agent", 24)
	}
	return "agent-" + strconv.Itoa(index)
}

func (s *Scanner) updateCursor(key, _ string, provider protocol.Provider, filePath string, info os.FileInfo, now time.Time) {
	cur, exists := s.cursors[key]
	if !exists {
		cur = &sessionCursor{
			id:          key,
			provider:    provider,
			filePath:    filePath,
			state:       protocol.StateThinking,
			startedAt:   info.ModTime(),
			lastEventAt: info.ModTime(),
			lastFileMod: info.ModTime(),
		}
		s.cursors[key] = cur
	}
	cur.lastFileMod = info.ModTime()

	size := info.Size()
	if size < cur.offset {
		cur.offset = 0
		cur.skipPartial = false
	}
	if exists && size == cur.offset {
		return
	}
	if !exists && size == 0 {
		return
	}

	f, err := os.Open(filePath)
	if err != nil {
		return
	}
	defer f.Close()

	if !exists && size > initialTailBytes {
		hdrReader := bufio.NewReaderSize(io.LimitReader(f, initialTailBytes), int(initialTailBytes))
		for !(cur.hasStartedAt && cur.projectBase != "") {
			hdrLine, hdrErr := hdrReader.ReadSlice('\n')
			if hdrErr != nil {
				break
			}
			if trimmed := bytes.TrimSpace(hdrLine); len(trimmed) > 0 {
				cur.applyLine(provider, trimmed, now)
			}
		}
		cur.state = protocol.StateThinking
		cur.toolKind = ""
		cur.lastEventAt = info.ModTime()
		cur.recentTokens = 0
		cur.eventTimes = nil
		cur.offset = size - initialTailBytes
		var prev [1]byte
		if _, err := f.ReadAt(prev[:], cur.offset-1); err != nil || prev[0] != '\n' {
			cur.skipPartial = true
		}
	}

	if size <= cur.offset {
		return
	}

	if _, err := f.Seek(cur.offset, io.SeekStart); err != nil {
		return
	}

	maxLine := s.maxLineBytes
	if maxLine <= 0 {
		maxLine = defaultMaxParseLineBytes
	}

	// Only consume complete newline-terminated lines so half-written JSON lines wait for next poll.
	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		frag, err := reader.ReadSlice('\n')
		if err == nil {
			cur.offset += int64(len(frag))
			if cur.skipPartial {
				cur.skipPartial = false
				continue
			}
			if line := bytes.TrimSpace(frag); len(line) > 0 {
				cur.applyLine(provider, line, now)
			}
			continue
		}

		if err != bufio.ErrBufferFull {
			return
		}

		lineBytes := int64(len(frag))
		skip := cur.skipPartial
		oversize := skip || len(frag) > maxLine
		var lineBuf []byte
		if !oversize {
			lineBuf = append(make([]byte, 0, 128*1024), frag...)
		}

		for err == bufio.ErrBufferFull {
			frag, err = reader.ReadSlice('\n')
			lineBytes += int64(len(frag))
			if !oversize {
				if len(lineBuf)+len(frag) > maxLine {
					oversize = true
					lineBuf = nil
				} else {
					lineBuf = append(lineBuf, frag...)
				}
			}
		}

		if err != nil {
			return
		}

		cur.offset += lineBytes
		cur.skipPartial = false
		if !oversize {
			if line := bytes.TrimSpace(lineBuf); len(line) > 0 {
				cur.applyLine(provider, line, now)
			}
		}
	}
}

func (c *sessionCursor) applyLine(provider protocol.Provider, line []byte, fallbackNow time.Time) {
	if provider == protocol.ProviderClaude {
		c.applyClaudeLine(line, fallbackNow)
	} else {
		c.applyCodexLine(line, fallbackNow)
	}
}

func (c *sessionCursor) recordState(state protocol.ActivityState, toolKind string, eventTime time.Time) {
	c.state = state
	c.toolKind = toolKind
	c.lastEventAt = eventTime
	c.eventTimes = append(c.eventTimes, eventTime)
}

func (c *sessionCursor) applyClaudeLine(line []byte, fallbackNow time.Time) {
	var raw map[string]any
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	if cwd, ok := raw["cwd"].(string); ok && cwd != "" {
		c.projectBase = filepath.Base(cwd)
	}
	if !c.hasStartedAt {
		if t, ok := parseOptionalTimestamp(raw["timestamp"]); ok {
			c.startedAt = t
			c.hasStartedAt = true
		}
	}
	ts := parseTimestamp(raw["timestamp"], fallbackNow)
	typ, _ := raw["type"].(string)

	switch typ {
	case "assistant":
		msg, _ := raw["message"].(map[string]any)
		if msg == nil {
			return
		}
		c.addClaudeUsage(msg["usage"])
		content, _ := msg["content"].([]any)
		var lastTool string
		var sawTool, sawThinking, sawText bool
		for _, item := range content {
			block, _ := item.(map[string]any)
			if block == nil {
				continue
			}
			bType, _ := block["type"].(string)
			switch bType {
			case "tool_use":
				if name, _ := block["name"].(string); name != "" {
					lastTool = name
					sawTool = true
				}
			case "thinking":
				sawThinking = true
			case "text":
				if txt, _ := block["text"].(string); strings.TrimSpace(txt) != "" {
					sawText = true
				}
			}
		}
		if sawTool {
			state, tool := classifyToolName(lastTool)
			c.recordState(state, tool, ts)
			return
		}
		if sawThinking && !sawText {
			c.recordState(protocol.StateThinking, "Think", ts)
			return
		}
		if stopReason, _ := msg["stop_reason"].(string); stopReason == "end_turn" && sawText {
			c.recordState(protocol.StateWaiting, "Wait", ts)
			return
		}
		if sawText {
			c.recordState(protocol.StateThinking, "Think", ts)
		}

	case "user":
		msg, _ := raw["message"].(map[string]any)
		if msg == nil {
			return
		}
		switch content := msg["content"].(type) {
		case string:
			if strings.TrimSpace(content) != "" {
				c.recordState(protocol.StateThinking, "Think", ts)
			}
		case []any:
			var sawToolResult, sawToolError, sawText bool
			for _, item := range content {
				block, _ := item.(map[string]any)
				if block == nil {
					continue
				}
				bType, _ := block["type"].(string)
				switch bType {
				case "tool_result":
					sawToolResult = true
					if isErr, _ := block["is_error"].(bool); isErr {
						sawToolError = true
					}
				case "text":
					if txt, _ := block["text"].(string); strings.TrimSpace(txt) != "" {
						sawText = true
					}
				}
			}
			if sawToolError {
				c.recordState(protocol.StateError, "Err", ts)
			} else if sawToolResult || sawText {
				c.recordState(protocol.StateThinking, "Think", ts)
			}
		}
	}
}

func (c *sessionCursor) addClaudeUsage(usageAny any) {
	usage, _ := usageAny.(map[string]any)
	if usage == nil {
		return
	}
	var sum int64
	for _, key := range []string{"input_tokens", "output_tokens", "cache_read_input_tokens"} {
		if val, ok := usage[key].(float64); ok && val > 0 {
			sum += int64(val)
		}
	}
	if sum > 0 {
		c.recentTokens += sum
	}
}

func (c *sessionCursor) applyCodexLine(line []byte, fallbackNow time.Time) {
	var raw map[string]any
	if err := json.Unmarshal(line, &raw); err != nil {
		return
	}
	if !c.hasStartedAt {
		if t, ok := parseOptionalTimestamp(raw["timestamp"]); ok {
			c.startedAt = t
			c.hasStartedAt = true
		}
	}
	ts := parseTimestamp(raw["timestamp"], fallbackNow)
	typ, _ := raw["type"].(string)
	payload, _ := raw["payload"].(map[string]any)

	switch typ {
	case "session_meta":
		if t, ok := parseOptionalTimestamp(raw["timestamp"]); ok {
			c.startedAt = t
			c.hasStartedAt = true
		} else if payload != nil {
			if t, ok := parseOptionalTimestamp(payload["timestamp"]); ok {
				c.startedAt = t
				c.hasStartedAt = true
			}
		}
		if payload != nil {
			if cwd, _ := payload["cwd"].(string); cwd != "" {
				c.projectBase = filepath.Base(cwd)
			}
		}
	case "response_item":
		if payload == nil {
			return
		}
		pType, _ := payload["type"].(string)
		switch pType {
		case "function_call", "custom_tool_call":
			name, _ := payload["name"].(string)
			state, tool := classifyToolName(name)
			c.recordState(state, tool, ts)
		case "function_call_output", "custom_tool_call_output":
			if codexOutputIsError(payload["output"]) {
				c.recordState(protocol.StateError, "Err", ts)
			} else {
				c.recordState(protocol.StateThinking, "Think", ts)
			}
		case "reasoning":
			c.recordState(protocol.StateThinking, "Think", ts)
		case "message":
			role, _ := payload["role"].(string)
			if role == "assistant" {
				c.recordState(protocol.StateWaiting, "Wait", ts)
			} else if role == "user" {
				c.recordState(protocol.StateThinking, "Think", ts)
			}
		}
	case "event_msg":
		if payload == nil {
			return
		}
		eType, _ := payload["type"].(string)
		switch eType {
		case "task_complete", "turn_complete":
			c.recordState(protocol.StateWaiting, "Wait", ts)
		case "agent_reasoning", "user_message":
			c.recordState(protocol.StateThinking, "Think", ts)
		case "token_count":
			if info, _ := payload["info"].(map[string]any); info != nil {
				if total, _ := info["total_token_usage"].(map[string]any); total != nil {
					if v, ok := total["total_tokens"].(float64); ok && int64(v) > c.recentTokens {
						c.recentTokens = int64(v)
					}
				}
			}
		}
	}
}

func codexOutputIsError(outAny any) bool {
	s, ok := outAny.(string)
	if !ok || s == "" {
		return false
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(s), &parsed) == nil {
		if meta, _ := parsed["metadata"].(map[string]any); meta != nil {
			if code, ok := meta["exit_code"].(float64); ok && code != 0 {
				return true
			}
		}
		if code, ok := parsed["exit_code"].(float64); ok && code != 0 {
			return true
		}
		if isErr, ok := parsed["is_error"].(bool); ok && isErr {
			return true
		}
	}
	return strings.Contains(s, "Process exited with code ") && !strings.Contains(s, "Process exited with code 0")
}

func classifyToolName(raw string) (protocol.ActivityState, string) {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case lower == "edit" || lower == "write" || lower == "multiedit" || lower == "notebookedit" ||
		strings.Contains(lower, "apply_patch") || strings.Contains(lower, "edit_file") || strings.Contains(lower, "write_file"):
		return protocol.StateEditing, "Edit"
	case lower == "bash" || lower == "shell" || strings.Contains(lower, "shell") || strings.Contains(lower, "exec") || strings.Contains(lower, "command"):
		return protocol.StateRunning, "Bash"
	case lower == "grep" || strings.Contains(lower, "grep") || strings.Contains(lower, "search"):
		return protocol.StateReading, "Grep"
	case lower == "glob" || strings.Contains(lower, "find"):
		return protocol.StateReading, "Glob"
	case lower == "ls" || strings.Contains(lower, "list"):
		return protocol.StateReading, "LS"
	case lower == "webfetch":
		return protocol.StateReading, "WebFetch"
	case lower == "websearch":
		return protocol.StateReading, "WebSearch"
	case lower == "read" || strings.Contains(lower, "read_file"):
		return protocol.StateReading, "Read"
	default:
		return protocol.StateThinking, "Think"
	}
}

func parseOptionalTimestamp(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func parseTimestamp(v any, fallback time.Time) time.Time {
	if t, ok := parseOptionalTimestamp(v); ok {
		return t
	}
	return fallback
}

func opaqueAgentID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:6])
}
