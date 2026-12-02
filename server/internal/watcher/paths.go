package watcher

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AgentPaths centralizes where Claude Code and Codex store their session metadata and transcripts.
type AgentPaths struct {
	Home string
}

// DefaultAgentPaths returns AgentPaths rooted at the current user's home directory.
func DefaultAgentPaths() AgentPaths {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return AgentPaths{Home: home}
}

func (p AgentPaths) claudeHome() string          { return filepath.Join(p.Home, ".claude") }
func (p AgentPaths) claudeProjects() string      { return filepath.Join(p.claudeHome(), "projects") }
func (p AgentPaths) claudeRegistrations() string { return filepath.Join(p.claudeHome(), "sessions") }

func (p AgentPaths) codexHome() string { return filepath.Join(p.Home, ".codex") }
func (p AgentPaths) codexSessionRoots() []string {
	return []string{
		filepath.Join(p.codexHome(), "sessions"),
		filepath.Join(p.codexHome(), "archived_sessions"),
	}
}
func (p AgentPaths) codexWriterLocksDir() string {
	return filepath.Join(p.codexHome(), "thread-writer-locks")
}
func (p AgentPaths) codexSessionIndex() string {
	return filepath.Join(p.codexHome(), "session_index.jsonl")
}

func (p AgentPaths) claudeTranscripts() []string {
	var out []string
	projectDirs, err := os.ReadDir(p.claudeProjects())
	if err != nil {
		return out
	}
	for _, dir := range projectDirs {
		if !dir.IsDir() {
			continue
		}
		dirPath := filepath.Join(p.claudeProjects(), dir.Name())
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".jsonl" {
				continue
			}
			out = append(out, filepath.Join(dirPath, entry.Name()))
		}
	}
	return out
}

func (p AgentPaths) codexRollouts() []string {
	var out []string
	for _, root := range p.codexSessionRoots() {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d == nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, "rollout-") && filepath.Ext(name) == ".jsonl" {
				out = append(out, path)
			}
			return nil
		})
	}
	return out
}

func (p AgentPaths) codexWriterLocks() []string {
	entries, err := os.ReadDir(p.codexWriterLocksDir())
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if filepath.Ext(entry.Name()) == ".lock" {
			out = append(out, filepath.Join(p.codexWriterLocksDir(), entry.Name()))
		}
	}
	return out
}

// codexSessionIDFromFileName extracts the 36-char UUID suffix from `<uuid>.lock` or `rollout-...-<uuid>.jsonl`.
func codexSessionIDFromFileName(name string) string {
	stem := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	if len(stem) < 36 {
		return ""
	}
	candidate := stem[len(stem)-36:]
	if !looksLikeUUID(candidate) {
		return ""
	}
	return strings.ToLower(candidate)
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}
