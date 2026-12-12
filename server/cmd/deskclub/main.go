package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"os/user"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/ieuforu/deskclub/server/internal/demo"
	"github.com/ieuforu/deskclub/server/internal/httpapi"
	"github.com/ieuforu/deskclub/server/internal/hub"
	"github.com/ieuforu/deskclub/server/internal/protocol"
	"github.com/ieuforu/deskclub/server/internal/watcher"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
			return
		case "join":
			runJoin(os.Args[2:])
			return
		case "version", "-v", "--version":
			fmt.Printf("deskclub %s\n", version)
			return
		case "help", "-h", "--help":
			printUsage()
			return
		}
	}
	runSolo(os.Args[1:])
}

func printUsage() {
	fmt.Println(`deskclub — lo-fi pixel studio for your AI coding agents

Usage:
  deskclub [flags]                Run local studio watching Claude Code & Codex
  deskclub serve [flags]          Host a multi-room team relay server
  deskclub join <url> [flags]     Publish your local agents into a team room
  deskclub version                Print version information

Solo flags:
  --addr string              Listen address (default "127.0.0.1:7788")
  --room string              Studio room name (default "studio")
  --as string                Your display handle (default current user)
  --private                  Redact project names to agent-1, agent-2, ...
  --demo                     Run with simulated crew (no local agent required)
  --allowed-origins string   Comma-separated extra WebSocket origins

Serve flags:
  --addr string              Listen address (default ":7788")
  --demo-room                Enable live demo simulator at /?room=demo
  --allowed-origins string   Comma-separated extra WebSocket origins

Join flags:
  --room string       Target room slug (default "studio")
  --as string         Your teammate handle (default current user)
  --private           Redact project names
  --demo              Publish simulated crew instead of local transcripts`)
}

