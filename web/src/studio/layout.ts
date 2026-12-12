import type { AgentSnapshot } from '../protocol/types';
import { hashAgentId } from './palette';

export const VIRTUAL_WIDTH = 480;
export const VIRTUAL_HEIGHT = 288;

export interface DeskSlot {
  index: number;
  x: number; // top-left of desk sprite (48x30)
  y: number;
  seatX: number; // center X for seated agent
  seatY: number; // feet Y for seated agent
}

export interface CoffeeSpot {
  x: number;
  y: number;
}

// 10 cozy desks arranged in 2 rows with walking aisles and breathing room.
export const DESK_SLOTS: DeskSlot[] = [
  // Top row (y = 104)
  { index: 0, x: 34, y: 104, seatX: 58, seatY: 136 },
  { index: 1, x: 112, y: 104, seatX: 136, seatY: 136 },
  { index: 2, x: 190, y: 104, seatX: 214, seatY: 136 },
  { index: 3, x: 268, y: 104, seatX: 292, seatY: 136 },
  { index: 4, x: 346, y: 104, seatX: 370, seatY: 136 },
  // Bottom row (y = 186)
  { index: 5, x: 34, y: 186, seatX: 58, seatY: 218 },
  { index: 6, x: 112, y: 186, seatX: 136, seatY: 218 },
  { index: 7, x: 190, y: 186, seatX: 214, seatY: 218 },
  { index: 8, x: 268, y: 186, seatX: 292, seatY: 218 },
  { index: 9, x: 346, y: 186, seatX: 370, seatY: 218 },
];

// Lounge spots near the coffee bar on the right side of the studio.
export const COFFEE_SPOTS: CoffeeSpot[] = [
  { x: 428, y: 136 },
  { x: 448, y: 146 },
  { x: 424, y: 162 },
  { x: 448, y: 174 },
  { x: 430, y: 190 },
  { x: 450, y: 202 },
  { x: 424, y: 218 },
  { x: 448, y: 228 },
  { x: 428, y: 242 },
  { x: 450, y: 248 },
];

// Deterministic desk assignment that preserves stable slots as agents come and go.
export function assignDeskSlots(agents: AgentSnapshot[]): Map<string, number> {
  const result = new Map<string, number>();
  const used = new Set<number>();

  // Deduplicate by id first, then cap to capacity and sort deterministically so collisions always resolve identically.
  const unique: AgentSnapshot[] = [];
  const seenIds = new Set<string>();
  for (const agent of agents) {
    if (seenIds.has(agent.id)) continue;
    seenIds.add(agent.id);
    unique.push(agent);
    if (unique.length >= DESK_SLOTS.length) break;
  }
  const ordered = unique.sort((a, b) => a.id.localeCompare(b.id));

  for (const agent of ordered) {
    const start = hashAgentId(agent.id) % DESK_SLOTS.length;
    let chosen = start;
    for (let offset = 0; offset < DESK_SLOTS.length; offset++) {
      const candidate = (start + offset) % DESK_SLOTS.length;
      if (!used.has(candidate)) {
        chosen = candidate;
        break;
      }
    }
    used.add(chosen);
    result.set(agent.id, chosen);
  }

  return result;
}
