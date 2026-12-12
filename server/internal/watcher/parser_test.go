package watcher

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ieuforu/deskclub/server/internal/protocol"
)

func TestClaudeIncrementalParsingAndPrivacy(t *testing.T) {
	home := t.TempDir()
	sessionID := "11111111-2222-3333-4444-555555555555"
	projDir := filepath.Join(home, ".claude", "projects", "-Users-dev-secret-repo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessDir := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}

	transcript := filepath.Join(projDir, sessionID+".jsonl")
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)

	initialLines := []string{
		`{"type":"user","cwd":"/Users/dev/secret/my-project","timestamp":"` + ts + `","message":{"role":"user","content":"TOP_SECRET_PROMPT_DO_NOT_LEAK"}}`,
		`{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","usage":{"input_tokens":120,"output_tokens":45},"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/Users/dev/secret/my-project/auth.go"}}]}}`,
	}
	if err := os.WriteFile(transcript, []byte(strings.Join(initialLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sessDir, "4242.json"), []byte(`{"sessionId":"`+sessionID+`","pid":4242}`), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "alice", false)
	pidAlive := true
	scanner.checker.isPIDAlive = func(pid int) bool { return pidAlive && pid == 4242 }
	scanner.checker.openFileNames = func([]string) map[string]struct{} { return map[string]struct{}{} }

	snaps := scanner.Scan(now)
	if len(snaps) != 1 {
		t.Fatalf("expected 1 claude snapshot, got %d", len(snaps))
	}
	if snaps[0].State != protocol.StateReading || snaps[0].ToolKind != "Read" {
		t.Fatalf("unexpected state/tool: %+v", snaps[0])
	}
	if snaps[0].Name != "my-project" || snaps[0].RecentTokens != 165 {
		t.Fatalf("unexpected name or tokens: %+v", snaps[0])
	}

	// Verify no secret prompt or full path leaked anywhere in JSON.
	rawJSON, _ := json.Marshal(snaps)
	if strings.Contains(string(rawJSON), "TOP_SECRET_PROMPT") || strings.Contains(string(rawJSON), "auth.go") || strings.Contains(string(rawJSON), "/Users/dev/secret") {
		t.Fatalf("privacy leak in snapshot: %s", rawJSON)
	}

	// Append Edit, then tool_result error, then end_turn waiting.
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","content":[{"type":"tool_use","name":"Edit","input":{"file_path":"x.go"}}]}}` + "\n")
	_ = f.Close()

	snaps = scanner.Scan(now.Add(1 * time.Second))
	if snaps[0].State != protocol.StateEditing || snaps[0].ToolKind != "Edit" {
		t.Fatalf("expected editing after append, got %+v", snaps[0])
	}

	f, _ = os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"type":"user","timestamp":"` + ts + `","message":{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"compile failed"}]}}` + "\n")
	_ = f.Close()

	snaps = scanner.Scan(now.Add(2 * time.Second))
	if snaps[0].State != protocol.StateError || snaps[0].ToolKind != "Err" {
		t.Fatalf("expected error state, got %+v", snaps[0])
	}

	f, _ = os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Done!"}]}}` + "\n")
	_ = f.Close()

	snaps = scanner.Scan(now.Add(3 * time.Second))
	if snaps[0].State != protocol.StateWaiting {
		t.Fatalf("expected waiting state on end_turn, got %+v", snaps[0])
	}

	// Idle decay after waiting threshold while process is still alive.
	snaps = scanner.Scan(now.Add(160 * time.Second))
	if len(snaps) != 1 || snaps[0].State != protocol.StateIdle {
		t.Fatalf("expected idle after waiting threshold, got %+v", snaps)
	}

	// Once process exits and file is older than endedGraceWindow, session departs.
	pidAlive = false
	snaps = scanner.Scan(now.Add(161 * time.Second))
	if len(snaps) != 0 {
		t.Fatalf("expected departed session after grace window, got %+v", snaps)
	}
}

