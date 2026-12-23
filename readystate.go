// Package main implements the ready-state plugin: for each game server whose
// process is alive, it tells whether the game finished loading or is still
// booting, by watching the log the server already writes.
//
// GameAP only knows "process running" (process_active). A Minecraft, Hytale
// or Sons of the Forest server process exists seconds to a minute before the
// game accepts players, so the panel (and anything reading the panel, like
// the Discord bot) reports "online" during that window. This plugin adds the
// missing intermediate state:
//
//	starting  process alive, boot marker seen (or start event), no ready marker of this run yet
//	ready     the game's "loaded" marker of the current run was seen
//	failed    process died while still starting (POST_STOP without ready)
//	stopped   process stopped after having been ready
//	unknown   the log could not be read: we never guess
//
// The decision logic below is pure (no wasip1 tag) so it can be tested with
// the normal Go toolchain; the tick and the SDK glue live in the wasip1 files.
package main

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// States reported through GET /state.
const (
	StateStarting = "starting"
	StateReady    = "ready"
	StateFailed   = "failed"
	StateStopped  = "stopped"
	StateUnknown  = "unknown"
)

// Entry is the persisted ready-state of one server.
type Entry struct {
	State     string `json:"state"`
	Since     int64  `json:"since,omitempty"`     // unix seconds the current run started (best known)
	ReadyAt   int64  `json:"ready_at,omitempty"`  // unix seconds the ready marker was first observed
	UpdatedAt int64  `json:"updated_at"`          // unix seconds of the last observation
	LogPath   string `json:"log_path,omitempty"`  // log file of the current run (dated games)
	LogSize   int64  `json:"log_size,omitempty"`  // observed size of a fixed-name log (shrink = new run)
	BootSeen  bool   `json:"boot_seen,omitempty"` // a boot marker of the current run was seen in the tail
}

// StateDoc is what the plugin persists in gameap-storage (key "state") and
// serves through GET /state, keyed by server id.
type StateDoc struct {
	Servers map[string]*Entry `json:"servers"`
}

// Markers returns the boot and ready line patterns of a game id. Every game
// writes both to its own log; an unsupported game yields empty patterns.
func Markers(gameID string) (boot, ready *regexp.Regexp) {
	switch gameID {
	case "minecraft":
		return mcBootRe, mcReadyRe
	case "hytale":
		return hytaleBootRe, hytaleReadyRe
	case "sotf":
		return nil, sotfReadyRe
	default:
		return nil, nil
	}
}

var (
	mcBootRe      = regexp.MustCompile(`Starting minecraft server`)
	mcReadyRe     = regexp.MustCompile(`Done \([0-9.]+s\)! For help`)
	hytaleBootRe  = regexp.MustCompile(`Booting up HytaleServer`)
	hytaleReadyRe = regexp.MustCompile(`Hytale Server Booted!`)
	sotfReadyRe   = regexp.MustCompile(`Dedicated server loaded\.`)
	startedLineRe = regexp.MustCompile(`Started`) // unused placeholder guard
)

// LogSpec is where a game's current-run log lives, relative to the server dir.
type LogSpec struct {
	Dated bool   // true: newest file matching Glob inside Dir
	Dir   string // directory of dated logs (Dated) — hytale "logs", sotf "config/logs"
	Glob  string // file-name pattern for dated logs
	File  string // fixed log path relative to the server dir (minecraft)
}

// LogSpecFor returns the log location of a game id. ok=false for games whose
// log this plugin cannot read (their state stays "unknown").
func LogSpecFor(gameID string) (LogSpec, bool) {
	switch gameID {
	case "minecraft":
		return LogSpec{File: "logs/latest.log"}, true
	case "hytale":
		return LogSpec{Dated: true, Dir: "logs", Glob: "*_server.log"}, true
	case "sotf":
		return LogSpec{Dated: true, Dir: "config/logs", Glob: "sotf_log_*.txt"}, true
	default:
		return LogSpec{}, false
	}
}

// IsReadyGame reports whether the game's boot can be observed in its log.
func IsReadyGame(gameID string) bool {
	_, ok := LogSpecFor(gameID)
	return ok
}

