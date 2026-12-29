/**
 * Far away: one mark for all the always-on agents of a place that rest. A press shows the place, as
 * the name of the place does for the keyboard.
 */
import type { ScenePlace } from "./scene";

export function RestBadge({ place }: { place: ScenePlace }) {
  const { rest, plan } = place;
  if (!rest) return null;
  return (
    <div
      aria-hidden="true"
      className="fv-rest"
      data-computer={plan.computerId}
      data-rest={plan.computerId}
      style={{ left: rest.at.x, top: rest.at.y }}
    >
      {rest.count}
    </div>
  );
}
