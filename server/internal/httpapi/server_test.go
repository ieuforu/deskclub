package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/ieuforu/deskclub/server/internal/demo"
	"github.com/ieuforu/deskclub/server/internal/hub"
	"github.com/ieuforu/deskclub/server/internal/protocol"
)

func TestHealthAndDemoEndpoint(t *testing.T) {
	h := hub.New("demo")
	sim := demo.NewSimulator(func(agents []protocol.AgentSnapshot) {
		h.SetMemberAgents("studio", "demo", "studio", agents, true)
	})
	h.EnableDemo("studio", true)
	h.SetMemberAgents("studio", "demo", "studio", sim.Snapshot(), true)

	srv := httptest.NewServer(NewHandler(Config{
		Hub:      h,
		Demo:     sim,
		DemoRoom: "studio",
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 healthz, got %d", resp.StatusCode)
	}

	roomResp, err := http.Get(srv.URL + "/api/v1/rooms/studio")
	if err != nil {
		t.Fatal(err)
	}
	defer roomResp.Body.Close()
	var snap protocol.RoomSnapshot
	if err := json.NewDecoder(roomResp.Body).Decode(&snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Agents) != 5 || !snap.DemoEnabled {
		t.Fatalf("expected 5 demo agents, got %+v", snap)
	}

	trigResp, err := http.Post(srv.URL+"/api/v1/rooms/studio/demo", "application/json", bytes.NewBufferString(`{"action":"error"}`))
	if err != nil {
		t.Fatal(err)
	}
	trigResp.Body.Close()
	if trigResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on demo trigger, got %d", trigResp.StatusCode)
	}
}

func TestPublisherAndViewerWebSocketFlow(t *testing.T) {
	h := hub.New("serve")
	srv := httptest.NewServer(NewHandler(Config{Hub: h}))
	defer srv.Close()

	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	viewer, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/team/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.CloseNow()

	var initial protocol.RoomSnapshot
	if err := wsjson.Read(ctx, viewer, &initial); err != nil {
		t.Fatal(err)
	}
	if len(initial.Agents) != 0 {
		t.Fatalf("expected 0 initial agents, got %d", len(initial.Agents))
	}

	pub, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/team/publish", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.CloseNow()

	err = wsjson.Write(ctx, pub, protocol.PublishPayload{
		Owner: "kai",
		Agents: []protocol.AgentSnapshot{
			{
				ID:       "codex-1",
				Provider: protocol.ProviderCodex,
				Name:     "deskclub",
				State:    protocol.StateRunning,
				ToolKind: "Bash",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var updated protocol.RoomSnapshot
	if err := wsjson.Read(ctx, viewer, &updated); err != nil {
		t.Fatal(err)
	}
	if len(updated.Agents) != 1 || updated.Agents[0].Owner != "kai" || updated.Agents[0].State != protocol.StateRunning {
		t.Fatalf("unexpected viewer update: %+v", updated)
	}
}

func TestWebSocketOriginValidation(t *testing.T) {
	h := hub.New("serve")
	srv := httptest.NewServer(NewHandler(Config{
		Hub:            h,
		AllowedOrigins: []string{"http://localhost:5173"},
	}))
	defer srv.Close()

	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Cross-site Origin must be rejected with 403 on both /ws and /publish.
	for _, endpoint := range []string{"/api/v1/rooms/studio/ws", "/api/v1/rooms/studio/publish"} {
		for _, badOrigin := range []string{"https://evil.example", "null"} {
			conn, resp, err := websocket.Dial(ctx, wsURL+endpoint, &websocket.DialOptions{
				HTTPHeader: http.Header{"Origin": []string{badOrigin}},
			})
			if err == nil {
				conn.CloseNow()
				t.Fatalf("expected %s with Origin %q to fail", endpoint, badOrigin)
			}
			if resp == nil || resp.StatusCode != http.StatusForbidden {
				t.Fatalf("expected 403 for %s with Origin %q, got resp=%v err=%v", endpoint, badOrigin, resp, err)
			}
		}
	}

	// Same-origin Origin must succeed on /ws and /publish.
	for _, endpoint := range []string{"/api/v1/rooms/studio/ws", "/api/v1/rooms/studio/publish"} {
		conn, _, err := websocket.Dial(ctx, wsURL+endpoint, &websocket.DialOptions{
			HTTPHeader: http.Header{"Origin": []string{srv.URL}},
		})
		if err != nil {
			t.Fatalf("expected same-origin %s to succeed: %v", endpoint, err)
		}
		conn.CloseNow()
	}

	// Configured AllowedOrigins permits /ws viewer, but NEVER /publish.
	viewerConn, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/studio/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://localhost:5173"}},
	})
	if err != nil {
		t.Fatalf("expected configured allowed origin on /ws to succeed: %v", err)
	}
	viewerConn.CloseNow()

	pubConn, pubResp, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/studio/publish", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://localhost:5173"}},
	})
	if err == nil {
		pubConn.CloseNow()
		t.Fatal("expected cross-origin /publish to be rejected even when listed in AllowedOrigins")
	}
	if pubResp == nil || pubResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin /publish, got resp=%v err=%v", pubResp, err)
	}
}

