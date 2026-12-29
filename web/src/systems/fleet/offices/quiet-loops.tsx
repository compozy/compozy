/** At most three small things that move in an office. Reduced motion stops them. */
import { floorArt, type FloorItem } from "./art";
import { cornerOf, type Placed } from "./wall-plan";

interface Loop {
  className: string;
  /** World pixels from the top left corner of the picture. */
  x: number;
  y: number;
}

const LOOPS: Partial<Record<FloorItem, Loop>> = {
  "f-kitchen": { className: "of-steam", x: 104, y: 4 },
  "f-servers": { className: "of-lights", x: 60, y: 76 },
  "f-tank": { className: "of-bubbles", x: 46, y: 46 },
  "k-meeting": { className: "of-steam", x: 65, y: 36 },
  "k-bar": { className: "of-steam", x: 92, y: 4 },
  "k-cushions": { className: "of-steam", x: 58, y: 8 },
};
const MOST = 3;

export function QuietLoops({ things }: { things: readonly Placed[] }) {
  return things
    .flatMap(thing => {
      const loop = LOOPS[thing.name];
      return loop ? [{ thing, loop }] : [];
    })
    .slice(0, MOST)
    .map(({ thing, loop }) => {
      const { x, y } = cornerOf(thing);
      const across = thing.turned ? floorArt(thing.name).width - loop.x : loop.x;
      return (
        <span
          aria-hidden="true"
          className={loop.className}
          key={`${thing.name}:${thing.u}:${thing.v}`}
          style={{ left: x + across, top: y + loop.y }}
        />
      );
    });
}
