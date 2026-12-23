//go:build wasip1

package main

import (
	"context"
	"log/slog"

	pluginproto "github.com/gameap/gameap/pkg/plugin/proto"
	"github.com/gameap/gameap/pkg/plugin/sdk"
	"github.com/gameap/gameap/pkg/plugin/sdk/log"
	"github.com/gameap/gameap/pkg/plugin/sdk/nodefs"
	"github.com/gameap/gameap/pkg/plugin/sdk/scheduler"
	"github.com/gameap/gameap/pkg/plugin/sdk/servers"
	"github.com/gameap/gameap/pkg/plugin/sdk/storage"
)

func main() {}

const pluginVersion = "0.1.1"

// strPtr is the SDK convention for optional string fields.
func strPtr(s string) *string { return &s }

var (
	logger       *slog.Logger
	schedulerSvc scheduler.SchedulerService
	serversSvc   servers.ServersService
	fsSvc        nodefs.NodeFSService
	storageSvc   storage.StorageService
	cfg          Config
)

const taskName = "ready-state"

func init() {
	logger = log.NewLogger()
	schedulerSvc = scheduler.NewSchedulerService()
	serversSvc = servers.NewServersService()
	fsSvc = nodefs.NewNodeFSService()
	storageSvc = storage.NewStorageService()

	pluginproto.RegisterPluginService(&ReadyStatePlugin{})
	scheduler.RegisterScheduledTaskHandler(&taskHandler{})
}

// ReadyStatePlugin watches game logs and publishes, per server, whether the
// game finished loading (ready), is still booting (starting), failed to load
// (failed) or the log could not be read (unknown). The Discord bot reads the
// snapshot through GET /state; the panel server page shows it in a block.
type ReadyStatePlugin struct {
	sdk.EmptyPluginService
}

func (p *ReadyStatePlugin) GetInfo(
	_ context.Context,
	_ *pluginproto.GetInfoRequest,
) (*pluginproto.PluginInfo, error) {
	return &pluginproto.PluginInfo{
		Id:          "readystate",
		Name:        "Ready State",
		Version:     pluginVersion,
		Description: "Tells whether a game server finished loading or is still booting, by watching the log the server already writes (Minecraft, Hytale, Sons of the Forest). Shows a loading/ready block on the server page and serves GET /state for external bridges (e.g. the Discord bot).",
		Author:      "neyzerth",
		ApiVersion:  "1",
		// files: the SDK's nodefs service is a 16-method interface, so a
		// plugin that reads a log still links every nodefs host import —
		// including the write calls — and the panel derives `files` from the
		// import section. The plugin only ever calls ReadDir, GetFileInfo
		// and Download, but the declared grant must cover what the binary
		// links, or the upload dry-run warns about undeclared capabilities
		// and the calls are refused until granted.
		// manage_servers: the SDK's servers service links save/delete too,
		// so the panel derives it the same way. This plugin only lists
		// servers (find_servers, no grant needed at call time) and never
		// saves or deletes one.
		// listen_events: SERVER_POST_START/STOP/RESTART mark the run.
		RequiredPermissions: []string{"files", "manage_servers", "listen_events"},
	}, nil
}

func (p *ReadyStatePlugin) Initialize(
	ctx context.Context,
	req *pluginproto.InitializeRequest,
) (*pluginproto.InitializeResponse, error) {
	parsed, err := ParseConfig(req.GetConfig())
	if err != nil {
		return &pluginproto.InitializeResponse{
			Result: &pluginproto.Result{Success: false, Error: strPtr(err.Error())},
		}, nil
	}
	cfg = parsed

	registerTask(ctx)
	logger.Info("ready state ready",
		slog.Int("poll_seconds", cfg.PollSeconds),
		slog.Any("games", cfg.Games),
		slog.Int("servers", len(cfg.Servers)),
	)

	return &pluginproto.InitializeResponse{Result: &pluginproto.Result{Success: true}}, nil
}

func (p *ReadyStatePlugin) Shutdown(
	_ context.Context,
	_ *pluginproto.ShutdownRequest,
) (*pluginproto.ShutdownResponse, error) {
	return &pluginproto.ShutdownResponse{Result: &pluginproto.Result{Success: true}}, nil
}

// registerTask upserts the periodic task; re-registering on every load is safe
// (the scheduler treats AddTask as an upsert by name).
func registerTask(ctx context.Context) {
	resp, err := schedulerSvc.AddTask(ctx, &scheduler.AddTaskRequest{
		Name:       taskName,
		IntervalMs: int64(cfg.PollSeconds) * 1000,
		// Half the interval, so a slow tick does not collide with the next slot.
		TimeoutMs: int64(cfg.PollSeconds) * 500,
	})
	if err != nil {
		logger.Error("cannot register the scheduled task", slog.String("error", err.Error()))
		return
	}
	if !resp.GetSuccess() {
		logger.Error("the scheduler rejected the task", slog.String("error", resp.GetError()))
	}
}

type taskHandler struct{}

func (h *taskHandler) HandleScheduledTask(
	ctx context.Context,
	req *scheduler.HandleScheduledTaskRequest,
) (*scheduler.HandleScheduledTaskResponse, error) {
	if req.GetTaskName() != taskName {
		return &scheduler.HandleScheduledTaskResponse{}, nil
	}
	if err := runTick(ctx); err != nil {
		logger.Warn("ready-state check failed", slog.String("error", err.Error()))
	}
	return &scheduler.HandleScheduledTaskResponse{}, nil
}
