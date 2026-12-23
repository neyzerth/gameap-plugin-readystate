//go:build wasip1

package main

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	pluginproto "github.com/gameap/gameap/pkg/plugin/proto"
)

// stateMu serializes the read-modify-write of the snapshot: the event
// dispatcher delivers events asynchronously and the tick may run at the same
// time. It is the same guard the discordconfig plugin uses for its queue.
var stateMu sync.Mutex

// GetSubscribedEvents subscribes to the server lifecycle post-events. Unlike
// a consumer that only announces panel actions, every start counts here, so
// there is no user filter: a server started by another plugin (or the
// daemon) is loading all the same.
func (p *ReadyStatePlugin) GetSubscribedEvents(
	_ context.Context,
	_ *pluginproto.GetSubscribedEventsRequest,
) (*pluginproto.GetSubscribedEventsResponse, error) {
	return &pluginproto.GetSubscribedEventsResponse{
		Events: []pluginproto.EventType{
			pluginproto.EventType_EVENT_TYPE_SERVER_POST_START,
			pluginproto.EventType_EVENT_TYPE_SERVER_POST_STOP,
			pluginproto.EventType_EVENT_TYPE_SERVER_POST_RESTART,
		},
	}, nil
}

// HandleEvent folds one lifecycle event into the snapshot: POST_START and
// POST_RESTART begin a run ("starting" from now, whatever the tail still
// shows of the previous run); POST_STOP closes it ("failed" if it never got
// ready, "stopped" if it had).
func (p *ReadyStatePlugin) HandleEvent(
	ctx context.Context,
	event *pluginproto.Event,
) (*pluginproto.EventResult, error) {
	id, action, ok := lifecycleEvent(event)
	if !ok {
		return &pluginproto.EventResult{Handled: false}, nil
	}
	if err := applyLifecycle(ctx, id, action); err != nil {
		logger.Warn("ready-state event: cannot update the snapshot",
			slog.Uint64("server", id), slog.String("action", action),
			slog.String("error", err.Error()))
		return &pluginproto.EventResult{Handled: false}, nil
	}
	return &pluginproto.EventResult{Handled: true}, nil
}

// lifecycleEvent extracts (serverID, action) from a POST_* event, or reports
// false for anything else. Pure enough to reason about without storage.
func lifecycleEvent(event *pluginproto.Event) (uint64, string, bool) {
	if event == nil {
		return 0, "", false
	}
	var action string
	switch event.GetType() {
	case pluginproto.EventType_EVENT_TYPE_SERVER_POST_START,
		pluginproto.EventType_EVENT_TYPE_SERVER_POST_RESTART:
		action = "start"
	case pluginproto.EventType_EVENT_TYPE_SERVER_POST_STOP:
		action = "stop"
	default:
		return 0, "", false
	}
	serverEvent := event.GetServerEvent()
	if serverEvent == nil || serverEvent.GetServer() == nil || serverEvent.GetServer().GetId() == 0 {
		return 0, "", false
	}
	return serverEvent.GetServer().GetId(), action, true
}

func applyLifecycle(ctx context.Context, serverID uint64, action string) error {
	stateMu.Lock()
	defer stateMu.Unlock()

	doc, err := loadState(ctx)
	if err != nil {
		return err
	}
	key := strconv.FormatUint(serverID, 10)
	now := eventNow()
	prev := doc.Servers[key]
	if action == "stop" {
		doc.Servers[key] = MarkStopped(prev, now)
	} else {
		doc.Servers[key] = MarkStarting(prev, now)
	}
	return saveState(ctx, doc)
}

func eventNow() int64 {
	return time.Now().Unix()
}
