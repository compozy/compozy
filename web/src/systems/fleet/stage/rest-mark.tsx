/** Far away: one mark for all the always-on agents of a place that rest. A press shows the place. */
import type { ScenePlace } from "./scene";

export function RestMarkButton({ place }: { place: ScenePlace }) {
  const { rest, plan } = place;
  if (!rest) return null;
  return (
    <button
      aria-hidden="true"
      className="fv-rest"
      data-computer={plan.computerId}
      data-rest={plan.computerId}
      style={{ left: rest.at.x, top: rest.at.y }}
      tabIndex={-1}
      type="button"
    >
      {rest.count}
    </button>
  );
}
