/** The taskbar slot has 16 points. Twice that size stays sharp on a dense display. */
const SIZE = 32;
const CENTER = SIZE / 2;

/** `--color-attn` with a dark ink. Blue, green, red, as a Windows bitmap stores them. */
const FILL = [0x4c, 0xb1, 0xf5] as const;
const INK = [0x13, 0x13, 0x13] as const;

/** One stroke for each character. Each pair is a corner, `xy`, on a grid of 3 columns and 5 rows. */
const STROKES: Readonly<Record<string, string>> = {
  "1": "011014",
  "2": "002022020424",
  "3": "00202202222404",
  "4": "0002222024",
  "5": "200002222404",
  "6": "200004242202",
  "7": "002014",
  "8": "02002024040222",
  "9": "220200202404",
  "+": "0222121113",
};

interface Line {
  readonly x: number;
  readonly y: number;
  readonly dx: number;
  readonly dy: number;
}

function lines(text: string, step: number): Line[] {
  // Each character has a width of 2 steps, with 1.5 steps between two of them.
  const left = CENTER - ((text.length * 3.5 - 1.5) * step) / 2;
  return Array.from(text).flatMap((character, index) => {
    const corners = Array.from(STROKES[character]?.match(/\d\d/gu) ?? [], corner => ({
      x: left + (index * 3.5 + Number(corner[0])) * step,
      y: CENTER + (Number(corner[1]) - 2) * step,
    }));
    return corners.slice(1).map((end, at) => {
      const { x, y } = corners[at] ?? end;
      return { x, y, dx: end.x - x, dy: end.y - y };
    });
  });
}

function distance(x: number, y: number, line: Line): number {
  const along = ((x - line.x) * line.dx + (y - line.y) * line.dy) / (line.dx ** 2 + line.dy ** 2);
  const at = Math.min(1, Math.max(0, along));
  return Math.hypot(x - line.x - at * line.dx, y - line.y - at * line.dy);
}

/** How much of a pixel is inside a shape whose edge is `inside` pixels away. */
function coverage(inside: number): number {
  return Math.min(1, Math.max(0, inside + 0.5));
}

interface OverlayBitmap {
  /** Blue, green, red and alpha for each pixel, with the alpha multiplied in. */
  readonly pixels: Buffer;
  readonly width: number;
  readonly height: number;
}

/** Draws the count on a disc for the Windows taskbar. The slot has no space for more than "9+". */
export function attentionOverlay(count: number): OverlayBitmap {
  const wide = count > 9;
  const strokes = wide ? lines("9+", 3.4) : lines(String(count), 4.2);
  const radius = wide ? 1.35 : 1.8;
  const pixels = Buffer.alloc(SIZE * SIZE * 4);
  for (let index = 0; index < SIZE * SIZE; index += 1) {
    const x = (index % SIZE) + 0.5;
    const y = Math.floor(index / SIZE) + 0.5;
    const disc = coverage(CENTER - 0.5 - Math.hypot(x - CENTER, y - CENTER));
    const ink = coverage(radius - Math.min(...strokes.map(line => distance(x, y, line))));
    for (const channel of [0, 1, 2] as const) {
      const color = FILL[channel] * (1 - ink) + INK[channel] * ink;
      pixels[index * 4 + channel] = Math.round(color * disc);
    }
    pixels[index * 4 + 3] = Math.round(255 * disc);
  }
  return { pixels, width: SIZE, height: SIZE };
}
