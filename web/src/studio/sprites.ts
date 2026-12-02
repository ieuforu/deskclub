import type { ActivityState, Provider } from '../protocol/types';
import { hashAgentId, PALETTE, providerColors, STATE_COLORS } from './palette';

type PixelPalette = Record<string, string>;

function makeOffscreen(width: number, height: number): [HTMLCanvasElement, CanvasRenderingContext2D] {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d')!;
  ctx.imageSmoothingEnabled = false;
  return [canvas, ctx];
}

function renderMatrix(rows: string[], colors: PixelPalette): HTMLCanvasElement {
  const height = rows.length;
  const width = rows[0]?.length ?? 1;
  const [canvas, ctx] = makeOffscreen(width, height);
  for (let y = 0; y < height; y++) {
    const row = rows[y];
    for (let x = 0; x < row.length; x++) {
      const ch = row[x];
      if (ch === '.' || ch === ' ') continue;
      const color = colors[ch];
      if (!color) continue;
      ctx.fillStyle = color;
      ctx.fillRect(x, y, 1, 1);
    }
  }
  return canvas;
}

const HAIR_COLORS = ['#2a1f1d', '#5c3824', '#c78844', '#d8cfc0'] as const;
const SKIN_COLORS = [PALETTE.skinLight, PALETTE.skinWarm, PALETTE.skinDeep] as const;

export type AgentPose =
  | 'type0'
  | 'type1'
  | 'read'
  | 'think'
  | 'wait0'
  | 'wait1'
  | 'error'
  | 'walk0'
  | 'walk1'
  | 'coffee';

// 14x18 pixel character templates ('.' transparent)
// Legend: O=outline, H=hair, S=skin, E=eyes, C=hoodie primary, D=hoodie shade, A=accent, P=pants, B=shoes, M=mug/book, G=glasses/headphones
const HEAD_VARIANTS: string[][] = [
  // 0: tidy bob
  [
    '....HHHHHH....',
    '...HHHHHHHH...',
    '..HHHHHHHHHH..',
    '..HHSSSSSSHH..',
    '..HHSESSESHH..',
    '..HHSSSSSSHH..',
    '...HSSSSSSH...',
  ],
  // 1: headphones
  [
    '...GHHHHHHG...',
    '..GGHHHHHHGG..',
    '..GHHHHHHHHG..',
    '..GHSSSSSSHG..',
    '..GHSESSESHG..',
    '...HSSSSSSH...',
    '....SSSSSS....',
  ],
  // 2: spiky / messy bangs
  [
    '...H.HHHH.H...',
    '..HHHHHHHHHH..',
    '..HH.HHHH.HH..',
    '..HHSSSSSSHH..',
    '...HSESSESH...',
    '...HSSSSSSH...',
    '....SSSSSS....',
  ],
  // 3: beanie + glasses
  [
    '....CCCCCC....',
    '...CCCCCCCC...',
    '..AAAAAAAAAA..',
    '..HHSSSSSSHH..',
    '..HHGESSGEHH..',
    '...HSSSSSSH...',
    '....SSSSSS....',
  ],
];

const BODY_POSES: Record<AgentPose, string[]> = {
  type0: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '..CCCDDDDDCC..',
    '..SSCCCCCCSS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  type1: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '.SSCCDDDDDCSS.',
    '...CCCCCCCC...',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  read: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '..CCMMMMMMCC..',
    '..SSMMMMMMSS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  think: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '..CCCDDDDDSS..',
    '..SSCCCCCCSS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  wait0: [
    '.SSCCCCCCCC...',
    '.SSCCCAACCC...',
    '..CCCDDDDDCC..',
    '...CCCCCCCCS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  wait1: [
    '..SSCCCCCCC...',
    '..SSCCCAACC...',
    '...CCDDDDDCC..',
    '...CCCCCCCCS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  error: [
    '.SSCCCCCCCCSS.',
    '.SSCCCAACCCSS.',
    '..CCCDDDDDCC..',
    '...CCCCCCCC...',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
  walk0: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '..SSCDDDDCSS..',
    '...CCCCCCCC...',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '..PPP....PPP..',
    '..BB......BB..',
  ],
  walk1: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '...SCDDDDCS...',
    '...CCCCCCCC...',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '....PP..PP....',
    '....BB..BB....',
  ],
  coffee: [
    '...CCCCCCCC...',
    '..CCCAACCCCC..',
    '..CCCDDDDMMS..',
    '..SSCCCCCMMS..',
    '...DDDDDDDD...',
    '...PPPPPPPP...',
    '...PPP..PPP...',
    '...BB....BB...',
  ],
};

