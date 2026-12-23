//go:build wasip1

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path"
	"strconv"
	"time"

	"github.com/gameap/gameap/pkg/plugin/sdk/common"
	"github.com/gameap/gameap/pkg/plugin/sdk/nodefs"
	"github.com/gameap/gameap/pkg/plugin/sdk/servers"
	"github.com/gameap/gameap/pkg/plugin/sdk/storage"
	gproto "github.com/gameap/gameap/pkg/proto"
)

const stateKey = "state"

// lastLoggedKey is one small storage key per server ("lastlog/<serverID>")
// holding the last logged state signature, so the panel log gets one line per
// state change instead of one per tick (same pattern as the autostop plugin).
const lastLoggedKeyPrefix = "lastlog/"

// runTick is one full pass: ask the panel which servers are running, read the
// tail of each watched server's log, fold the reading into the stored
// snapshot and persist it. The HTTP route only reads the snapshot, so ticks
// are the only writers besides the lifecycle events.
func runTick(ctx context.Context) error {
	doc, err := loadState(ctx)
	if err != nil {
		return err
	}

	running, err := listRunningServers(ctx)
	if err != nil {
		return err
	}

	now := time.Now().Unix()
	seen := make(map[uint64]bool, len(running))
	for _, srv := range running {
		id := srv.GetId()
		if !cfg.Watches(id, srv.GetGameId()) {
			continue
		}
		seen[id] = true

		reading, ok := readLog(ctx, srv)
		prev := doc.Servers[strconv.FormatUint(id, 10)]
		entry := Observe(prev, now, ok, reading.bootSeen, reading.readySeen, reading.logPath, reading.dated, reading.size, reading.mtime)
		doc.Servers[strconv.FormatUint(id, 10)] = entry
		logStateChange(ctx, srv, prev, entry)
	}

	// Servers watched by config but not running keep their last observation
	// (failed/stopped from the stop events); servers that left the watch list
	// are dropped from the snapshot.
	doc.Forget(seen)
	if doc.Servers == nil {
		doc.Servers = map[string]*Entry{}
	}

	return saveState(ctx, doc)
}

// listRunningServers pages through the panel: only servers that are enabled
// and running can be loading. ActiveOnly re-checks the flag because the
// panel ignores the ProcessActive filter (see readystate.go).
func listRunningServers(ctx context.Context) ([]*gproto.Server, error) {
	const pageSize = 100
	enabled, active := true, true

	var out []*gproto.Server
	for offset := uint32(0); ; offset += pageSize {
		resp, err := serversSvc.FindServers(ctx, &servers.FindServersRequest{
			Filter: &servers.ServerFilter{
				Enabled:       &enabled,
				ProcessActive: &active,
			},
			Pagination: &common.Pagination{Limit: pageSize, Offset: offset},
		})
		if err != nil {
			return nil, err
		}
		batch := resp.GetServers()
		out = append(out, batch...)
		if len(batch) < pageSize || uint32(len(out)) >= uint32(resp.GetTotal()) {
			break
		}
	}
	return ActiveOnly(out), nil
}

type logReading struct {
	logPath   string // absolute nodefs path of the file read ("" if none)
	dated     bool
	size      int64
	mtime     int64 // unix seconds, 0 when the panel reports none
	bootSeen  bool
	readySeen bool
}

