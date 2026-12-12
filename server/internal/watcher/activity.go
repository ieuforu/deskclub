package watcher

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultRecentWriteWindow = 120 * time.Second
	lsofTimeout              = 1500 * time.Millisecond
	lsofCacheTTL             = 5 * time.Second
)

type activityChecker struct {
	paths             AgentPaths
	recentWriteWindow time.Duration
	isPIDAlive        func(pid int) bool
	openFileNames     func(paths []string) map[string]struct{}

	cachedOpenNames map[string]struct{}
	cachedOpenAt    time.Time
	cachedTargets   []string
}

func newActivityChecker(paths AgentPaths) *activityChecker {
	return &activityChecker{
		paths:             paths,
		recentWriteWindow: defaultRecentWriteWindow,
		isPIDAlive:        defaultPIDAlive,
		openFileNames:     lsofOpenFileNames,
	}
}

func (a *activityChecker) snapshot(now time.Time, codexTargets []string) activitySnapshot {
	running := a.runningClaudeSessions()
	for id := range a.runningCodexSessions(now, codexTargets) {
		running[id] = struct{}{}
	}
	return activitySnapshot{
		runningIDs:        running,
		now:               now,
		recentWriteWindow: a.recentWriteWindow,
	}
}

type activitySnapshot struct {
	runningIDs        map[string]struct{}
	now               time.Time
	recentWriteWindow time.Duration
}

func (s activitySnapshot) isActive(id string, modTime time.Time) bool {
	if _, ok := s.runningIDs[id]; ok {
		return true
	}
	if modTime.IsZero() {
		return false
	}
	return s.now.Sub(modTime) < s.recentWriteWindow
}

func (s activitySnapshot) isProcessAlive(id string) bool {
	_, ok := s.runningIDs[id]
	return ok
}

type claudeRegistration struct {
	SessionID string `json:"sessionId"`
	PID       int    `json:"pid"`
}

func (a *activityChecker) runningClaudeSessions() map[string]struct{} {
	out := make(map[string]struct{})
	entries, err := os.ReadDir(a.paths.claudeRegistrations())
	if err != nil {
		return out
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(a.paths.claudeRegistrations(), entry.Name()))
		if err != nil {
			continue
		}
		var reg claudeRegistration
		if err := json.Unmarshal(data, &reg); err != nil {
			continue
		}
		if reg.SessionID != "" && reg.PID > 0 && a.isPIDAlive(reg.PID) {
			out[reg.SessionID] = struct{}{}
		}
	}
	return out
}

func (a *activityChecker) runningCodexSessions(now time.Time, recentRollouts []string) map[string]struct{} {
	out := make(map[string]struct{})
	targets := append(a.paths.codexWriterLocks(), recentRollouts...)
	if len(targets) == 0 {
		return out
	}
	var names map[string]struct{}
	if a.cachedOpenNames != nil &&
		!a.cachedOpenAt.IsZero() &&
		now.Sub(a.cachedOpenAt) >= 0 &&
		now.Sub(a.cachedOpenAt) < lsofCacheTTL &&
		sameStrings(a.cachedTargets, targets) {
		names = a.cachedOpenNames
	} else {
		names = a.openFileNames(targets)
		a.cachedOpenNames = names
		a.cachedOpenAt = now
		a.cachedTargets = append([]string(nil), targets...)
	}
	for name := range names {
		if id := codexSessionIDFromFileName(name); id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func defaultPIDAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func lsofOpenFileNames(paths []string) map[string]struct{} {
	out := make(map[string]struct{})
	if len(paths) == 0 {
		return out
	}
	lsofPath, err := exec.LookPath("lsof")
	if err != nil {
		return out
	}
	// Limit paths passed to lsof to keep command invocations small and fast.
	if len(paths) > 128 {
		paths = paths[:128]
	}
	ctx, cancel := context.WithTimeout(context.Background(), lsofTimeout)
	defer cancel()

	args := append([]string{"-Fn", "--"}, paths...)
	cmd := exec.CommandContext(ctx, lsofPath, args...)
	data, err := cmd.Output()
	if err != nil && len(data) == 0 {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			out[filepath.Base(line[1:])] = struct{}{}
		}
	}
	return out
}
