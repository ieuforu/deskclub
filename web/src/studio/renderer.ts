import type { ActivityState, AgentSnapshot } from '../protocol/types';
import { assignDeskSlots, COFFEE_SPOTS, DESK_SLOTS, VIRTUAL_HEIGHT, VIRTUAL_WIDTH } from './layout';
import { PALETTE, providerColors, STATE_COLORS } from './palette';
import { ParticlePool } from './particles';
import { type AgentPose, createStudioAssets, type StudioAssets } from './sprites';

interface AgentVisual {
  snapshot: AgentSnapshot;
  deskIndex: number;
  x: number;
  y: number;
  targetX: number;
  targetY: number;
  walking: boolean;
  sparkTimer: number;
  smokeTimer: number;
}

export interface StudioRendererCallbacks {
  onSelectAgent?: (agentId: string | null) => void;
  onHoverAgent?: (agentId: string | null) => void;
}

const STARS = [
  { x: 102, y: 20, phase: 0.4 },
  { x: 116, y: 27, phase: 1.7 },
  { x: 132, y: 17, phase: 2.9 },
  { x: 148, y: 24, phase: 4.1 },
  { x: 164, y: 19, phase: 5.2 },
  { x: 181, y: 29, phase: 0.9 },
  { x: 196, y: 21, phase: 3.4 },
  { x: 256, y: 18, phase: 1.2 },
  { x: 274, y: 26, phase: 2.6 },
  { x: 292, y: 16, phase: 4.5 },
  { x: 309, y: 24, phase: 0.1 },
  { x: 325, y: 19, phase: 3.8 },
];

export class StudioRenderer {
  private canvas: HTMLCanvasElement;
  private ctx: CanvasRenderingContext2D;
  private bufCanvas: HTMLCanvasElement;
  private bufCtx: CanvasRenderingContext2D;
  private assets: StudioAssets;
  private particles = new ParticlePool();

  private visuals = new Map<string, AgentVisual>();
  private roomName = 'studio';
  private activeCount = 0;
  private selectedId: string | null = null;
  private hoveredId: string | null = null;

  private paused = false;
  private reducedMotion = false;
  private motionQuery: MediaQueryList | null = null;
  private onMotionChange: ((ev: MediaQueryListEvent) => void) | null = null;
  private simTime = 0;
  private lastRafMs = 0;
  private rafId: number | null = null;
  private ambientTimer = 0;
  private callbacks: StudioRendererCallbacks;

  private scale = 1;
  private offsetX = 0;
  private offsetY = 0;
  private dpr = 1;

  constructor(canvas: HTMLCanvasElement, callbacks: StudioRendererCallbacks = {}) {
    this.canvas = canvas;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('Could not initialize 2D context');
    this.ctx = ctx;

    this.bufCanvas = document.createElement('canvas');
    this.bufCanvas.width = VIRTUAL_WIDTH;
    this.bufCanvas.height = VIRTUAL_HEIGHT;
    const bufCtx = this.bufCanvas.getContext('2d');
    if (!bufCtx) throw new Error('Could not initialize offscreen buffer');
    bufCtx.imageSmoothingEnabled = false;
    this.bufCtx = bufCtx;

    this.assets = createStudioAssets();
    this.callbacks = callbacks;

    if (typeof window !== 'undefined' && window.matchMedia) {
      const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
      this.reducedMotion = mq.matches;
      const listener = (ev: MediaQueryListEvent) => {
        this.reducedMotion = ev.matches;
      };
      mq.addEventListener?.('change', listener);
      this.motionQuery = mq;
      this.onMotionChange = listener;
    }

    this.resize();
  }

  start() {
    if (this.rafId !== null) return;
    this.lastRafMs = performance.now();
    const loop = (now: number) => {
      const rawDt = Math.min(0.05, Math.max(0.001, (now - this.lastRafMs) / 1000));
      this.lastRafMs = now;
      if (!this.paused) {
        const effectiveDt = this.reducedMotion ? rawDt * 0.25 : rawDt;
        this.update(effectiveDt);
      }
      this.render();
      this.rafId = requestAnimationFrame(loop);
    };
    this.rafId = requestAnimationFrame(loop);
  }

