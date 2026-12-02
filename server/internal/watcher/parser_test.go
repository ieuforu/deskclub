package watcher

import (
	"encoding/json"
	"os"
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
