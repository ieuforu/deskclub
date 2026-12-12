import { describe, expect, it } from 'vitest';
import type { AgentSnapshot } from '../protocol/types';
import { assignDeskSlots, DESK_SLOTS } from './layout';

function makeAgent(id: string): AgentSnapshot {
  return {
    id,
    owner: 'alice',
    provider: 'claude',
    name: id,
    state: 'editing',
    toolKind: 'Edit',
    statusText: 'Editing files',
    intensity: 2,
    recentTokens: 1000,
    startedAt: 1000,
    updatedAt: 2000,
  };
}

describe('assignDeskSlots', () => {
  it('assigns unique valid slots up to capacity', () => {
    const agents = Array.from({ length: 12 }, (_, i) => makeAgent(`agent-${i}`));
    const slots = assignDeskSlots(agents);
    expect(slots.size).toBe(DESK_SLOTS.length);
    expect(new Set(slots.values()).size).toBe(DESK_SLOTS.length);
  });

  it('produces identical mapping regardless of input slice order', () => {
    const a = [makeAgent('alpha'), makeAgent('beta'), makeAgent('gamma')];
    const b = [makeAgent('gamma'), makeAgent('alpha'), makeAgent('beta')];
    expect(Array.from(assignDeskSlots(a).entries())).toEqual(Array.from(assignDeskSlots(b).entries()));
  });

  it('does not leak desk slots when duplicate agent ids appear in input', () => {
    const uniqueTen = Array.from({ length: DESK_SLOTS.length }, (_, i) => makeAgent(`agent-${i}`));
    const withEarlyDuplicate = [makeAgent('agent-0'), ...uniqueTen];
    const slots = assignDeskSlots(withEarlyDuplicate);
    expect(slots.size).toBe(DESK_SLOTS.length);
    expect(new Set(slots.values()).size).toBe(DESK_SLOTS.length);
  });
});