// readLog resolves the current run's log file for the server's game and scans
// its tail. ok=false means "could not read" (missing log, nodefs error,
// unsupported game): the caller freezes the previous state instead of
// guessing. A dated game whose directory has no matching file yet (the file
// appears a moment after start) is unreadable, not a new run.
func readLog(ctx context.Context, srv *gproto.Server) (logReading, bool) {
	spec, ok := LogSpecFor(srv.GetGameId())
	if !ok {
		return logReading{}, false
	}
	dir := srv.GetDir()
	nodeID := srv.GetDsId()

	logPath := ""
	if spec.Dated {
		logDir := path.Join(dir, spec.Dir)
		resp, err := fsSvc.ReadDir(ctx, &nodefs.ReadDirRequest{NodeId: nodeID, Path: logDir})
		if err != nil || resp.GetError() != "" {
			return logReading{}, false
		}
		names := make([]string, 0, len(resp.GetFiles()))
		for _, f := range resp.GetFiles() {
			if f != nil {
				names = append(names, f.GetName())
			}
		}
		picked := PickDatedLog(names, spec.Glob)
		if picked == "" {
			return logReading{}, false
		}
		logPath = path.Join(logDir, picked)
	} else {
		logPath = path.Join(dir, spec.File)
	}

	info, err := fsSvc.GetFileInfo(ctx, &nodefs.GetFileInfoRequest{
		NodeId: nodeID,
		Path:   logPath,
	})
	if err != nil || info.GetError() != "" || !info.GetFound() || info.GetFile() == nil {
		return logReading{}, false
	}

	size := int64(info.GetFile().GetSize())
	mtime := int64(info.GetFile().GetModificationTime())
	if size == 0 {
		return logReading{logPath: logPath, dated: spec.Dated, size: 0, mtime: mtime}, true
	}

	offset := int64(0)
	if size > cfg.MaxTailKB*1024 {
		offset = size - cfg.MaxTailKB*1024
	}
	length := size - offset

	dl, err := fsSvc.Download(ctx, &nodefs.DownloadRequest{
		NodeId: nodeID,
		Path:   logPath,
		Offset: uint64(offset),
		Length: uint64(length),
	})
	if err != nil || dl.GetError() != "" {
		return logReading{}, false
	}

	bootSeen, readySeen := ScanTail(srv.GetGameId(), dl.GetContent())
	return logReading{
		logPath:   logPath,
		dated:     spec.Dated,
		size:      size,
		mtime:     mtime,
		bootSeen:  bootSeen,
		readySeen: readySeen,
	}, true
}

func loadState(ctx context.Context) (StateDoc, error) {
	resp, err := storageSvc.Get(ctx, &storage.StorageGetRequest{Key: stateKey})
	if err != nil {
		return StateDoc{}, err
	}
	if resp.GetError() != "" {
		return StateDoc{}, errors.New(resp.GetError())
	}
	doc := StateDoc{Servers: map[string]*Entry{}}
	if resp.GetFound() && len(resp.GetPayload()) > 0 {
		if err := json.Unmarshal(resp.GetPayload(), &doc); err != nil {
			// A corrupted snapshot is not a reason to stop watching: start over.
			logger.Warn("cannot read the saved state; starting fresh", slog.String("error", err.Error()))
			return StateDoc{Servers: map[string]*Entry{}}, nil
		}
	}
	if doc.Servers == nil {
		doc.Servers = map[string]*Entry{}
	}
	return doc, nil
}

func saveState(ctx context.Context, doc StateDoc) error {
	payload, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	resp, err := storageSvc.Set(ctx, &storage.StorageSetRequest{Key: stateKey, Payload: payload})
	if err != nil {
		return err
	}
	if !resp.GetSuccess() {
		return errors.New(resp.GetError())
	}
	return nil
}

// logStateChange writes ONE panel-log line per server whenever its published
// state changes. The signature is persisted in lastlog/<id> so restarts and
// repeated ticks do not spam the panel log.
func logStateChange(ctx context.Context, srv *gproto.Server, prev, entry *Entry) {
	id := srv.GetId()
	key := lastLoggedKeyPrefix + strconv.FormatUint(id, 10)

	sig := ""
	if entry != nil {
		sig = entry.State
	}
	stored := ""
	if resp, err := storageSvc.Get(ctx, &storage.StorageGetRequest{Key: key}); err == nil && resp.GetFound() {
		stored = string(resp.GetPayload())
	}
	if stored == sig {
		return
	}

	name := srv.GetName()
	switch {
	case entry == nil:
		// Nothing to log.
	case entry.State == StateReady:
		logger.Info("game finished loading",
			slog.Uint64("server", id), slog.String("name", name),
			slog.String("game", srv.GetGameId()), slog.Int64("ready_at", entry.ReadyAt))
	case entry.State == StateStarting:
		logger.Info("game is loading",
			slog.Uint64("server", id), slog.String("name", name),
			slog.String("game", srv.GetGameId()))
	case entry.State == StateUnknown:
		logger.Warn("cannot read the game log; ready state unknown",
			slog.Uint64("server", id), slog.String("name", name),
			slog.String("game", srv.GetGameId()))
	}

	// Best effort: if the write fails the next tick simply logs again.
	_, _ = storageSvc.Set(ctx, &storage.StorageSetRequest{Key: key, Payload: []byte(sig)})
}
