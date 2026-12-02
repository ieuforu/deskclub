import { useEffect, useMemo, useRef, useState } from 'react';
import { useRoom } from './protocol/useRoom';
import type { AgentSnapshot } from './protocol/types';
import { STATE_COLORS } from './studio/palette';
import { StudioRenderer } from './studio/renderer';

function getRoomFromQuery(): string {
  const params = new URLSearchParams(window.location.search);
  const raw = params.get('room')?.trim().toLowerCase() ?? '';
  return raw || 'studio';
}

function formatDuration(startedAt: number, serverTime: number): string {
  const mins = Math.max(1, Math.floor((serverTime - startedAt) / 60000));
  if (mins < 60) return `${mins}m`;
  const h = Math.floor(mins / 60);
  const m = mins % 60;
  return `${h}h ${m}m`;
}

export function App() {
  const room = useMemo(() => getRoomFromQuery(), []);
  const { snapshot, status, triggerDemo } = useRoom(room);

  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const rendererRef = useRef<StudioRenderer | null>(null);
  const joinDialogRef = useRef<HTMLDialogElement | null>(null);

  const [paused, setPaused] = useState(false);
  const [zenMode, setZenMode] = useState(false);
  const [showFeed, setShowFeed] = useState(true);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [copiedCmd, setCopiedCmd] = useState(false);

  const agents = snapshot?.agents ?? [];
  const activeAgents = agents.filter((a) => a.state !== 'idle').length;
  const selectedAgent: AgentSnapshot | undefined = agents.find((a) => a.id === selectedId);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const renderer = new StudioRenderer(canvas, {
      onSelectAgent: (id) => setSelectedId(id),
    });
    rendererRef.current = renderer;
    renderer.start();

    const onResize = () => renderer.resize();
    window.addEventListener('resize', onResize);

    return () => {
      window.removeEventListener('resize', onResize);
      renderer.destroy();
      rendererRef.current = null;
    };
  }, []);

  useEffect(() => {
    rendererRef.current?.setRoomData(snapshot?.room ?? room, agents);
  }, [snapshot, room, agents]);

  useEffect(() => {
    rendererRef.current?.setPaused(paused);
  }, [paused]);

  useEffect(() => {
    rendererRef.current?.setSelectedId(selectedId);
  }, [selectedId]);

  // Light-dismiss fallback for browsers lacking <dialog closedby="any">
  useEffect(() => {
    const dialog = joinDialogRef.current;
    if (!dialog) return;
    if ('closedBy' in HTMLDialogElement.prototype) return;

    const outside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };

    let pressedOutside = false;
    const onDown = (e: PointerEvent) => {
      pressedOutside = outside(e);
    };
    const onUp = (e: PointerEvent) => {
      if (pressedOutside && outside(e)) {
        dialog.close();
      }
    };

    dialog.addEventListener('pointerdown', onDown);
    dialog.addEventListener('pointerup', onUp);
    return () => {
      dialog.removeEventListener('pointerdown', onDown);
      dialog.removeEventListener('pointerup', onUp);
    };
  }, []);

  // Keyboard shortcut: 'h' toggles clean Zen / Record mode when not inside a modal.
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() === 'h' && !joinDialogRef.current?.open) {
        const tag = (e.target as HTMLElement | null)?.tagName;
        if (tag === 'INPUT' || tag === 'TEXTAREA') return;
        setZenMode((v) => !v);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const joinCommand = `deskclub join ${window.location.origin} --room ${room} --as <your-name>`;

  const handleCopyCommand = async () => {
    try {
      await navigator.clipboard.writeText(joinCommand);
      setCopiedCmd(true);
      window.setTimeout(() => setCopiedCmd(false), 1800);
    } catch {
      // Ignore clipboard failures in restricted contexts
    }
  };

  return (
    <main className="studio-shell">
      <canvas
        ref={canvasRef}
        className="studio-canvas"
        aria-label="deskclub pixel studio showing active AI coding agents"
        onPointerMove={(e) => rendererRef.current?.handlePointerMove(e.clientX, e.clientY)}
        onClick={(e) => rendererRef.current?.handleClick(e.clientX, e.clientY)}
      />

      {!zenMode ? (
        <header className="hud-topbar">
          <div className="hud-cluster">
            <span className="brand-mark">
              <span className={`live-dot status-${status}`} aria-hidden="true" />
              deskclub
            </span>
            <span className="pill room-pill">#{room}</span>
            <span className="pill count-pill">
              {activeAgents}/{agents.length} working
            </span>
          </div>

          <div className="hud-cluster">
            {snapshot?.demoEnabled && (
              <div className="demo-group" role="group" aria-label="Demo crew actions">
                <button type="button" className="btn-chip btn-err" onClick={() => void triggerDemo('error')}>
                  Trigger Error
                </button>
                <button type="button" className="btn-chip" onClick={() => void triggerDemo('burst')}>
                  Edit Burst
                </button>
                <button type="button" className="btn-chip" onClick={() => void triggerDemo('coffee')}>
                  Coffee Break
                </button>
                <button type="button" className="btn-chip" onClick={() => void triggerDemo('spawn')}>
                  + Agent
                </button>
                <button type="button" className="btn-chip" onClick={() => void triggerDemo('reset')}>
                  Reset
                </button>
              </div>
            )}

            <button
              type="button"
              className="btn-chip"
              onClick={() => setPaused((p) => !p)}
              title={paused ? 'Resume studio animations' : 'Pause studio animations'}
            >
              {paused ? 'Play' : 'Pause'}
            </button>

            <button
              type="button"
              className="btn-chip"
              onClick={() => setShowFeed((f) => !f)}
              title="Toggle live activity feed"
            >
              {showFeed ? 'Hide Feed' : 'Feed'}
            </button>

            <button
              type="button"
              className="btn-chip"
              onClick={() => setZenMode(true)}
              title="Hide controls for clean screen recording (press H)"
            >
              Record View
            </button>

            <button
              type="button"
              className="btn-primary"
              onClick={() => joinDialogRef.current?.showModal()}
            >
              Team Join
            </button>

            <a
              className="btn-chip link-btn"
              href="https://github.com/ieuforu/deskclub"
              target="_blank"
              rel="noreferrer"
            >
              GitHub ↗
            </a>
          </div>
        </header>
      ) : (
        <button
          type="button"
          className="zen-restore"
          onClick={() => setZenMode(false)}
          title="Show controls (H)"
        >
          Show HUD (H)
        </button>
      )}

      {!zenMode && agents.length === 0 && snapshot && (
        <section className="empty-banner" aria-label="No active local agents detected">
          <p className="empty-title">Quiet studio — watching ~/.claude &amp; ~/.codex</p>
          <p className="empty-sub">
            Start a Claude Code or Codex session to see an agent sit down, or run{' '}
            <code>deskclub --demo</code> for a 5-agent preview.
          </p>
        </section>
      )}

      {!zenMode && showFeed && (snapshot?.feed?.length ?? 0) > 0 && (
        <aside className="hud-feed" aria-label="Sanitized activity feed">
          <div className="feed-header">Studio Log</div>
          <ul className="feed-list">
            {snapshot!.feed.slice(0, 4).map((entry) => (
              <li key={entry.id} className="feed-item">
                <span className={`provider-dot provider-${entry.provider}`} aria-hidden="true" />
                <span className="feed-owner">{entry.owner}</span>
                <span className="feed-text">{entry.summary}</span>
              </li>
            ))}
          </ul>
        </aside>
      )}

      {!zenMode && selectedAgent && (
        <aside className="hud-inspector" aria-label="Selected agent details">
          <div className="inspector-head">
            <div className="inspector-title-row">
              <span className={`provider-dot provider-${selectedAgent.provider}`} aria-hidden="true" />
              <strong>{selectedAgent.owner}</strong>
              <span className="inspector-repo">/{selectedAgent.name}</span>
            </div>
            <button
              type="button"
              className="btn-close-sm"
              aria-label="Close agent details"
              onClick={() => setSelectedId(null)}
            >
              ×
            </button>
          </div>

          <div className="inspector-badge-row">
            <span
              className="state-pill"
              style={{
                backgroundColor: STATE_COLORS[selectedAgent.state].badgeBg,
                color: STATE_COLORS[selectedAgent.state].badgeFg,
              }}
            >
              {selectedAgent.statusText}
            </span>
            <span className="meta-pill">{selectedAgent.provider}</span>
          </div>

          <dl className="inspector-metrics">
            <div>
              <dt>Tool</dt>
              <dd>{selectedAgent.toolKind || '—'}</dd>
            </div>
            <div>
              <dt>Intensity</dt>
              <dd>{'●'.repeat(selectedAgent.intensity) + '○'.repeat(3 - selectedAgent.intensity)}</dd>
            </div>
            <div>
              <dt>Tokens</dt>
              <dd>{selectedAgent.recentTokens.toLocaleString()}</dd>
            </div>
            <div>
              <dt>Uptime</dt>
              <dd>{formatDuration(selectedAgent.startedAt, snapshot?.serverTime ?? Date.now())}</dd>
            </div>
          </dl>
        </aside>
      )}

      <dialog
        ref={joinDialogRef}
        id="team-join-dialog"
        aria-labelledby="join-dialog-title"
        {...({ closedby: 'any' } as Record<string, string>)}
      >
        <div className="dialog-card">
          <div className="dialog-head">
            <h1 id="join-dialog-title">Bring your team&apos;s agents to #{room}</h1>
            <form method="dialog">
              <button type="submit" className="btn-close-sm" aria-label="Close dialog" autoFocus>
                ×
              </button>
            </form>
          </div>

          <p className="dialog-copy">
            Run this in any teammate&apos;s terminal to stream their Claude Code &amp; Codex status
            into this pixel room:
          </p>

          <div className="cmd-box">
            <code>{joinCommand}</code>
            <button type="button" className="btn-chip" onClick={() => void handleCopyCommand()}>
              {copiedCmd ? 'Copied!' : 'Copy'}
            </button>
          </div>

          <p className="dialog-privacy">
            <strong>Privacy guarantee:</strong> only coarse activity states (editing, running,
            waiting, error, idle) and optional repo names leave your machine. Code, file paths, and
            prompts never leave local disk.
          </p>

          <form method="dialog" className="dialog-footer">
            <button type="submit" className="btn-primary">
              Done
            </button>
          </form>
        </div>
      </dialog>
    </main>
  );
}
