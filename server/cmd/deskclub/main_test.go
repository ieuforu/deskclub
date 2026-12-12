package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/ieuforu/deskclub/server/internal/httpapi"
	"github.com/ieuforu/deskclub/server/internal/hub"
	"github.com/ieuforu/deskclub/server/internal/protocol"
)

func TestServeHTTPImmediateShutdownWithActiveWebSocketAndPublishSessionCloseRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	h := hub.New("serve")
	handler := httpapi.NewHandler(httpapi.Config{Hub: h})

	boundCh := make(chan string, 1)
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		serveHTTP(ctx, "127.0.0.1:0", handler, func(bound string) {
			boundCh <- bound
		})
	}()

	bound := <-boundCh
	wsBase := "ws://" + bound

	dialCtx, dialCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dialCancel()

	viewer, _, err := websocket.Dial(dialCtx, wsBase+"/api/v1/rooms/studio/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://" + bound}},
	})
	if err != nil {
		t.Fatalf("viewer dial failed: %v", err)
	}
	defer viewer.CloseNow()

	updates := make(chan []protocol.AgentSnapshot, 1)
	current := []protocol.AgentSnapshot{
		{ID: "a1", Provider: protocol.ProviderCodex, Name: "deskclub", State: protocol.StateRunning, ToolKind: "Bash"},
	}
	pubErrCh := make(chan error, 1)
	go func() {
		pubURL, _ := buildPublishWSURL("http://"+bound, "studio")
		pubErrCh <- publishSession(ctx, pubURL, "kai", &current, updates)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(h.Snapshot("studio").Agents) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(h.Snapshot("studio").Agents) != 1 {
		t.Fatal("expected publishSession to publish 1 agent")
	}

	// Cancelling BaseContext must shut down serveHTTP well below the 5s shutdown timeout.
	start := time.Now()
	cancel()

	select {
	case <-doneCh:
		if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
			t.Fatalf("expected immediate shutdown via BaseContext, took %v", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serveHTTP hung on shutdown with active WebSocket")
	}

	select {
	case <-pubErrCh:
	case <-time.After(2 * time.Second):
		t.Fatal("publishSession did not exit on context cancel")
	}
}
