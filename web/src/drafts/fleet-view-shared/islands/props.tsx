/** The cut art on an island, and its few quiet movements. */
import { SPRITES, spriteUrl, type SpriteName } from "./art";
import type { Point } from "./geometry";
import type { Prop } from "./room";

/** Pixels from the foot of the windmill to the middle of its sails. */
const HUB = 100;
/** Pixels from the middle of a campfire to its smoke. */
const FLAME = 30;

interface SpriteProps {
  name: SpriteName;
  at: Point;
  winter: boolean;
  size?: number;
}

function Sprite({ name, at, winter, size = 1 }: SpriteProps) {
  const { foot, ...full } = SPRITES[name];
  const [width, height, shade] = [full.width * size, full.height * size, full.shade * size];
  return (
    <>
      {shade > 0 ? (
        <ellipse className="is-shade" cx={at.x + 4} cy={at.y} rx={shade} ry={shade * 0.42} />
      ) : null}
      <image
        height={height}
        href={spriteUrl(name, winter)}
        width={width}
        x={at.x - width * foot.x}
        y={at.y - height * foot.y}
      />
    </>
  );
}

export function PropArt({ prop, winter, still }: { prop: Prop; winter: boolean; still: boolean }) {
  const { sprite, at, loop, size } = prop;
  const art = <Sprite at={at} name={sprite} size={size} winter={winter} />;
  if (loop === "bob") return <g className={still ? undefined : "is-bob"}>{art}</g>;
  if (loop === "sails") {
    return (
      <>
        {art}
        <g className={still ? undefined : "is-turn"}>
          <Sprite at={{ x: at.x, y: at.y - HUB }} name="sails" winter={winter} />
        </g>
      </>
    );
  }
  if (loop === "smoke") {
    return (
      <>
        {art}
        {still ? null : (
          <path
            className="is-smoke is-rise"
            d={`M${at.x} ${at.y - FLAME}c-6-6 6-10 0-17s6-10 1-17`}
          />
        )}
      </>
    );
  }
  return art;
}