func TestNonDemoModeRejectsDemoTriggers(t *testing.T) {
	var typedNilSim *demo.Simulator
	cases := []struct {
		name string
		demo DemoController
	}{
		{name: "nil_interface", demo: nil},
		{name: "typed_nil_simulator", demo: typedNilSim},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := hub.New("solo")
			srv := httptest.NewServer(NewHandler(Config{
				Hub:  h,
				Demo: tc.demo,
			}))
			defer srv.Close()

			resp, err := http.Post(srv.URL+"/api/v1/rooms/studio/demo", "application/json", bytes.NewBufferString(`{"action":"spawn"}`))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Fatalf("expected 404 when demo is disabled, got %d", resp.StatusCode)
			}

			snap := h.Snapshot("studio")
			if len(snap.Agents) != 0 || snap.DemoEnabled {
				t.Fatalf("expected no fake agents in non-demo session, got %+v", snap)
			}
		})
	}
}

func TestPublisherReadTimeoutClosesSilentPublisher(t *testing.T) {
	h := hub.New("serve")
	srv := httptest.NewServer(NewHandler(Config{
		Hub:                  h,
		PublisherReadTimeout: 80 * time.Millisecond,
	}))
	defer srv.Close()

	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	viewer, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/team/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer viewer.CloseNow()

	var initial protocol.RoomSnapshot
	if err := wsjson.Read(ctx, viewer, &initial); err != nil {
		t.Fatal(err)
	}

	pub, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/team/publish", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pub.CloseNow()

	if err := wsjson.Write(ctx, pub, protocol.PublishPayload{
		Owner: "aria",
		Agents: []protocol.AgentSnapshot{
			{ID: "a1", Provider: protocol.ProviderClaude, Name: "repo", State: protocol.StateEditing, ToolKind: "Edit"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	var withAgent protocol.RoomSnapshot
	if err := wsjson.Read(ctx, viewer, &withAgent); err != nil {
		t.Fatal(err)
	}
	if len(withAgent.Agents) != 1 {
		t.Fatalf("expected 1 published agent, got %+v", withAgent)
	}

	// Hold publisher silent past PublisherReadTimeout; server should drop publisher and broadcast empty room.
	var afterTimeout protocol.RoomSnapshot
	if err := wsjson.Read(ctx, viewer, &afterTimeout); err != nil {
		t.Fatal(err)
	}
	if len(afterTimeout.Agents) != 0 {
		t.Fatalf("expected silent publisher to be evicted after read timeout, got %+v", afterTimeout)
	}
}

func TestIPv6AllowedOriginAndDemoCSRFProtection(t *testing.T) {
	h := hub.New("demo")
	sim := demo.NewSimulator(func(agents []protocol.AgentSnapshot) {
		h.SetMemberAgents("studio", "demo", "studio", agents, true)
	})
	h.EnableDemo("studio", true)
	h.SetMemberAgents("studio", "demo", "studio", sim.Snapshot(), true)

	srv := httptest.NewServer(NewHandler(Config{
		Hub:            h,
		Demo:           sim,
		DemoRoom:       "studio",
		AllowedOrigins: []string{"http://[::1]:5173"},
	}))
	defer srv.Close()

	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// IPv6 bracketed AllowedOrigins must not be rejected by glob character-class matching.
	viewerConn, _, err := websocket.Dial(ctx, wsURL+"/api/v1/rooms/studio/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://[::1]:5173"}},
	})
	if err != nil {
		t.Fatalf("expected IPv6 allowed origin on /ws to succeed: %v", err)
	}
	viewerConn.CloseNow()

	// Cross-origin simple POST (e.g. text/plain without preflight) to /demo must be rejected with 403.
	beforeRev := h.Snapshot("studio").Revision
	evilReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/rooms/studio/demo", bytes.NewBufferString(`{"action":"spawn"}`))
	if err != nil {
		t.Fatal(err)
	}
	evilReq.Header.Set("Origin", "https://evil.example")
	evilReq.Header.Set("Content-Type", "text/plain")
	evilResp, err := http.DefaultClient.Do(evilReq)
	if err != nil {
		t.Fatal(err)
	}
	evilResp.Body.Close()
	if evilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin POST /demo, got %d", evilResp.StatusCode)
	}
	if gotRev := h.Snapshot("studio").Revision; gotRev != beforeRev {
		t.Fatalf("expected room revision unchanged (%d) after blocked cross-origin POST, got %d", beforeRev, gotRev)
	}

	// Authorized origin POST /demo must still succeed.
	okReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/rooms/studio/demo", bytes.NewBufferString(`{"action":"spawn"}`))
	if err != nil {
		t.Fatal(err)
	}
	okReq.Header.Set("Origin", "http://[::1]:5173")
	okReq.Header.Set("Content-Type", "application/json")
	okResp, err := http.DefaultClient.Do(okReq)
	if err != nil {
		t.Fatal(err)
	}
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on allowed-origin POST /demo, got %d", okResp.StatusCode)
	}
}