export interface StudioAssets {
  bookshelf: HTMLCanvasElement;
  coffeeBar: HTMLCanvasElement;
  plant: HTMLCanvasElement;
  chair: HTMLCanvasElement;
  catFrames: [HTMLCanvasElement, HTMLCanvasElement];
  deskBase: HTMLCanvasElement;
  getAgentSprite: (id: string, provider: Provider, pose: AgentPose) => HTMLCanvasElement;
  getMonitorSprite: (state: ActivityState, frame: number) => HTMLCanvasElement;
}

export function createStudioAssets(): StudioAssets {
  const spriteCache = new Map<string, HTMLCanvasElement>();
  const monitorCache = new Map<string, HTMLCanvasElement>();

  const bookshelf = renderMatrix(
    [
      'WWWWWWWWWWWWWWWWWWWWWWWWWW',
      'WLLLLLLLLLLLLLLLLLLLLLLLLW',
      'WLBBBRRYYGG..CCBBBRRYYGGLW',
      'WLBBBRRYYGG..CCBBBRRYYGGLW',
      'WLLLLLLLLLLLLLLLLLLLLLLLLW',
      'WLGGCC..YYBBBRR..GGRRYYCCW',
      'WLGGCC..YYBBBRR..GGRRYYCCW',
      'WLLLLLLLLLLLLLLLLLLLLLLLLW',
      'WL..RRYYCCGG..BBBRRYY..GGW',
      'WL..RRYYCCGG..BBBRRYY..GGW',
      'WLLLLLLLLLLLLLLLLLLLLLLLLW',
      'WWWWWWWWWWWWWWWWWWWWWWWWWW',
    ],
    {
      W: PALETTE.woodDark,
      L: PALETTE.woodMid,
      B: '#5b8fb9',
      R: '#d96b52',
      Y: '#e8b954',
      G: '#67a97b',
      C: '#c9a679',
    },
  );

  const coffeeBar = renderMatrix(
    [
      '........MMMMMMMMMM........',
      '.......MMKKKKKKKKMM.......',
      '.......MMKGGKKWWKMM.......',
      '.......MMKKKKKKKKMM.......',
      '.......MM..CCCC..MM.......',
      '.......MM..CCCC..MM.......',
      '..CC...MMMMMMMMMMMM..BB...',
      '.WWWWWWWWWWWWWWWWWWWWWWWW.',
      '.LLLLLLLLLLLLLLLLLLLLLLLL.',
      '.LLDDDDDDDDDDDDDDDDDDDDLL.',
      '.LLDDDDDDDDDDDDDDDDDDDDLL.',
      '.LLDDDDDDDDDDDDDDDDDDDDLL.',
      '.DDDDDDDDDDDDDDDDDDDDDDDD.',
    ],
    {
      M: '#4e484a',
      K: '#262224',
      G: '#34d399',
      W: '#f5ebd6',
      C: '#e8cfa6',
      B: '#d97757',
      L: PALETTE.woodLight,
      D: PALETTE.woodDark,
    },
  );

  const plant = renderMatrix(
    [
      '....GG....GG....',
      '..GGGG..GGGG....',
      '.GGGLLGGGGLLGG..',
      '..GGGGGGGGGGG...',
      '...GGGLLGGGG....',
      '.....GGGGGG.....',
      '....TTTTTTTT....',
      '...TTBBBBBBTT...',
      '...TTBBBBBBTT...',
      '....TTBBBBTT....',
      '.....TTTTTT.....',
    ],
    {
      G: '#3d7c54',
      L: '#5aa670',
      T: '#b35c3e',
      B: '#8c422a',
    },
  );

  const chair = renderMatrix(
    [
      '..MMMMMM..',
      '.MDDDDDDM.',
      '.MDDDDDDM.',
      '..MMMMMM..',
      '...DDDD...',
      '..DDDDDD..',
    ],
    {
      M: PALETTE.chairMid,
      D: PALETTE.chairDark,
    },
  );

  const cat0 = renderMatrix(
    [
      '..OO......OO..',
      '.OOOO....OOOO.',
      '.OOCCCCCCCCOO.',
      '..CCCCCCCCCC..',
      '.CCCCCCCCCCCO.',
      '.CCCCCCCCCCOO.',
      '..CCCCCCCCCC..',
    ],
    {
      O: '#c97b42',
      C: '#e59d62',
    },
  );

  const cat1 = renderMatrix(
    [
      '..OO......OO..',
      '.OOOO....OOOO.',
      '.OOCCCCCCCCOO.',
      '..CCCCCCCCCC..',
      '.CCCCCCCCCCOO.',
      '.CCCCCCCCCC.OO',
      '..CCCCCCCCCC..',
    ],
    {
      O: '#c97b42',
      C: '#e59d62',
    },
  );

  const deskBase = renderMatrix(
    [
      'LLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLL',
      'HHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHHH',
      'MMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMM',
      'MMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMMM',
      'DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD',
      'DDD..........................................DDD',
      'DDD..........................................DDD',
      'DDD..........................................DDD',
      'DDD..........................................DDD',
      'DDD..........................................DDD',
    ],
    {
      L: PALETTE.woodHighlight,
      H: PALETTE.woodLight,
      M: PALETTE.woodMid,
      D: PALETTE.woodDark,
    },
  );

  const getAgentSprite = (id: string, provider: Provider, pose: AgentPose): HTMLCanvasElement => {
    const h = hashAgentId(id);
    const variant = h % HEAD_VARIANTS.length;
    const hair = HAIR_COLORS[(h >> 3) % HAIR_COLORS.length];
    const skin = SKIN_COLORS[(h >> 6) % SKIN_COLORS.length];
    const key = `${provider}:${variant}:${hair}:${skin}:${pose}`;
    const cached = spriteCache.get(key);
    if (cached) return cached;

    const pColors = providerColors(provider);
    const rows = [...HEAD_VARIANTS[variant], ...BODY_POSES[pose]];
    const sprite = renderMatrix(rows, {
      H: hair,
      S: skin,
      E: PALETTE.ink,
      C: pColors.primary,
      D: pColors.shade,
      A: pColors.accent,
      P: '#2c3140',
      B: '#1c1817',
      G: '#d8b46e',
      M: pose === 'coffee' ? '#f5ebd6' : '#8ecae6',
    });
    spriteCache.set(key, sprite);
    return sprite;
  };

  const getMonitorSprite = (state: ActivityState, frame: number): HTMLCanvasElement => {
    const f = frame % 2;
    const key = `${state}:${f}`;
    const cached = monitorCache.get(key);
    if (cached) return cached;

    const sc = STATE_COLORS[state].screen;
    const dim = state === 'idle' ? '#362d28' : '#231e24';
    const hi = '#f5ebd6';

    // 18x13 monitor sprite
    const rows =
      state === 'idle'
        ? [
            '.KKKKKKKKKKKKKKKK.',
            'KDDDDDDDDDDDDDDDDK',
            'KDDDDDDDDDDDDDDDDK',
            'KDDDDDDDDDDDDDDDDK',
            'KDDDDDDSSSSDDDDDDK',
            'KDDDDDDDDDDDDDDDDK',
            'KDDDDDDDDDDDDDDDDK',
            'KDDDDDDDDDDDDDDDDK',
            '.KKKKKKKKKKKKKKKK.',
            '.......KKKK.......',
            '......KKKKKK......',
          ]
        : f === 0
          ? [
              '.KKKKKKKKKKKKKKKK.',
              'KDDDDDDDDDDDDDDDDK',
              'KDSSSSSHHSSSSSDDDK',
              'KDSSSSSSSSSSDDDDDK',
              'KDSSSHHSSSSSSSDDDK',
              'KDSSSSSSSHHSDDDDDK',
              'KDSSSSSSSSSSDDDDDK',
              'KDDDDDDDDDDDDDDDDK',
              '.KKKKKKKKKKKKKKKK.',
              '.......KKKK.......',
              '......KKKKKK......',
            ]
          : [
              '.KKKKKKKKKKKKKKKK.',
              'KDDDDDDDDDDDDDDDDK',
              'KDSSSSSSSSSDDDDDDK',
              'KDSSSHHSSSSSSSSDDK',
              'KDSSSSSSSHHSSSDDDK',
              'KDSSSHHSSSSSSSDDDK',
              'KDSSSSSSSSSHHSDDDK',
              'KDDDDDDDDDDDDDDDDK',
              '.KKKKKKKKKKKKKKKK.',
              '.......KKKK.......',
              '......KKKKKK......',
            ];

    const sprite = renderMatrix(rows, {
      K: '#262124',
      D: dim,
      S: sc,
      H: hi,
    });
    monitorCache.set(key, sprite);
    return sprite;
  };

  return {
    bookshelf,
    coffeeBar,
    plant,
    chair,
    catFrames: [cat0, cat1],
    deskBase,
    getAgentSprite,
    getMonitorSprite,
  };
}
