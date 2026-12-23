//go:build wasip1

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	pluginproto "github.com/gameap/gameap/pkg/plugin/proto"
	"github.com/gameap/gameap/pkg/plugin/sdk/storage"
)

// GetHTTPRoutes publishes the read-only snapshot the server page and external
// bridges (the Discord bot) poll. RequiresAuth without AdminOnly, so the
// bot's PAT can read it without being admin — same posture as the autostop
// plugin's /notices.
func (p *ReadyStatePlugin) GetHTTPRoutes(
	_ context.Context,
	_ *pluginproto.GetHTTPRoutesRequest,
) (*pluginproto.GetHTTPRoutesResponse, error) {
	return &pluginproto.GetHTTPRoutesResponse{
		Routes: []*pluginproto.HTTPRoute{
			{
				Path:         "/state",
				Methods:      []string{http.MethodGet},
				RequiresAuth: true,
				AdminOnly:    false,
				Description:  "Per-server loading state (starting/ready/failed/stopped/unknown) for external bridges (e.g. discord bot)",
			},
		},
	}, nil
}

func (p *ReadyStatePlugin) HandleHTTPRequest(
	ctx context.Context,
	req *pluginproto.HTTPRequest,
) (*pluginproto.HTTPResponse, error) {
	switch req.Path {
	case "/state":
		if req.Method != http.MethodGet {
			return jsonError(http.StatusMethodNotAllowed, "method not allowed"), nil
		}
		return p.handleGetState(ctx)
	default:
		return jsonError(http.StatusNotFound, "not found"), nil
	}
}

func (p *ReadyStatePlugin) handleGetState(ctx context.Context) (*pluginproto.HTTPResponse, error) {
	doc, err := loadStateHTTP(ctx)
	if err != nil {
		return jsonError(http.StatusInternalServerError, "cannot read the state"), nil
	}
	if doc.Servers == nil {
		doc.Servers = map[string]*Entry{}
	}
	return jsonResponse(http.StatusOK, map[string]any{"servers": doc.Servers}), nil
}

// loadStateHTTP reads the snapshot without the tick's error wrapping: the
// route answers 200 with an empty snapshot rather than failing when storage
// is momentarily unavailable, so a bridge never mistakes a storage hiccup
// for "every server is stopped".
func loadStateHTTP(ctx context.Context) (StateDoc, error) {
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
			return StateDoc{Servers: map[string]*Entry{}}, nil
		}
	}
	return doc, nil
}

func jsonResponse(status int, body any) *pluginproto.HTTPResponse {
	payload, err := json.Marshal(body)
	if err != nil {
		payload = []byte(`{"error":"internal error"}`)
		status = http.StatusInternalServerError
	}
	return &pluginproto.HTTPResponse{
		StatusCode: int32(status),
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       payload,
	}
}

func jsonError(status int, message string) *pluginproto.HTTPResponse {
	return jsonResponse(status, map[string]string{"error": message})
}