func TestCodexParsingAndPrivateRedaction(t *testing.T) {
	home := t.TempDir()
	sessionID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "02")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	rollout := filepath.Join(codexDir, "rollout-2026-12-02T10-00-00-"+sessionID+".jsonl")
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)

	lines := []string{
		`{"timestamp":"` + ts + `","type":"session_meta","payload":{"id":"` + sessionID + `","cwd":"/Users/dev/work/simulator-re"}}`,
		`{"timestamp":"` + ts + `","type":"response_item","payload":{"type":"function_call","name":"exec_command","arguments":"{\"cmd\":\"swift test\"}"}}`,
		`{"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":4200}}}}`,
	}
	if err := os.WriteFile(rollout, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "bob", true)
	scanner.checker.isPIDAlive = func(int) bool { return false }
	scanner.checker.openFileNames = func([]string) map[string]struct{} {
		return map[string]struct{}{filepath.Base(rollout): {}}
	}

	snaps := scanner.Scan(now)
	if len(snaps) != 1 {
		t.Fatalf("expected 1 codex snapshot, got %d", len(snaps))
	}
	if snaps[0].Provider != protocol.ProviderCodex || snaps[0].State != protocol.StateRunning {
		t.Fatalf("unexpected codex snapshot: %+v", snaps[0])
	}
	if snaps[0].Name != "agent-1" {
		t.Fatalf("expected private redacted name agent-1, got %q", snaps[0].Name)
	}
	if snaps[0].RecentTokens != 4200 {
		t.Fatalf("expected 4200 tokens, got %d", snaps[0].RecentTokens)
	}

	// Non-zero exit output triggers error state.
	f, _ := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"timestamp":"` + ts + `","type":"response_item","payload":{"type":"function_call_output","output":"{\"metadata\":{\"exit_code\":1}}"}}` + "\n")
	_ = f.Close()

	snaps = scanner.Scan(now.Add(1 * time.Second))
	if snaps[0].State != protocol.StateError {
		t.Fatalf("expected error state on non-zero exit, got %+v", snaps[0])
	}

	// task_complete transitions to waiting.
	f, _ = os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString(`{"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"task_complete"}}` + "\n")
	_ = f.Close()

	snaps = scanner.Scan(now.Add(2 * time.Second))
	if snaps[0].State != protocol.StateWaiting {
		t.Fatalf("expected waiting state on task_complete, got %+v", snaps[0])
	}
}