  destroy() {
    if (this.rafId !== null) {
      cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
    if (this.motionQuery && this.onMotionChange) {
      this.motionQuery.removeEventListener?.('change', this.onMotionChange);
      this.motionQuery = null;
      this.onMotionChange = null;
    }
    this.particles.clear();
  }

  setPaused(paused: boolean) {
    this.paused = paused;
  }

  setSelectedId(id: string | null) {
    this.selectedId = id;
  }

  setRoomData(roomName: string, agents: AgentSnapshot[]) {
    this.roomName = roomName || 'studio';
    const slots = assignDeskSlots(agents);
    const nextIds = new Set<string>();
    let active = 0;

    for (const agent of agents) {
      const slotIndex = slots.get(agent.id);
      if (slotIndex === undefined || nextIds.has(agent.id)) continue;
      nextIds.add(agent.id);
      if (agent.state !== 'idle') active += 1;

      const desk = DESK_SLOTS[slotIndex];
      const coffee = COFFEE_SPOTS[slotIndex % COFFEE_SPOTS.length];
      const targetX = agent.state === 'idle' ? coffee.x : desk.seatX;
      const targetY = agent.state === 'idle' ? coffee.y : desk.seatY;

      const existing = this.visuals.get(agent.id);
      if (existing) {
        existing.snapshot = agent;
        existing.deskIndex = slotIndex;
        existing.targetX = targetX;
        existing.targetY = targetY;
      } else {
        this.visuals.set(agent.id, {
          snapshot: agent,
          deskIndex: slotIndex,
          x: targetX,
          y: targetY,
          targetX,
          targetY,
          walking: false,
          sparkTimer: 0,
          smokeTimer: 0,
        });
      }
    }

    for (const id of this.visuals.keys()) {
      if (!nextIds.has(id)) {
        this.visuals.delete(id);
      }
    }
    if (this.hoveredId !== null && !nextIds.has(this.hoveredId)) {
      this.hoveredId = null;
      this.canvas.style.cursor = 'default';
      this.callbacks.onHoverAgent?.(null);
    }
    this.activeCount = active;
  }

  resize() {
    const rect = this.canvas.getBoundingClientRect();
    const width = Math.max(320, rect.width || window.innerWidth);
    const height = Math.max(240, rect.height || window.innerHeight);
    this.dpr = Math.min(window.devicePixelRatio || 1, 3);

    this.canvas.width = Math.round(width * this.dpr);
    this.canvas.height = Math.round(height * this.dpr);

    const scaleX = width / VIRTUAL_WIDTH;
    const scaleY = height / VIRTUAL_HEIGHT;
    const rawScale = Math.min(scaleX, scaleY);
    // Prefer crisp integer scaling when viewport is comfortably larger than virtual resolution.
    this.scale = rawScale >= 2 ? Math.floor(rawScale * 2) / 2 : rawScale;
    this.offsetX = Math.floor((width - VIRTUAL_WIDTH * this.scale) / 2);
    this.offsetY = Math.floor((height - VIRTUAL_HEIGHT * this.scale) / 2);
  }

  handlePointerMove(clientX: number, clientY: number) {
    const hit = this.hitTest(clientX, clientY);
    if (hit !== this.hoveredId) {
      this.hoveredId = hit;
      this.canvas.style.cursor = hit ? 'pointer' : 'default';
      this.callbacks.onHoverAgent?.(hit);
    }
  }

  handleClick(clientX: number, clientY: number) {
    const hit = this.hitTest(clientX, clientY);
    this.selectedId = hit;
    this.callbacks.onSelectAgent?.(hit);
  }

  private hitTest(clientX: number, clientY: number): string | null {
    const rect = this.canvas.getBoundingClientRect();
    const vx = (clientX - rect.left - this.offsetX) / this.scale;
    const vy = (clientY - rect.top - this.offsetY) / this.scale;
    if (vx < 0 || vx > VIRTUAL_WIDTH || vy < 0 || vy > VIRTUAL_HEIGHT) return null;

    // Check agents first (front-to-back by Y).
    const sorted = Array.from(this.visuals.values()).sort((a, b) => b.y - a.y);
    for (const v of sorted) {
      if (vx >= v.x - 12 && vx <= v.x + 12 && vy >= v.y - 24 && vy <= v.y + 8) {
        return v.snapshot.id;
      }
      const desk = DESK_SLOTS[v.deskIndex];
      if (vx >= desk.x && vx <= desk.x + 48 && vy >= desk.y - 8 && vy <= desk.y + 38) {
        return v.snapshot.id;
      }
    }
    return null;
  }

  private update(dt: number) {
    this.simTime += dt;
    this.ambientTimer += dt;

    if (!this.reducedMotion && this.ambientTimer >= 0.45) {
      this.ambientTimer = 0;
      // Espresso bar steam wisps
      this.particles.spawn({
        x: 433 + Math.random() * 6,
        y: 96,
        vx: (Math.random() - 0.5) * 4,
        vy: -10 - Math.random() * 6,
        life: 0,
        maxLife: 1.4,
        size: 2,
        color: '#e8cfa6',
        kind: 'steam',
      });
      // Moonlight dust mote
      if (Math.random() < 0.55) {
        this.particles.spawn({
          x: 110 + Math.random() * 210,
          y: 44 + Math.random() * 46,
          vx: 3 + Math.random() * 4,
          vy: 2 + Math.random() * 3,
          life: 0,
          maxLife: 2.2,
          size: 1,
          color: '#fae5a5',
          kind: 'dust',
        });
      }
    }

    const walkSpeed = 52;
    for (const v of this.visuals.values()) {
      const dx = v.targetX - v.x;
      const dy = v.targetY - v.y;
      const dist = Math.hypot(dx, dy);
      if (dist > 1.2 && !this.reducedMotion) {
        const step = Math.min(dist, walkSpeed * dt);
        v.x += (dx / dist) * step;
        v.y += (dy / dist) * step;
        v.walking = true;
      } else {
        v.x = v.targetX;
        v.y = v.targetY;
        v.walking = false;
      }

      if (this.reducedMotion) continue;

      const desk = DESK_SLOTS[v.deskIndex];
      // Error smoke puffs above monitor
      if (v.snapshot.state === 'error') {
        v.smokeTimer += dt;
        if (v.smokeTimer >= 0.28) {
          v.smokeTimer = 0;
          this.particles.spawn({
            x: desk.x + 21 + (Math.random() - 0.5) * 6,
            y: desk.y - 12,
            vx: (Math.random() - 0.5) * 6,
            vy: -14 - Math.random() * 8,
            life: 0,
            maxLife: 1.2,
            size: Math.random() < 0.4 ? 3 : 2,
            color: Math.random() < 0.35 ? '#f87171' : '#9ca3af',
            kind: 'smoke',
          });
        }
      }

      // High-intensity editing / running sparks
      if (!v.walking && v.snapshot.intensity >= 2 && (v.snapshot.state === 'editing' || v.snapshot.state === 'running')) {
        v.sparkTimer += dt;
        if (v.sparkTimer >= 0.42) {
          v.sparkTimer = 0;
          this.particles.spawn({
            x: desk.x + 18 + Math.random() * 14,
            y: desk.y - 4,
            vx: (Math.random() - 0.5) * 14,
            vy: -12 - Math.random() * 10,
            life: 0,
            maxLife: 0.75,
            size: 1,
            color: v.snapshot.state === 'running' ? '#6ee7b7' : '#fbbf24',
            kind: 'spark',
          });
        }
      }
    }

    this.particles.update(dt);
  }

  private render() {
    const b = this.bufCtx;
    b.imageSmoothingEnabled = false;

    this.drawRoomEnvironment(b);
    this.drawDesksAndAgents(b);
    this.particles.draw(b);

    // Blit virtual pixel canvas onto high-DPI display canvas.
    const c = this.ctx;
    c.save();
    c.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    c.fillStyle = PALETTE.backdrop;
    c.fillRect(0, 0, this.canvas.width / this.dpr, this.canvas.height / this.dpr);
    c.imageSmoothingEnabled = false;
    c.drawImage(
      this.bufCanvas,
      0,
      0,
      VIRTUAL_WIDTH,
      VIRTUAL_HEIGHT,
      this.offsetX,
      this.offsetY,
      VIRTUAL_WIDTH * this.scale,
      VIRTUAL_HEIGHT * this.scale,
    );

    // Draw crisp high-DPI text overlays (whiteboard, desk nameplates, status badges).
    this.drawCrispOverlays(c);
    c.restore();
  }

  private drawRoomEnvironment(b: CanvasRenderingContext2D) {
    // Back wall
    b.fillStyle = PALETTE.wallTop;
    b.fillRect(0, 0, VIRTUAL_WIDTH, 76);
    b.fillStyle = PALETTE.wallMid;
    b.fillRect(0, 44, VIRTUAL_WIDTH, 32);

    // Wainscoting panels
    b.fillStyle = PALETTE.wallPanel;
    b.fillRect(0, 56, VIRTUAL_WIDTH, 20);
    b.fillStyle = PALETTE.wallTrim;
    b.fillRect(0, 55, VIRTUAL_WIDTH, 2);
    for (let x = 8; x < VIRTUAL_WIDTH; x += 36) {
      b.fillStyle = PALETTE.wallMid;
      b.fillRect(x, 60, 28, 12);
    }
    b.fillStyle = PALETTE.baseboard;
    b.fillRect(0, 74, VIRTUAL_WIDTH, 3);

    // Oak plank floorboards
    b.fillStyle = PALETTE.floorA;
    b.fillRect(0, 77, VIRTUAL_WIDTH, VIRTUAL_HEIGHT - 77);
    for (let y = 77; y < VIRTUAL_HEIGHT; y += 10) {
      if (((y - 77) / 10) % 2 === 1) {
        b.fillStyle = PALETTE.floorB;
        b.fillRect(0, y, VIRTUAL_WIDTH, 10);
      }
      b.fillStyle = PALETTE.floorSeam;
      b.fillRect(0, y, VIRTUAL_WIDTH, 1);
      const stagger = (((y - 77) / 10) % 2) * 24;
      for (let x = stagger; x < VIRTUAL_WIDTH; x += 48) {
        b.fillRect(x, y, 1, 10);
      }
    }

    // Woven warm studio rug under desk zone
    b.fillStyle = PALETTE.rugOuter;
    b.fillRect(24, 96, 378, 152);
    b.fillStyle = PALETTE.rugMid;
    b.fillRect(28, 100, 370, 144);
    b.fillStyle = PALETTE.rugInner;
    b.fillRect(31, 103, 364, 138);
    b.fillStyle = PALETTE.floorA;
    b.fillRect(33, 105, 360, 134);

    // Coffee corner floor mat
    b.fillStyle = '#4c3830';
    b.fillRect(410, 92, 58, 166);
    b.fillStyle = '#5e453b';
    b.fillRect(413, 95, 52, 160);

    // Night window (left-center)
    this.drawWindow(b, 94, 12, 114, 38);
    this.drawWindow(b, 246, 12, 92, 38);

    // Studio whiteboard on right wall
    this.drawWhiteboard(b, 352, 16, 62, 30);

    // Furniture props
    b.drawImage(this.assets.bookshelf, 18, 52);
    b.drawImage(this.assets.plant, 54, 62);
    b.drawImage(this.assets.coffeeBar, 426, 97);
    b.drawImage(this.assets.plant, 454, 64);

    // Sleeping studio cat on the rug aisle
    const catFrame = this.reducedMotion ? 0 : Math.floor(this.simTime * 1.4) % 2;
    b.drawImage(this.assets.catFrames[catFrame], 204, 158);
  }

  private drawWindow(b: CanvasRenderingContext2D, x: number, y: number, w: number, h: number) {
    b.fillStyle = PALETTE.windowFrame;
    b.fillRect(x - 2, y - 2, w + 4, h + 5);

    b.fillStyle = PALETTE.skyTop;
    b.fillRect(x, y, w, h / 2);
    b.fillStyle = PALETTE.skyBottom;
    b.fillRect(x, y + h / 2, w, h / 2);

    // Twinkling stars inside bounds
    for (const s of STARS) {
      if (s.x < x + 3 || s.x > x + w - 4 || s.y < y + 3 || s.y > y + h - 6) continue;
      const blink = this.reducedMotion ? 1 : Math.sin(this.simTime * 2.2 + s.phase);
      b.fillStyle = blink > 0.3 ? PALETTE.starBright : PALETTE.starDim;
      b.fillRect(s.x, s.y, 1, 1);
    }

    // Crescent moon in first window
    if (w > 100) {
      b.fillStyle = PALETTE.moon;
      b.fillRect(x + 14, y + 7, 7, 7);
      b.fillStyle = PALETTE.skyTop;
      b.fillRect(x + 16, y + 6, 5, 5);
    }

    // Slow drifting pixel cloud
    const drift = this.reducedMotion ? 0 : Math.floor((this.simTime * 3) % (w - 22));
    b.fillStyle = PALETTE.cloud;
    b.fillRect(x + 4 + drift, y + h - 12, 16, 4);
    b.fillRect(x + 7 + drift, y + h - 15, 10, 3);

    // Window panes & warm sill
    b.fillStyle = PALETTE.windowFrame;
    b.fillRect(x + Math.floor(w / 2), y, 2, h);
    b.fillStyle = PALETTE.windowSill;
    b.fillRect(x - 3, y + h, w + 6, 3);

    // Soft moonlight cast onto floor
    b.fillStyle = 'rgba(130, 155, 220, 0.06)';
    b.fillRect(x + 4, 77, w - 8, 22);
  }

  private drawWhiteboard(b: CanvasRenderingContext2D, x: number, y: number, w: number, h: number) {
    b.fillStyle = PALETTE.woodMid;
    b.fillRect(x - 1, y - 1, w + 2, h + 2);
    b.fillStyle = '#e8dfd1';
    b.fillRect(x, y, w, h);

    b.fillStyle = this.activeCount > 0 ? '#16a34a' : '#85776b';
    b.fillRect(x + 5, y + 14, 4, 4);

    // Tiny scribbles
    b.fillStyle = '#d97757';
    b.fillRect(x + 5, y + 22, 16, 1);
    b.fillStyle = '#4aa89a';
    b.fillRect(x + 25, y + 22, 12, 1);
    b.fillStyle = '#947e6d';
    b.fillRect(x + 5, y + 25, 28, 1);
  }

  private drawDesksAndAgents(b: CanvasRenderingContext2D) {
    const byDesk = new Map<number, AgentVisual>();
    for (const v of this.visuals.values()) {
      byDesk.set(v.deskIndex, v);
    }

    // Draw each desk slot: chair behind, desk + monitor + lamp, plus warm glow if occupied & active.
    for (const desk of DESK_SLOTS) {
      const occupant = byDesk.get(desk.index);
      const isOccupied = occupant !== undefined;
      const state: ActivityState = occupant ? occupant.snapshot.state : 'idle';
      const isActiveAtDesk = occupant && !occupant.walking && state !== 'idle';

      // Chair positioned behind desk
      b.drawImage(this.assets.chair, desk.x + 19, desk.y + 18);

      // Desk frame
      b.drawImage(this.assets.deskBase, desk.x, desk.y);

      // Monitor
      const monFrame = this.reducedMotion || !isActiveAtDesk ? 0 : Math.floor(this.simTime * 3) % 2;
      const monState: ActivityState = isOccupied ? state : 'idle';
      b.drawImage(this.assets.getMonitorSprite(monState, monFrame), desk.x + 15, desk.y - 9);

      // Keyboard
      b.fillStyle = '#2c2628';
      b.fillRect(desk.x + 18, desk.y + 4, 12, 3);
      b.fillStyle = '#4f4648';
      b.fillRect(desk.x + 19, desk.y + 5, 10, 1);

      // Mini desk lamp on left edge
      b.fillStyle = PALETTE.lampBase;
      b.fillRect(desk.x + 5, desk.y + 1, 4, 3);
      b.fillRect(desk.x + 6, desk.y - 3, 2, 4);
      b.fillStyle = isOccupied && state !== 'idle' ? '#fbbf24' : PALETTE.lampShade;
      b.fillRect(desk.x + 4, desk.y - 5, 6, 3);

      // Warm ambient pool on desk when active
      if (isActiveAtDesk) {
        b.fillStyle = STATE_COLORS[state].glow;
        b.fillRect(desk.x + 2, desk.y - 8, 44, 22);
      }

      // Highlight ring on hover / selection
      if (occupant && (occupant.snapshot.id === this.selectedId || occupant.snapshot.id === this.hoveredId)) {
        b.strokeStyle = occupant.snapshot.id === this.selectedId ? '#fbbf24' : '#f5ebd6';
        b.lineWidth = 1;
        b.strokeRect(desk.x - 1.5, desk.y - 10.5, 51, 42);
      }
    }

    // Draw agents sorted top-to-bottom for proper overlap.
    const sortedAgents = Array.from(this.visuals.values()).sort((a, b) => a.y - b.y);
    for (const v of sortedAgents) {
      this.drawAgent(b, v);
    }
  }

  private drawAgent(b: CanvasRenderingContext2D, v: AgentVisual) {
    const pose = this.poseFor(v);
    const sprite = this.assets.getAgentSprite(v.snapshot.id, v.snapshot.provider, pose);

    const drawX = Math.round(v.x - sprite.width / 2);
    const drawY = Math.round(v.y - sprite.height);

    // Subtle ground shadow
    b.fillStyle = 'rgba(15, 10, 8, 0.45)';
    b.fillRect(drawX + 3, Math.round(v.y) - 1, sprite.width - 6, 2);

    b.drawImage(sprite, drawX, drawY);
  }

  private toScreenX(vx: number): number {
    return this.offsetX + vx * this.scale;
  }

  private toScreenY(vy: number): number {
    return this.offsetY + vy * this.scale;
  }

  private drawCrispOverlays(c: CanvasRenderingContext2D) {
    // Whiteboard crisp labels (352, 16)
    const wbX = this.toScreenX(352);
    const wbY = this.toScreenY(16);
    c.textBaseline = 'alphabetic';
    c.fillStyle = '#332822';
    c.font = `700 ${Math.max(10, Math.round(5.5 * this.scale))}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    c.fillText(`#${this.roomName.slice(0, 10)}`, wbX + 4 * this.scale, wbY + 10 * this.scale);

    c.fillStyle = '#5c4b40';
    c.font = `600 ${Math.max(9, Math.round(4.6 * this.scale))}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    c.fillText(`${this.activeCount} live`, wbX + 12 * this.scale, wbY + 18 * this.scale);

    // Agent status bubbles & crisp nameplates (rendered at native DPR resolution!)
    const sorted = Array.from(this.visuals.values()).sort((a, b) => a.y - b.y);
    for (const v of sorted) {
      this.drawCrispAgentTags(c, v);
    }
  }

  private drawCrispAgentTags(c: CanvasRenderingContext2D, v: AgentVisual) {
    const labelFontSize = Math.max(10, Math.round(5 * this.scale));
    const badgeFontSize = Math.max(9, Math.round(4.6 * this.scale));

    // Nameplate neatly below the agent's feet
    const owner = v.snapshot.owner || v.snapshot.name;
    const short = owner.length > 10 ? owner.slice(0, 9) + '…' : owner;
    const pColor = providerColors(v.snapshot.provider).primary;

    c.font = `700 ${labelFontSize}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    const textW = Math.ceil(c.measureText(short).width);
    const dotSize = Math.max(5, Math.round(2.4 * this.scale));
    const padX = Math.max(6, Math.round(2.5 * this.scale));
    const pillW = textW + dotSize + padX * 2.5;
    const pillH = Math.max(14, Math.round(6.6 * this.scale));
    const px = Math.round(this.toScreenX(v.x) - pillW / 2);
    const py = Math.round(this.toScreenY(v.y + 1.5));

    c.fillStyle = 'rgba(20, 15, 12, 0.9)';
    c.beginPath();
    c.roundRect(px, py, pillW, pillH, 4);
    c.fill();

    c.fillStyle = pColor;
    c.fillRect(px + padX, Math.round(py + (pillH - dotSize) / 2), dotSize, dotSize);

    c.fillStyle = PALETTE.cream;
    c.textBaseline = 'middle';
    c.fillText(short, px + padX + dotSize + Math.round(padX * 0.6), py + pillH / 2 + 0.5);

    // Status bubble cleanly above the agent's head
    const theme = STATE_COLORS[v.snapshot.state];
    const badgeText = v.walking ? 'Walk' : theme.label;
    c.font = `700 ${badgeFontSize}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    const bTextW = Math.ceil(c.measureText(badgeText).width);
    const bPadX = Math.max(6, Math.round(2.6 * this.scale));
    const bW = bTextW + bPadX * 2;
    const bH = Math.max(13, Math.round(6 * this.scale));
    const bob = !this.reducedMotion && v.snapshot.state === 'waiting' ? Math.round(Math.sin(this.simTime * 4) * this.scale) : 0;
    const bx = Math.round(this.toScreenX(v.x) - bW / 2);
    const by = Math.round(this.toScreenY(v.y - 19) - bH + bob);

    c.fillStyle = theme.badgeBg;
    c.beginPath();
    c.roundRect(bx, by, bW, bH, 4);
    c.fill();

    c.strokeStyle = theme.badgeFg;
    c.lineWidth = 1;
    c.stroke();

    c.fillStyle = theme.badgeFg;
    c.fillText(badgeText, bx + bPadX, by + bH / 2 + 0.5);
  }

  private poseFor(v: AgentVisual): AgentPose {
    if (v.walking) {
      return Math.floor(this.simTime * 7) % 2 === 0 ? 'walk0' : 'walk1';
    }
    const speed = 2.5 + v.snapshot.intensity * 1.6;
    const step = this.reducedMotion ? 0 : Math.floor(this.simTime * speed) % 2;

    switch (v.snapshot.state) {
      case 'editing':
      case 'running':
        return step === 0 ? 'type0' : 'type1';
      case 'reading':
        return 'read';
      case 'thinking':
        return 'think';
      case 'waiting':
        return step === 0 ? 'wait0' : 'wait1';
      case 'error':
        return 'error';
      case 'idle':
      default:
        return 'coffee';
    }
  }
}