// PickDatedLog chooses the newest file matching glob (by name, then mtime via
// the caller ordering by name). Hytale (2026-12-22_10-41-08_server.log) and
// SOTF (sotf_log_2026-12-23_13-37-32.txt) name the per-run file with the start
// time, so the greatest name is the current run. Returns "" when none match.
func PickDatedLog(names []string, glob string) string {
	best := ""
	for _, name := range names {
		if GlobMatch(glob, name) && name > best {
			best = name
		}
	}
	return best
}

// GlobMatch is a tiny path.Match wrapper kept for tests/callers.
func GlobMatch(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}

// ScanTail reports what a log tail contains: whether a boot marker is present
// and whether the ready marker of the current run is present (a ready marker
// after the last boot marker). Without a boot marker (SOTF has none), the
// presence of the ready marker is enough: the file is per-run, so a marker in
// it belongs to this run.
func ScanTail(gameID string, tail []byte) (bootSeen, readySeen bool) {
	boot, ready := Markers(gameID)
	if ready == nil {
		return false, false
	}
	text := string(tail)
	if boot == nil {
		return false, ready.MatchString(text)
	}
	lastBoot := -1
	for _, m := range boot.FindAllStringIndex(text, -1) {
		lastBoot = m[1]
	}
	if lastBoot < 0 {
		return false, false
	}
	return true, ready.MatchString(text[lastBoot:])
}

// IsNewRun reports whether the observation belongs to a different run than
// the stored entry: a dated log with a different name, or a fixed log that
// shrank below the size last observed (Minecraft truncates latest.log on
// start). A rotated (renamed away) fixed log looks like a shrink too.
func IsNewRun(prev *Entry, logPath string, dated bool, size int64) bool {
	if prev == nil {
		return true
	}
	if dated {
		return prev.LogPath != "" && logPath != "" && prev.LogPath != logPath
	}
	return prev.LogSize > 0 && size > 0 && size < prev.LogSize
}

// Observe folds one tick's reading into the stored entry and returns the new
// state. readable=false (log missing/unreadable) freezes the previous state
// except that a never-seen server becomes "unknown": never guess.
func Observe(prev *Entry, now int64, readable bool, bootSeen, readySeen bool, logPath string, dated bool, size int64, mtime int64) *Entry {
	var e *Entry
	if prev != nil {
		cp := *prev
		e = &cp
	} else {
		e = &Entry{State: StateUnknown}
	}
	e.UpdatedAt = now

	if !readable {
		if prev == nil {
			e.State = StateUnknown
		}
		return e
	}

	if IsNewRun(prev, logPath, dated, size) {
		e.State = StateStarting
		e.Since = now
		e.ReadyAt = 0
		e.BootSeen = false
	}
	if logPath != "" {
		e.LogPath = logPath
	}
	if size > 0 {
		e.LogSize = size
	}
	if bootSeen && !e.BootSeen {
		e.BootSeen = true
		if e.Since == 0 {
			e.Since = now
		}
	}

	// A ready marker older than the run's start event belongs to a previous
	// run still sitting in the tail: trust the boot ordering in ScanTail,
	// and never let a stale marker flip a run that its own event just began.
	if e.State != StateReady {
		if readySeen && (e.Since == 0 || mtime == 0 || mtime >= e.Since-5) {
			e.State = StateReady
			if e.ReadyAt == 0 {
				e.ReadyAt = now
			}
		} else if e.State == "" || e.State == StateUnknown {
			e.State = StateStarting
			if e.Since == 0 {
				e.Since = now
			}
		}
	}
	return e
}

// MarkStarting records a panel start/restart event: the process was just
// queued, so the game is loading from now on, whatever the log tail says
// about the previous run.
func MarkStarting(prev *Entry, now int64) *Entry {
	var e Entry
	if prev != nil {
		e = *prev
	}
	e.State = StateStarting
	e.Since = now
	e.ReadyAt = 0
	e.BootSeen = false
	e.UpdatedAt = now
	return &e
}