func runSolo(args []string) {
	fs := flag.NewFlagSet("deskclub", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:7788", "listen address")
	roomRaw := fs.String("room", "studio", "room slug")
	owner := fs.String("as", defaultOwner(), "display handle")
	privateMode := fs.Bool("private", false, "redact project names")
	demoMode := fs.Bool("demo", false, "run built-in demo crew")
	allowedOrigins := fs.String("allowed-origins", "", "comma-separated extra WebSocket origins")
	_ = fs.Parse(args)

	room, ok := protocol.NormalizeRoom(*roomRaw)
	if !ok {
		log.Fatalf("invalid room name %q (use 1-32 lowercase letters, digits, - or _)", *roomRaw)
	}

	mode := "solo"
	if *demoMode {
		mode = "demo"
	}

	h := hub.New(mode)
	var demoCtrl httpapi.DemoController
	var demoRoom string

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go h.RunReaper(ctx)

	if *demoMode {
		demoRoom = room
		sim := demo.NewSimulator(func(agents []protocol.AgentSnapshot) {
			h.SetMemberAgents(room, "demo", *owner, agents, true)
		})
		h.EnableDemo(room, true)
		demoCtrl = sim
		go sim.Run(ctx)
	} else {
		w := watcher.New(*owner, *privateMode)
		go w.Run(ctx, func(agents []protocol.AgentSnapshot) {
			h.SetMemberAgents(room, "local", *owner, agents, true)
		})
	}

	handler := httpapi.NewHandler(httpapi.Config{
		Hub:            h,
		Demo:           demoCtrl,
		DemoRoom:       demoRoom,
		AllowedOrigins: splitCSV(*allowedOrigins),
	})

	serveHTTP(ctx, *addr, handler, func(bound string) {
		fmt.Printf("\n  deskclub studio (%s)\n", mode)
		fmt.Printf("  → http://%s/?room=%s\n\n", displayHost(bound), room)
		if !*demoMode {
			fmt.Println("  Watching ~/.claude and ~/.codex (code & prompts never leave your machine)")
			fmt.Println("  Tip: run with --demo anytime to preview an active 5-agent crew.")
			fmt.Println()
		}
	})
}

func runServe(args []string) {
	fs := flag.NewFlagSet("deskclub serve", flag.ExitOnError)
	addr := fs.String("addr", ":7788", "listen address")
	demoRoom := fs.Bool("demo-room", false, "enable interactive demo at ?room=demo")
	allowedOrigins := fs.String("allowed-origins", "", "comma-separated extra WebSocket origins")
	_ = fs.Parse(args)

	h := hub.New("serve")
	var demoCtrl httpapi.DemoController
	var demoSlug string

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go h.RunReaper(ctx)

	if *demoRoom {
		demoSlug = "demo"
		sim := demo.NewSimulator(func(agents []protocol.AgentSnapshot) {
			h.SetMemberAgents(demoSlug, "demo", "studio", agents, true)
		})
		h.EnableDemo(demoSlug, true)
		demoCtrl = sim
		go sim.Run(ctx)
	}

	handler := httpapi.NewHandler(httpapi.Config{
		Hub:            h,
		Demo:           demoCtrl,
		DemoRoom:       demoSlug,
		AllowedOrigins: splitCSV(*allowedOrigins),
	})

	serveHTTP(ctx, *addr, handler, func(bound string) {
		fmt.Printf("\n  deskclub relay server listening on http://%s\n", displayHost(bound))
		fmt.Println("  Teammates can join via:")
		fmt.Printf("    deskclub join http://%s --room studio --as <your-name>\n\n", displayHost(bound))
	})
}

func runJoin(args []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		log.Fatal("usage: deskclub join <server-url> [--room studio] [--as handle] [--private] [--demo]")
	}
	target := args[0]
	fs := flag.NewFlagSet("deskclub join", flag.ExitOnError)
	roomRaw := fs.String("room", "studio", "target room slug")
	owner := fs.String("as", defaultOwner(), "teammate handle")
	privateMode := fs.Bool("private", false, "redact project names")
	demoMode := fs.Bool("demo", false, "publish simulated agents")
	_ = fs.Parse(args[1:])

	room, ok := protocol.NormalizeRoom(*roomRaw)
	if !ok {
		log.Fatalf("invalid room name %q", *roomRaw)
	}

	wsEndpoint, err := buildPublishWSURL(target, room)
	if err != nil {
		log.Fatalf("invalid server url %q: %v", target, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	latestCh := make(chan []protocol.AgentSnapshot, 4)
	if *demoMode {
		sim := demo.NewSimulator(func(agents []protocol.AgentSnapshot) {
			for i := range agents {
				agents[i].Owner = *owner
			}
			select {
			case latestCh <- agents:
			default:
				select {
				case <-latestCh:
				default:
				}
				latestCh <- agents
			}
		})
		go sim.Run(ctx)
	} else {
		w := watcher.New(*owner, *privateMode)
		go w.Run(ctx, func(agents []protocol.AgentSnapshot) {
			select {
			case latestCh <- agents:
			default:
				select {
				case <-latestCh:
				default:
				}
				latestCh <- agents
			}
		})
	}

	fmt.Printf("deskclub join → publishing %s's agents to %s (room=%s)\n", *owner, target, room)

	var current []protocol.AgentSnapshot
	for ctx.Err() == nil {
		err := publishSession(ctx, wsEndpoint, *owner, &current, latestCh)
		if ctx.Err() != nil {
			return
		}
		log.Printf("connection closed (%v), retrying in 2s...", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func publishSession(ctx context.Context, wsURL, owner string, current *[]protocol.AgentSnapshot, updates <-chan []protocol.AgentSnapshot) error {
	dialCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	conn, _, err := websocket.Dial(dialCtx, wsURL, nil)
	cancel()
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	ctx = conn.CloseRead(ctx)

	send := func(agents []protocol.AgentSnapshot) error {
		writeCtx, wCancel := context.WithTimeout(ctx, 5*time.Second)
		defer wCancel()
		return wsjson.Write(writeCtx, conn, protocol.PublishPayload{
			Owner:  owner,
			Agents: agents,
		})
	}

	if err := send(*current); err != nil {
		return err
	}

	heartbeat := time.NewTicker(5 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case agents := <-updates:
			*current = agents
			if err := send(*current); err != nil {
				return err
			}
		case <-heartbeat.C:
			if err := send(*current); err != nil {
				return err
			}
		}
	}
}

func buildPublishWSURL(rawTarget, room string) (string, error) {
	trimmed := strings.TrimSpace(rawTarget)
	if trimmed == "" {
		return "", errors.New("empty server url")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", err
	}
	if u.Host == "" {
		return "", errors.New("missing host in server url")
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/rooms/" + room + "/publish"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func serveHTTP(ctx context.Context, addr string, handler http.Handler, onListen func(bound string)) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	onListen(ln.Addr().String())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func displayHost(bound string) string {
	if strings.HasPrefix(bound, ":") {
		return "127.0.0.1" + bound
	}
	if strings.HasPrefix(bound, "[::]:") {
		return "127.0.0.1:" + strings.TrimPrefix(bound, "[::]:")
	}
	if strings.HasPrefix(bound, "0.0.0.0:") {
		return "127.0.0.1:" + strings.TrimPrefix(bound, "0.0.0.0:")
	}
	return bound
}

func defaultOwner() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return protocol.SanitizeHandle(u.Username, "member", 24)
	}
	return "member"
}
