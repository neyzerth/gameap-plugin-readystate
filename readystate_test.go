package main

import (
	"strings"
	"testing"
)

const mcBootLine = "[22Dec2026 10:46:42.710] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Starting minecraft server version 1.21.1\n"
const mcReadyLine = "[22Dec2026 10:46:44.560] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Done (1.565s)! For help, type \"help\"\n"

func TestScanTailMinecraft(t *testing.T) {
	boot, ready := ScanTail("minecraft", []byte(mcBootLine))
	if !boot || ready {
		t.Fatalf("boot only: boot=%v ready=%v", boot, ready)
	}
	boot, ready = ScanTail("minecraft", []byte(mcBootLine+mcReadyLine))
	if !boot || !ready {
		t.Fatalf("boot+ready: boot=%v ready=%v", boot, ready)
	}
	// Ready of the previous run without a new boot: not this run.
	boot, ready = ScanTail("minecraft", []byte(mcReadyLine+"some noise\n"))
	if boot || ready {
		t.Fatalf("stale ready only: boot=%v ready=%v", boot, ready)
	}
	// New boot after the old ready: the old marker must not count.
	boot, ready = ScanTail("minecraft", []byte(mcReadyLine+mcBootLine))
	if !boot || ready {
		t.Fatalf("ready then boot: boot=%v ready=%v", boot, ready)
	}
}

func TestScanTailHytale(t *testing.T) {
	bootLine := "[2026/12/22 18:41:09   INFO]           [HytaleServer] Booting up HytaleServer - Version: 0.8.3\n"
	readyLine := "[2026/12/22 18:41:41   INFO]               [HytaleServer]          Hytale Server Booted! [Multiplayer] took 32sec\n"
	boot, ready := ScanTail("hytale", []byte(bootLine))
	if !boot || ready {
		t.Fatalf("hytale boot only: boot=%v ready=%v", boot, ready)
	}
	boot, ready = ScanTail("hytale", []byte(bootLine+readyLine))
	if !boot || !ready {
		t.Fatalf("hytale boot+ready: boot=%v ready=%v", boot, ready)
	}
}

func TestScanTailSotf(t *testing.T) {
	boot, ready := ScanTail("sotf", []byte("[13:37:39.622][Log]  [Self-Tests] Running self tests...\n"))
	if boot || ready {
		t.Fatalf("sotf loading: boot=%v ready=%v", boot, ready)
	}
	boot, ready = ScanTail("sotf", []byte("[13:38:30.233][Log]  Dedicated server loaded.\r\n"))
	if boot || !ready {
		t.Fatalf("sotf loaded: boot=%v ready=%v", boot, ready)
	}
}

func TestScanTailUnsupported(t *testing.T) {
	boot, ready := ScanTail("cs2", []byte("anything\n"))
	if boot || ready {
		t.Fatalf("unsupported game must not match: boot=%v ready=%v", boot, ready)
	}
}

func TestObserveStartingThenReady(t *testing.T) {
	e := Observe(nil, 100, true, true, false, "logs/latest.log", false, 500, 100)
	if e.State != StateStarting || e.Since != 100 {
		t.Fatalf("first sight: %+v", e)
	}
	e = Observe(e, 112, true, true, true, "logs/latest.log", false, 900, 112)
	if e.State != StateReady || e.ReadyAt != 112 {
		t.Fatalf("ready: %+v", e)
	}
	// Stays ready even when the markers scroll out of the tail window.
	e = Observe(e, 200, true, false, false, "logs/latest.log", false, 5000, 200)
	if e.State != StateReady {
		t.Fatalf("ready must stick: %+v", e)
	}
}

func TestObserveUnreadableFreezes(t *testing.T) {
	e := Observe(nil, 100, false, false, false, "", false, 0, 0)
	if e.State != StateUnknown {
		t.Fatalf("unreadable first sight: %+v", e)
	}
	ready := &Entry{State: StateReady, Since: 90, ReadyAt: 95}
	e = Observe(ready, 120, false, false, false, "", false, 0, 0)
	if e.State != StateReady {
		t.Fatalf("unreadable must freeze ready: %+v", e)
	}
}

func TestObserveShrinkIsNewRun(t *testing.T) {
	prev := &Entry{State: StateReady, Since: 90, ReadyAt: 95, LogSize: 9000}
	e := Observe(prev, 300, true, true, false, "logs/latest.log", false, 400, 300)
	if e.State != StateStarting || e.Since != 300 || e.ReadyAt != 0 {
		t.Fatalf("shrink should restart: %+v", e)
	}
}

func TestObserveDatedFileChangeIsNewRun(t *testing.T) {
	prev := &Entry{State: StateReady, Since: 90, ReadyAt: 95, LogPath: "logs/2026-12-22_10-41-08_server.log"}
	e := Observe(prev, 300, true, true, false, "logs/2026-12-23_09-00-00_server.log", true, 0, 300)
	if e.State != StateStarting || e.Since != 300 {
		t.Fatalf("dated change should restart: %+v", e)
	}
}

