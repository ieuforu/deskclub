import { useCallback, useEffect, useState } from 'react';
import type { ConnectionStatus, RoomSnapshot } from './types';

const ROOM_SLUG_PATTERN = /^[a-z0-9][a-z0-9_-]{0,31}$/;

export function normalizeRoom(raw: string | null | undefined): string {
  const trimmed = raw?.trim().toLowerCase() ?? '';
  if (!trimmed || !ROOM_SLUG_PATTERN.test(trimmed)) {
    return 'studio';
  }
  return trimmed;
}

export interface RevisionGate {
  onSocketOpen: () => void;
  acceptSocketSnapshot: (next: RoomSnapshot) => boolean;
  acceptHttpSeed: (seed: RoomSnapshot) => boolean;
}

export function createRevisionGate(): RevisionGate {
  let currentRevision = -1;
  let hasLiveSocketFrame = false;

  return {
    onSocketOpen() {
      currentRevision = -1;
    },
    acceptSocketSnapshot(next: RoomSnapshot) {
      hasLiveSocketFrame = true;
      if (next.revision >= currentRevision || next.revision === 0) {
        currentRevision = next.revision;
        return true;
      }
      return false;
    },
    acceptHttpSeed(seed: RoomSnapshot) {
      if (hasLiveSocketFrame) {
        return false;
      }
      if (seed.revision >= currentRevision) {
        currentRevision = seed.revision;
        return true;
      }
      return false;
    },
  };
}

function wsUrlForRoom(room: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}/api/v1/rooms/${encodeURIComponent(room)}/ws`;
}

export function useRoom(rawRoom: string): {
  snapshot: RoomSnapshot | null;
  status: ConnectionStatus;
  triggerDemo: (action: 'error' | 'burst' | 'coffee' | 'spawn' | 'reset') => Promise<void>;
} {
  const room = normalizeRoom(rawRoom);
  const [snapshot, setSnapshot] = useState<RoomSnapshot | null>(null);
  const [status, setStatus] = useState<ConnectionStatus>('connecting');

  useEffect(() => {
    let cancelled = false;
    let ws: WebSocket | null = null;
    let retryTimer: number | null = null;
    let attempt = 0;
    const gate = createRevisionGate();
    const seedAbort = new AbortController();

    const connect = () => {
      if (cancelled) return;
      setStatus(attempt === 0 ? 'connecting' : 'reconnecting');

      const socket = new WebSocket(wsUrlForRoom(room));
      ws = socket;

      socket.onopen = () => {
        if (cancelled) return;
        attempt = 0;
        gate.onSocketOpen();
        setStatus('live');
      };

      socket.onmessage = (event) => {
        if (cancelled) return;
        seedAbort.abort();
        try {
          const next = JSON.parse(event.data as string) as RoomSnapshot;
          if (gate.acceptSocketSnapshot(next)) {
            setSnapshot(next);
          }
        } catch {
          // Ignore malformed frames
        }
      };

      socket.onerror = () => {
        socket.close();
      };

      socket.onclose = () => {
        if (cancelled) return;
        setStatus('reconnecting');
        attempt += 1;
        const delay = Math.min(8000, 600 * Math.pow(1.5, Math.min(attempt, 6)));
        retryTimer = window.setTimeout(connect, delay);
      };
    };

    // Seed immediately over HTTP while WebSocket handshakes.
    fetch(`/api/v1/rooms/${encodeURIComponent(room)}`, { signal: seedAbort.signal })
      .then((res) => (res.ok ? res.json() : null))
      .then((data: RoomSnapshot | null) => {
        if (!cancelled && data && gate.acceptHttpSeed(data)) {
          setSnapshot(data);
        }
      })
      .catch(() => {});

    connect();

    return () => {
      cancelled = true;
      seedAbort.abort();
      if (retryTimer !== null) window.clearTimeout(retryTimer);
      if (ws) ws.close();
    };
  }, [room]);

  const triggerDemo = useCallback(
    async (action: 'error' | 'burst' | 'coffee' | 'spawn' | 'reset') => {
      try {
        await fetch(`/api/v1/rooms/${encodeURIComponent(room)}/demo`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ action }),
        });
      } catch {
        // Ignore network transient errors during demo trigger
      }
    },
    [room],
  );

  return { snapshot, status, triggerDemo };
}
