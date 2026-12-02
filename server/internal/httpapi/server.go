package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/ieuforu/deskclub/server/internal/assets"
	"github.com/ieuforu/deskclub/server/internal/hub"
	"github.com/ieuforu/deskclub/server/internal/protocol"
)

const (
	maxPublishBytes = 64 * 1024
	wsHeartbeat     = 25 * time.Second
)

// DemoController handles interactive demo room triggers.
type DemoController interface {
	Trigger(action string) bool
}

// Config configures the deskclub HTTP/WebSocket server.
type Config struct {
	Hub      *hub.Hub
	Demo     DemoController
	DemoRoom string
}

// NewHandler builds the HTTP router for deskclub APIs, WebSockets, and embedded SPA assets.
func NewHandler(cfg Config) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("GET /api/v1/rooms/{room}", func(w http.ResponseWriter, r *http.Request) {
		room, ok := protocol.NormalizeRoom(r.PathValue("room"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_room"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, cfg.Hub.Snapshot(room))
	})

	mux.HandleFunc("GET /api/v1/rooms/{room}/ws", func(w http.ResponseWriter, r *http.Request) {
		handleViewerWS(w, r, cfg.Hub)
	})

	mux.HandleFunc("GET /api/v1/rooms/{room}/publish", func(w http.ResponseWriter, r *http.Request) {
		handlePublisherWS(w, r, cfg.Hub)
	})

	mux.HandleFunc("POST /api/v1/rooms/{room}/demo", func(w http.ResponseWriter, r *http.Request) {
		room, ok := protocol.NormalizeRoom(r.PathValue("room"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_room"})
			return
		}
		if cfg.Demo == nil || (cfg.DemoRoom != "" && cfg.DemoRoom != room) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "demo_disabled"})
			return
		}
		var body struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_body"})
			return
		}
		if !cfg.Demo.Trigger(body.Action) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown_action"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.Handle("/", newSPAHandler())
	return mux
}

func handleViewerWS(w http.ResponseWriter, r *http.Request, h *hub.Hub) {
	room, ok := protocol.NormalizeRoom(r.PathValue("room"))
	if !ok {
		http.Error(w, "invalid room", http.StatusBadRequest)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()

	ctx := conn.CloseRead(r.Context())
	initial, ch, unsub := h.Subscribe(room)
	defer unsub()

	if err := writeSnapshotWS(ctx, conn, initial); err != nil {
		return
	}

	ticker := time.NewTicker(wsHeartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case snap, open := <-ch:
			if !open {
				return
			}
			if err := writeSnapshotWS(ctx, conn, snap); err != nil {
				return
			}
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func writeSnapshotWS(ctx context.Context, conn *websocket.Conn, snap protocol.RoomSnapshot) error {
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return wsjson.Write(writeCtx, conn, snap)
}

func handlePublisherWS(w http.ResponseWriter, r *http.Request, h *hub.Hub) {
	room, ok := protocol.NormalizeRoom(r.PathValue("room"))
	if !ok {
		http.Error(w, "invalid room", http.StatusBadRequest)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		return
	}
	conn.SetReadLimit(maxPublishBytes)
	defer conn.CloseNow()

	sourceID := newPublisherID()
	defer h.RemoveMember(room, sourceID)

	for {
		var payload protocol.PublishPayload
		if err := wsjson.Read(r.Context(), conn, &payload); err != nil {
			return
		}
		h.SetMemberAgents(room, sourceID, payload.Owner, payload.Agents, false)
	}
}

func newPublisherID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "pub"
	}
	return "pub-" + hex.EncodeToString(buf[:])
}

func newSPAHandler() http.Handler {
	sub, err := fs.Sub(assets.Dist, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleaned != "" && cleaned != "." {
			if info, err := fs.Stat(sub, cleaned); err == nil && !info.IsDir() {
				if strings.HasPrefix(cleaned, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		indexBytes, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "deskclub frontend assets not embedded yet; run make build", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexBytes)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