func TestObserveStaleReadyMarkerRejected(t *testing.T) {
	// Start event fired at t=1000; the tail still holds the previous run's
	// ready marker (file mtime distribution aside, boot ordering in ScanTail
	// normally prevents this; the mtime guard is the second lock).
	prev := MarkStarting(nil, 1000)
	e := Observe(prev, 1005, true, false, true, "logs/latest.log", false, 9000, 900)
	if e.State != StateStarting {
		t.Fatalf("stale ready must not flip: %+v", e)
	}
	e = Observe(prev, 1010, true, true, true, "logs/latest.log", false, 9100, 1010)
	if e.State != StateReady {
		t.Fatalf("fresh ready should flip: %+v", e)
	}
}

func TestMarkStopped(t *testing.T) {
	if e := MarkStopped(&Entry{State: StateStarting, Since: 10}, 20); e.State != StateFailed {
		t.Fatalf("starting+stop: %+v", e)
	}
	if e := MarkStopped(&Entry{State: StateReady, Since: 10}, 20); e.State != StateStopped {
		t.Fatalf("ready+stop: %+v", e)
	}
	if e := MarkStopped(nil, 20); e.State != StateFailed || e.Since != 20 {
		t.Fatalf("no prev+stop: %+v", e)
	}
}

func TestMarkStartingResets(t *testing.T) {
	prev := &Entry{State: StateReady, Since: 10, ReadyAt: 15, BootSeen: true}
	e := MarkStarting(prev, 100)
	if e.State != StateStarting || e.Since != 100 || e.ReadyAt != 0 || e.BootSeen {
		t.Fatalf("restart resets: %+v", e)
	}
	// prev must not be mutated.
	if prev.State != StateReady {
		t.Fatalf("MarkStarting mutated prev: %+v", prev)
	}
}

func TestPickDatedLog(t *testing.T) {
	names := []string{
		"2026-12-22_10-41-08_server.log",
		"2026-12-23_09-00-00_server.log",
		"debug.log",
	}
	if got := PickDatedLog(names, "*_server.log"); got != "2026-12-23_09-00-00_server.log" {
		t.Fatalf("hytale pick: %q", got)
	}
	if got := PickDatedLog(nil, "*_server.log"); got != "" {
		t.Fatalf("empty: %q", got)
	}
	sotf := []string{"sotf_log_2026-12-23_10-19-18.txt", "sotf_log_2026-12-23_13-37-32.txt"}
	if got := PickDatedLog(sotf, "sotf_log_*.txt"); got != "sotf_log_2026-12-23_13-37-32.txt" {
		t.Fatalf("sotf pick: %q", got)
	}
}

func TestParseConfig(t *testing.T) {
	cfg, err := ParseConfig(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PollSeconds != 10 || cfg.MaxTailKB != 1024 {
		t.Fatalf("defaults: %+v", cfg)
	}
	if !cfg.Watches(9, "minecraft") || !cfg.Watches(10, "hytale") || cfg.Watches(1, "cs2") {
		t.Fatalf("default watches wrong: %+v", cfg)
	}
	if _, err := ParseConfig(map[string]string{"poll_seconds": "2"}); err == nil {
		t.Fatal("poll_seconds below minimum must be rejected")
	}
	if _, err := ParseConfig(map[string]string{"servers": "abc"}); err == nil {
		t.Fatal("bad server id must be rejected")
	}
	cfg, err = ParseConfig(map[string]string{"games": "minecraft", "servers": "9"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Watches(9, "minecraft") || cfg.Watches(10, "minecraft") || cfg.Watches(9, "hytale") {
		t.Fatalf("scoped watches wrong: %+v", cfg)
	}
}

func TestStateDocForget(t *testing.T) {
	d := &StateDoc{Servers: map[string]*Entry{
		"9":  {State: StateReady},
		"10": {State: StateStarting},
	}}
	d.Forget(map[uint64]bool{9: true})
	if len(d.Servers) != 1 {
		t.Fatalf("forget: %+v", d.Servers)
	}
	if _, ok := d.Servers["10"]; ok {
		t.Fatalf("10 must be gone: %+v", d.Servers)
	}
}

func TestMarkersAreDistinct(t *testing.T) {
	// Guard against copy/paste drift between the games' patterns.
	seen := map[string]string{}
	for _, game := range []string{"minecraft", "hytale", "sotf"} {
		boot, ready := Markers(game)
		if ready == nil {
			t.Fatalf("%s: ready pattern missing", game)
		}
		if boot != nil && boot.String() == ready.String() {
			t.Fatalf("%s: boot == ready pattern", game)
		}
		if prev, dup := seen[ready.String()]; dup {
			t.Fatalf("ready pattern shared by %s and %s", prev, game)
		}
		seen[ready.String()] = game
	}
	_ = strings.Contains // keep strings imported if assertions change
}
