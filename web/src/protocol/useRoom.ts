import { useCallback, useEffect, useRef, useState } from 'react';
import type { ConnectionStatus, RoomSnapshot } from './types';

function wsUrlForRoom(room: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}/api/v1/rooms/${encodeURIComponent(room)}/ws`;
}

export function useRoom(room: string): {
  snapshot: RoomSnapshot | null;
  status: ConnectionStatus;
  triggerDemo: (action: 'error' | 'burst' | 'coffee' | 'spawn' | 'reset') => Promise<void>;
} {
  const [snapshot, setSnapshot] = useState<RoomSnapshot | null>(null);
  const [status, setStatus] = useState<ConnectionStatus>('connecting');
  const revisionRef = useRef(-1);

  useEffect(() => {
    let cancelled = false;
    let ws: WebSocket | null = null;
    let retryTimer: number | null = null;
    let attempt = 0;
    revisionRef.current = -1;

    const connect = () => {
      if (cancelled) return;
      setStatus(attempt === 0 ? 'connecting' : 'reconnecting');

      const socket = new WebSocket(wsUrlForRoom(room));
      ws = socket;

      socket.onopen = () => {
        if (cancelled) return;
        attempt = 0;
        revisionRef.current = -1;
        setStatus('live');
      };

      socket.onmessage = (event) => {
        if (cancelled) return;
        try {
          const next = JSON.parse(event.data as string) as RoomSnapshot;
          if (next.revision >= revisionRef.current || next.revision === 0) {
            revisionRef.current = next.revision;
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
    fetch(`/api/v1/rooms/${encodeURIComponent(room)}`)
      .then((res) => (res.ok ? res.json() : null))
      .then((data: RoomSnapshot | null) => {
        if (!cancelled && data && data.revision >= revisionRef.current) {
          revisionRef.current = data.revision;
          setSnapshot(data);
        }
      })
      .catch(() => {});

    connect();

    return () => {
      cancelled = true;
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
