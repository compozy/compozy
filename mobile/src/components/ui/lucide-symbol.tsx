import Bot from "lucide-react-native/icons/bot";
import Sparkles from "lucide-react-native/icons/sparkles";
import type { ComponentType } from "react";
import Svg, { Circle, Ellipse, Line, Path, Polyline, Rect } from "react-native-svg";

type IconNode = readonly [tag: string, attributes: Readonly<Record<string, string>>];

const SHAPES: Readonly<Record<string, ComponentType<object>>> = {
  path: Path,
  rect: Rect,
  circle: Circle,
  line: Line,
  ellipse: Ellipse,
  polyline: Polyline,
};

const STROKE_WIDTH = 1.75;

/**
 * The whole Lucide catalog as data, the same names that the daemon accepts for an agent icon. It
 * loads on the first agent that saved an icon, so nobody pays for it before that.
 */
function iconNodes(name: string): readonly IconNode[] | undefined {
  const catalog = require("lucide-static/icon-nodes.json") as Record<string, IconNode[]>;
  return Object.hasOwn(catalog, name) ? catalog[name] : undefined;
}

export interface LucideSymbolProps {
  /** A Lucide icon name, such as `compass`. */
  name: string;
  size: number;
  color: string;
}

/** Draws an icon that is known only by name at run time. App chrome imports its icons instead. */
export function LucideSymbol({ name, size, color }: LucideSymbolProps) {
  const drawn = { size, color, strokeWidth: STROKE_WIDTH };
  // The default General agent wears this one, so it skips the catalog.
  if (name === "sparkles") return <Sparkles {...drawn} />;
  const nodes = iconNodes(name);
  if (!nodes) return <Bot {...drawn} />;
  return (
    <Svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke={color}
      strokeWidth={STROKE_WIDTH}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {nodes.map(([tag, attributes]) => {
        const Shape = SHAPES[tag];
        return Shape ? <Shape key={JSON.stringify(attributes)} {...attributes} /> : null;
      })}
    </Svg>
  );
}
