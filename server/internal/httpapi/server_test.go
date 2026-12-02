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