// MarkStopped records a panel stop event: "failed" when the game never
// finished loading this run, "stopped" when it had been ready.
func MarkStopped(prev *Entry, now int64) *Entry {
	var e Entry
	if prev != nil {
		e = *prev
	}
	if e.State == StateReady {
		e.State = StateStopped
	} else {
		e.State = StateFailed
	}
	if e.Since == 0 {
		e.Since = now
	}
	e.UpdatedAt = now
	return &e
}

// Forget drops servers that do not participate anymore, so a deleted server
// does not linger in the snapshot.
func (d *StateDoc) Forget(keep map[uint64]bool) {
	if d.Servers == nil {
		return
	}
	for key := range d.Servers {
		id, err := strconv.ParseUint(key, 10, 64)
		if err != nil || !keep[id] {
			delete(d.Servers, key)
		}
	}
}

// ActiveOnly keeps the servers the panel reports as actually running. Panel
// v4.5.11 drops ServerFilter.ProcessActive in the plugin host library, so a
// plugin asking for process_active=true still receives stopped servers;
// re-check the flag on every server (same guard as the autostop plugin).
func ActiveOnly[T interface {
	GetId() uint64
	GetProcessActive() bool
}](servers []T) []T {
	out := make([]T, 0, len(servers))
	for _, srv := range servers {
		if srv.GetProcessActive() {
			out = append(out, srv)
		}
	}
	return out
}

// Config is the plugin configuration as the panel hands it over at Initialize.
type Config struct {
	PollSeconds int      // how often the panel runs the task
	Games       []string // game ids to watch (empty = the supported ones)
	Servers     []uint64 // server ids to watch (empty = all that matches Games)
	MaxTailKB   int64    // how much of the end of the log to read
}

// DefaultConfig is what the panel passes at load time when nothing overrides
// the plugin's own defaults.
func DefaultConfig() Config {
	return Config{
		PollSeconds: 10,
		Games:       []string{"minecraft", "hytale", "sotf"},
		MaxTailKB:   1024,
	}
}

// ParseConfig applies defaults and rejects values that would make the plugin
// useless or abusive (too-fast polling hammers the nodefs host calls).
func ParseConfig(raw map[string]string) (Config, error) {
	cfg := DefaultConfig()

	var err error
	if cfg.PollSeconds, err = atoiDefault(raw, "poll_seconds", cfg.PollSeconds); err != nil {
		return cfg, err
	}
	maxTailKB, err := atoiDefault(raw, "max_tail_kb", int(cfg.MaxTailKB))
	if err != nil {
		return cfg, err
	}
	cfg.MaxTailKB = int64(maxTailKB)
	if v, ok := raw["games"]; ok && strings.TrimSpace(v) != "" {
		cfg.Games = splitCSV(v)
	}
	if v, ok := raw["servers"]; ok && strings.TrimSpace(v) != "" {
		for _, part := range splitCSV(v) {
			id, convErr := strconv.ParseUint(part, 10, 64)
			if convErr != nil {
				return cfg, fmt.Errorf("servers: %q is not a server id", part)
			}
			cfg.Servers = append(cfg.Servers, id)
		}
	}
	if cfg.PollSeconds < 5 {
		return cfg, fmt.Errorf("poll_seconds must be at least 5 (got %d)", cfg.PollSeconds)
	}
	if cfg.MaxTailKB < 64 {
		return cfg, fmt.Errorf("max_tail_kb must be at least 64 (got %d)", cfg.MaxTailKB)
	}
	return cfg, nil
}

func atoiDefault(raw map[string]string, key string, def int) (int, error) {
	v, ok := raw[key]
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def, fmt.Errorf("%s: %q is not a number", key, v)
	}
	return n, nil
}

func splitCSV(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// Watches reports whether the plugin should look at this server at all.
func (c Config) Watches(serverID uint64, gameID string) bool {
	if len(c.Servers) > 0 {
		found := false
		for _, id := range c.Servers {
			if id == serverID {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if len(c.Games) == 0 {
		return IsReadyGame(gameID)
	}
	for _, game := range c.Games {
		if game == gameID {
			return true
		}
	}
	return false
}
