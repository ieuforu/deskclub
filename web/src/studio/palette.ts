import type { ActivityState, Provider } from '../protocol/types';

export const PALETTE = {
  backdrop: '#181310',
  wallTop: '#261d18',
  wallMid: '#2f241e',
  wallPanel: '#3b2c24',
  wallTrim: '#4c382c',
  baseboard: '#221813',

  floorA: '#5c3d28',
  floorB: '#66442d',
  floorSeam: '#472d1c',

  rugOuter: '#6e3b30',
  rugMid: '#b5744a',
  rugInner: '#dfbe95',

  windowFrame: '#3f2d22',
  windowSill: '#6f4c35',
  skyTop: '#13172b',
  skyBottom: '#1e2542',
  starDim: '#9aa8d6',
  starBright: '#f6e7b8',
  moon: '#fae5a5',
  cloud: '#283154',

  woodDark: '#4a3020',
  woodMid: '#724b32',
  woodLight: '#946646',
  woodHighlight: '#b3825e',

  chairDark: '#2f292b',
  chairMid: '#463d40',

  lampBase: '#6b5344',
  lampShade: '#d9934c',
  lampGlow: 'rgba(251, 191, 92, 0.16)',

  skinLight: '#f3c6a5',
  skinWarm: '#dfb08c',
  skinDeep: '#a6714e',

  claudePrimary: '#d97757',
  claudeShade: '#b3553a',
  claudeAccent: '#f5b895',

  codexPrimary: '#4aa89a',
  codexShade: '#317c72',
  codexAccent: '#99e2d2',

  ink: '#1a1412',
  cream: '#f5ebd6',
  mutedCream: '#b8a994',
} as const;

export const STATE_COLORS: Record<ActivityState, { screen: string; glow: string; badgeBg: string; badgeFg: string; label: string }> = {
  editing: {
    screen: '#f59e0b',
    glow: 'rgba(245, 158, 11, 0.24)',
    badgeBg: '#3b2412',
    badgeFg: '#fbbf24',
    label: 'Edit',
  },
  reading: {
    screen: '#38bdf8',
    glow: 'rgba(56, 189, 248, 0.20)',
    badgeBg: '#122b3b',
    badgeFg: '#7dd3fc',
    label: 'Read',
  },
  running: {
    screen: '#34d399',
    glow: 'rgba(52, 211, 153, 0.22)',
    badgeBg: '#113025',
    badgeFg: '#6ee7b7',
    label: 'Run',
  },
  thinking: {
    screen: '#a78bfa',
    glow: 'rgba(167, 139, 250, 0.20)',
    badgeBg: '#261e3d',
    badgeFg: '#c4b5fd',
    label: 'Think',
  },
  waiting: {
    screen: '#fbbf24',
    glow: 'rgba(251, 191, 36, 0.22)',
    badgeBg: '#3a2d10',
    badgeFg: '#fde68a',
    label: 'Wait',
  },
  error: {
    screen: '#f87171',
    glow: 'rgba(248, 113, 113, 0.30)',
    badgeBg: '#421619',
    badgeFg: '#fca5a5',
    label: 'Err!',
  },
  idle: {
    screen: '#463a33',
    glow: 'rgba(0, 0, 0, 0)',
    badgeBg: '#2b221e',
    badgeFg: '#e8cfa6',
    label: 'Coffee',
  },
};

export function providerColors(provider: Provider) {
  if (provider === 'codex') {
    return {
      primary: PALETTE.codexPrimary,
      shade: PALETTE.codexShade,
      accent: PALETTE.codexAccent,
    };
  }
  return {
    primary: PALETTE.claudePrimary,
    shade: PALETTE.claudeShade,
    accent: PALETTE.claudeAccent,
  };
}

export function hashAgentId(id: string): number {
  let h = 2166136261;
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}