func TestLargeOver2MBJSONLLinesAdvanceWithoutDeadlock(t *testing.T) {
	home := t.TempDir()
	sessionID := "22222222-3333-4444-5555-666666666666"
	projDir := filepath.Join(home, ".claude", "projects", "-Users-dev-large")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessDir := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}

	transcript := filepath.Join(projDir, sessionID+".jsonl")
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)

	startLine := `{"type":"user","cwd":"/Users/dev/large-repo","timestamp":"` + ts + `","message":{"role":"user","content":"start"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(startLine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "5150.json"), []byte(`{"sessionId":"`+sessionID+`","pid":5150}`), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "alice", false)
	// Cap maxLineBytes to 1 MiB here so a 2.5 MiB line exercises the zero-deadlock drain path too.
	scanner.maxLineBytes = 1024 * 1024
	scanner.checker.isPIDAlive = func(pid int) bool { return pid == 5150 }
	scanner.checker.openFileNames = func([]string) map[string]struct{} { return map[string]struct{}{} }

	snaps := scanner.Scan(now)
	if len(snaps) != 1 || snaps[0].Name != "large-repo" {
		t.Fatalf("unexpected initial snapshot: %+v", snaps)
	}

	// Write a half-written >2 MB line WITHOUT newline first: offset must wait until '\n' arrives.
	hugeBlob := strings.Repeat("A", 2*1024*1024+300*1024)
	partialHuge := `{"type":"user","timestamp":"` + ts + `","message":{"role":"user","content":[{"type":"tool_result","content":"` + hugeBlob
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(partialHuge); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	key := "claude:" + sessionID
	offsetBefore := scanner.cursors[key].offset
	_ = scanner.Scan(now.Add(1 * time.Second))
	if scanner.cursors[key].offset != offsetBefore {
		t.Fatalf("expected offset not to advance on unfinished >2MB line: got %d want %d", scanner.cursors[key].offset, offsetBefore)
	}

	// Finish the >2 MB line with '\n' and append an Edit tool_use line right after it.
	tailAfterHuge := `"}]}}` + "\n" +
		`{"type":"assistant","timestamp":"` + ts + `","message":{"role":"assistant","content":[{"type":"tool_use","name":"Edit","input":{"file_path":"main.go"}}]}}` + "\n"
	f, err = os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(tailAfterHuge); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	info, err := os.Stat(transcript)
	if err != nil {
		t.Fatal(err)
	}
	snaps = scanner.Scan(now.Add(2 * time.Second))
	if snaps[0].State != protocol.StateEditing || snaps[0].ToolKind != "Edit" {
		t.Fatalf("expected Edit line after >2MB line to be processed, got %+v", snaps[0])
	}
	if scanner.cursors[key].offset != info.Size() {
		t.Fatalf("expected cursor offset %d to equal file size %d", scanner.cursors[key].offset, info.Size())
	}
}

func TestLargeOver64KBCodexFilePreservesSessionMetaAndLsofCache(t *testing.T) {
	home := t.TempDir()
	sessionID := "bbbbbbbb-cccc-dddd-eeee-ffffffffffff"
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "12")
	archivedDir := filepath.Join(home, ".codex", "archived_sessions")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(archivedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Put a rollout in archived_sessions that would look active if scanned; it must be ignored.
	archivedID := "99999999-8888-7777-6666-555555555555"
	archivedFile := filepath.Join(archivedDir, "rollout-2026-12-12T09-00-00-"+archivedID+".jsonl")
	now := time.Now().UTC().Truncate(time.Second)
	startTime := now.Add(-45 * time.Minute)
	if err := os.WriteFile(archivedFile, []byte(`{"timestamp":"`+now.Format(time.RFC3339)+`","type":"session_meta","payload":{"id":"`+archivedID+`","cwd":"/Users/dev/archived-proj"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Build a >64 KB live Codex rollout where session_meta is at byte 0 and >90 KB of history follows.
	rollout := filepath.Join(codexDir, "rollout-2026-12-12T10-00-00-"+sessionID+".jsonl")
	var buf strings.Builder
	buf.WriteString(`{"timestamp":"` + startTime.Format(time.RFC3339) + `","type":"session_meta","payload":{"id":"` + sessionID + `","cwd":"/Users/dev/work/keep-my-cwd"}}` + "\n")
	paddingLine := `{"timestamp":"` + startTime.Add(time.Minute).Format(time.RFC3339) + `","type":"event_msg","payload":{"type":"agent_reasoning","text":"` + strings.Repeat("x", 1024) + `"}}` + "\n"
	for buf.Len() < 96*1024 {
		buf.WriteString(paddingLine)
	}
	buf.WriteString(`{"timestamp":"` + now.Format(time.RFC3339) + `","type":"response_item","payload":{"type":"function_call","name":"apply_patch","arguments":"{}"}}` + "\n")

	if err := os.WriteFile(rollout, []byte(buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "soren", false)
	scanner.checker.isPIDAlive = func(int) bool { return false }
	lsofCalls := 0
	scanner.checker.openFileNames = func([]string) map[string]struct{} {
		lsofCalls++
		return map[string]struct{}{filepath.Base(rollout): {}}
	}

	snaps := scanner.Scan(now)
	if len(snaps) != 1 {
		t.Fatalf("expected 1 live codex session (archived ignored), got %+v", snaps)
	}
	if snaps[0].Name != "keep-my-cwd" {
		t.Fatalf("expected cwd projectBase preserved from offset 0 on >64KB file, got %q", snaps[0].Name)
	}
	if snaps[0].StartedAt != startTime.UnixMilli() {
		t.Fatalf("expected startedAt %d from session_meta, got %d", startTime.UnixMilli(), snaps[0].StartedAt)
	}
	if snaps[0].State != protocol.StateEditing || snaps[0].ToolKind != "Edit" {
		t.Fatalf("expected latest tail state editing/Edit, got %+v", snaps[0])
	}

	// Scans within 5s must hit the activityChecker cache without re-invoking openFileNames.
	_ = scanner.Scan(now.Add(1 * time.Second))
	_ = scanner.Scan(now.Add(4 * time.Second))
	if lsofCalls != 1 {
		t.Fatalf("expected 1 openFileNames call within 5s cache TTL, got %d", lsofCalls)
	}
	_ = scanner.Scan(now.Add(6 * time.Second))
	if lsofCalls != 2 {
		t.Fatalf("expected cache refresh after 5s TTL (2 calls), got %d", lsofCalls)
	}

	// Verify displayName formatting for double-digit agent indices.
	cur := &sessionCursor{}
	if got := cur.displayName(10, true); got != "agent-10" {
		t.Fatalf("expected agent-10, got %q", got)
	}
	if got := cur.displayName(12, true); got != "agent-12" {
		t.Fatalf("expected agent-12, got %q", got)
	}
}

func TestLsofOpenFileNamesDetectsOpenFile(t *testing.T) {
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof not installed in PATH")
	}

	dir := t.TempDir()
	openPath := filepath.Join(dir, "11111111-2222-3333-4444-555555555555.lock")
	closedPath := filepath.Join(dir, "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.lock")

	f, err := os.OpenFile(openPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if err := os.WriteFile(closedPath, []byte("closed"), 0o644); err != nil {
		t.Fatal(err)
	}

	names := lsofOpenFileNames([]string{openPath, closedPath})
	if _, ok := names[filepath.Base(openPath)]; !ok {
		t.Fatalf("expected lsofOpenFileNames to detect open file %s, got %v", filepath.Base(openPath), names)
	}
	if _, ok := names[filepath.Base(closedPath)]; ok {
		t.Fatalf("expected closed file %s not to appear in %v", filepath.Base(closedPath), names)
	}
}

func TestClaudeOver64KBHeaderScanPartialTailAndParallelToolErrors(t *testing.T) {
	home := t.TempDir()
	sessionID := "33333333-4444-5555-6666-777777777777"
	projDir := filepath.Join(home, ".claude", "projects", "-Users-dev-real-repo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessDir := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "6060.json"), []byte(`{"sessionId":"`+sessionID+`","pid":6060}`), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	startTime := now.Add(-2 * time.Hour)
	transcript := filepath.Join(projDir, sessionID+".jsonl")

	var buf strings.Builder
	// Real Claude transcripts frequently start with file-history-snapshot (no cwd or top-level timestamp).
	buf.WriteString(`{"type":"file-history-snapshot","messageId":"m0","isSnapshotUpdate":false}` + "\n")
	buf.WriteString(`{"type":"user","cwd":"/Users/dev/work/real-repo","timestamp":"` + startTime.Format(time.RFC3339) + `","message":{"role":"user","content":"init"}}` + "\n")
	padLine := `{"type":"assistant","timestamp":"` + startTime.Add(time.Minute).Format(time.RFC3339) + `","message":{"role":"assistant","content":[{"type":"thinking","thinking":"` + strings.Repeat("p", 1024) + `"}]}}` + "\n"
	for buf.Len() < 40*1024 {
		buf.WriteString(padLine)
	}

	// Append an unfinished >64 KB line (no trailing '\n' yet) constructed so that (size - 64 KiB)
	// lands directly on an embedded JSON suffix that would look like an end_turn waiting event if not skipped.
	embeddedSuffix := `{"type":"assistant","timestamp":"` + now.Format(time.RFC3339) + `","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"` + strings.Repeat("z", int(initialTailBytes)-200) + `"}]}}`
	partialLinePrefix := "UNFINISHED_LINE_PREFIX_" + strings.Repeat("x", 4096)
	buf.WriteString(partialLinePrefix + embeddedSuffix)

	if err := os.WriteFile(transcript, []byte(buf.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "alice", false)
	scanner.checker.isPIDAlive = func(pid int) bool { return pid == 6060 }
	scanner.checker.openFileNames = func([]string) map[string]struct{} { return map[string]struct{}{} }

	// Poll 1: >64 KB file discovered mid-write (no '\n' in last 64 KiB).
	snaps := scanner.Scan(now)
	if len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot, got %d", len(snaps))
	}
	if snaps[0].Name != "real-repo" {
		t.Fatalf("expected projectBase 'real-repo' from line 2 header scan, got %q", snaps[0].Name)
	}
	if snaps[0].StartedAt != startTime.UnixMilli() {
		t.Fatalf("expected startedAt %d from line 2 header scan, got %d", startTime.UnixMilli(), snaps[0].StartedAt)
	}

	// Poll 2: writer finishes the partial line with '\n'. That partial first line MUST still be skipped.
	f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	snaps = scanner.Scan(now.Add(time.Second))
	if snaps[0].State == protocol.StateWaiting {
		t.Fatalf("expected mid-line partial suffix to be skipped across polls, but got StateWaiting: %+v", snaps[0])
	}

	// Poll 3: parallel tool_result array where tool 1 succeeded and tool 2 failed with is_error=true.
	f, err = os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	parallelResults := `{"type":"user","timestamp":"` + now.Format(time.RFC3339) + `","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","is_error":false,"content":"ok"},{"type":"tool_result","tool_use_id":"t2","is_error":true,"content":"failed"}]}}` + "\n"
	if _, err := f.WriteString(parallelResults); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	snaps = scanner.Scan(now.Add(2 * time.Second))
	if snaps[0].State != protocol.StateError || snaps[0].ToolKind != "Err" {
		t.Fatalf("expected StateError when second parallel tool_result has is_error=true, got %+v", snaps[0])
	}
}

func TestCodexNewestRolloutsPrioritizedWhenOver128Files(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex", "sessions", "2026", "12", "12")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	oldMod := now.Add(-3 * time.Hour)
	for i := 0; i < 132; i++ {
		uid := "00000000-1111-2222-3333-" + strings.Repeat("0", 12-len(itoaTest(i))) + itoaTest(i)
		p := filepath.Join(codexDir, "rollout-2026-12-12T08-00-00-"+uid+".jsonl")
		if err := os.WriteFile(p, []byte(`{"timestamp":"`+oldMod.Format(time.RFC3339)+`","type":"session_meta","payload":{"id":"`+uid+`","cwd":"/Users/dev/old"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, oldMod, oldMod); err != nil {
			t.Fatal(err)
		}
	}

	liveID := "ffffffff-eeee-dddd-cccc-bbbbbbbbbbbb"
	liveMod := now.Add(-150 * time.Second) // Outside 120s write window, but still open in lsof!
	liveRollout := filepath.Join(codexDir, "rollout-2026-12-12T22-00-00-"+liveID+".jsonl")
	if err := os.WriteFile(liveRollout, []byte(`{"timestamp":"`+now.Format(time.RFC3339)+`","type":"session_meta","payload":{"id":"`+liveID+`","cwd":"/Users/dev/live-codex"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(liveRollout, liveMod, liveMod); err != nil {
		t.Fatal(err)
	}

	scanner := NewScanner(AgentPaths{Home: home}, "kai", false)
	scanner.checker.isPIDAlive = func(int) bool { return false }
	scanner.checker.openFileNames = func(paths []string) map[string]struct{} {
		if len(paths) > 128 {
			paths = paths[:128]
		}
		out := make(map[string]struct{})
		for _, p := range paths {
			if p == liveRollout {
				out[filepath.Base(p)] = struct{}{}
			}
		}
		return out
	}

	snaps := scanner.Scan(now)
	if len(snaps) != 1 || snaps[0].Name != "live-codex" {
		t.Fatalf("expected newest open codex session to be prioritized within 128-path lsof cap, got %+v", snaps)
	}
}

func itoaTest(v int) string {
	if v == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for v > 0 {
		i--
		digits[i] = byte('0' + v%10)
		v /= 10
	}
	return string(digits[i:])
}

