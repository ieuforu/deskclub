export type Provider = 'claude' | 'codex';

export type ActivityState =
  | 'thinking'
  | 'reading'
  | 'editing'
  | 'running'
  | 'waiting'
  | 'error'
  | 'idle';

export interface AgentSnapshot {
  id: string;
  owner: string;
  provider: Provider;
  name: string;
  state: ActivityState;
  toolKind: string;
  statusText: string;
  intensity: number;
  recentTokens: number;
  startedAt: number;
  updatedAt: number;
  isDemo?: boolean;
}

export interface EventLogEntry {
  id: string;
  timestamp: number;
  owner: string;
  agentName: string;
  provider: Provider;
  state: ActivityState;
  summary: string;
}

export interface RoomSnapshot {
  room: string;
  mode: string;
  revision: number;
  serverTime: number;
  demoEnabled: boolean;
  agents: AgentSnapshot[];
  feed: EventLogEntry[];
}

export type ConnectionStatus = 'connecting' | 'live' | 'reconnecting';
