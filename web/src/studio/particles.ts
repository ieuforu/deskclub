export type ParticleKind = 'steam' | 'smoke' | 'spark' | 'dust';

export interface Particle {
  x: number;
  y: number;
  vx: number;
  vy: number;
  life: number;
  maxLife: number;
  size: number;
  color: string;
  kind: ParticleKind;
}

export class ParticlePool {
  private items: Particle[] = [];

  spawn(p: Particle) {
    if (this.items.length >= 160) {
      this.items.shift();
    }
    this.items.push(p);
  }

  update(dt: number) {
    for (let i = this.items.length - 1; i >= 0; i--) {
      const p = this.items[i];
      p.life += dt;
      if (p.life >= p.maxLife) {
        this.items.splice(i, 1);
        continue;
      }
      p.x += p.vx * dt;
      p.y += p.vy * dt;
      if (p.kind === 'smoke') {
        p.vx += Math.sin(p.life * 6) * 2 * dt;
      }
    }
  }

  draw(ctx: CanvasRenderingContext2D) {
    for (const p of this.items) {
      const t = p.life / p.maxLife;
      const alpha = p.kind === 'dust' ? Math.sin(t * Math.PI) * 0.45 : (1 - t) * 0.85;
      if (alpha <= 0.02) continue;
      ctx.globalAlpha = alpha;
      ctx.fillStyle = p.color;
      ctx.fillRect(Math.round(p.x), Math.round(p.y), p.size, p.size);
    }
    ctx.globalAlpha = 1;
  }

  clear() {
    this.items = [];
  }
}
