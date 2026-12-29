/** One line from a leader to each of its children. All lines of a family are one path. */
import { cn } from "@compozy/ui";

import type { Detail } from "../contract";
import { curvePath } from "../layout/curve";
import { type Scene, type ScenePlace } from "./scene";
import { familyCurve, arrowPath } from "./family-curve";

interface FamilyPath {
  rootId: string;
  lines: string;
  arrows: string;
}

function pathsOf(place: ScenePlace, scene: Scene): FamilyPath[] {
  const families = new Map<string, FamilyPath>();
  for (const child of place.seats) {
    const leader = child.seat.parentSeatId ? scene.byId.get(child.seat.parentSeatId) : null;
    if (!leader || leader.computerId !== child.computerId) continue;
    const curve = familyCurve(leader, child);
    const { rootId } = child;
    const path = families.get(rootId) ?? { rootId, lines: "", arrows: "" };
    path.lines += curvePath(curve);
    path.arrows += arrowPath(curve);
    families.set(rootId, path);
  }
  return [...families.values()];
}

export interface FamilyLinesProps {
  place: ScenePlace;
  scene: Scene;
  detail: Detail;
}

export function FamilyLines({ place, scene, detail }: FamilyLinesProps) {
  const paths = pathsOf(place, scene);
  if (paths.length === 0) return null;
  const { x, y, width, height } = place.bounds;
  return (
    <svg
      aria-hidden="true"
      className={cn("fv-lines", detail === "far" && "fv-lines-far")}
      height={height}
      style={{ left: x, top: y }}
      viewBox={`${x} ${y} ${width} ${height}`}
      width={width}
    >
      {paths.map(path => (
        <g className="fv-family" data-root={path.rootId} key={path.rootId}>
          <path className="fv-line-edge" d={path.lines} />
          <path className="fv-line" d={path.lines} />
          {detail === "far" ? null : <path className="fv-arrow" d={path.arrows} />}
        </g>
      ))}
    </svg>
  );
}
