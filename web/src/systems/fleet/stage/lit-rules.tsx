/** CSS rules that light one family or the lines of one place. No character renders for a hover. */
import type { Detail } from "../contract";
import type { Scene } from "./scene";

const OWN_LINES = [".fv-link", ".fv-link-label"];

/** Far away a place under the pointer shows its own lines and no other line. */
function OwnLinesRule({ computerId }: { computerId: string }) {
  const id = JSON.stringify(computerId);
  const all = ".fv-stage[data-fv-detail=far] ";
  const strange = OWN_LINES.map(
    name => `${all}${name}:not([data-from=${id}]):not([data-to=${id}])`
  );
  const lit = OWN_LINES.flatMap(name => [
    `${all}${name}[data-from=${id}]`,
    `${all}${name}[data-to=${id}]`,
  ]);
  return <style>{`${strange.join(",")}{opacity:0}${lit.join(",")}{opacity:.95}`}</style>;
}

/** One rule dims every other family. No character renders again for a hover. */
interface LitRuleProps {
  rootId: string;
  places: readonly string[];
  /** Another rule already decides which lines between places show. */
  keepLinks: boolean;
}

function LitRule({ rootId, places, keepLinks }: LitRuleProps) {
  const links = keepLinks ? ":not(.fv-link):not(.fv-link-label)" : "";
  const own = `[data-root=${JSON.stringify(rootId)}]`;
  const to = `[data-root-to=${JSON.stringify(rootId)}]`;
  return (
    <style>
      {`.fv-stage [data-root]:not(${own}):not(${to}):not(.fv-mark):not(.fv-bubble):not(.fv-seat)${links}{opacity:var(--fv-dim)}` +
        `.fv-stage .fv-seat:not(${own}){opacity:var(--fv-seat-dim)}` +
        `.fv-stage .fv-ground${places.map(id => `:not([data-computer=${JSON.stringify(id)}])`).join("")}{filter:var(--fv-ground-shade)}` +
        `.fv-stage .fv-family${own}{--fv-line-width:3.4px;--fv-line-ink:1}`}
    </style>
  );
}

export interface LitRulesProps {
  scene: Scene;
  detail: Detail;
  /** The family that stays lit. */
  rootId: string | null;
  /** The computer under the pointer. */
  hoveredComputerId: string | null;
}

export function LitRules({ scene, detail, rootId, hoveredComputerId }: LitRulesProps) {
  const ownLines = detail === "far" ? hoveredComputerId : null;
  const seats = rootId
    ? scene.places.flatMap(place => place.seats.filter(seat => seat.rootId === rootId))
    : [];
  return (
    <>
      {rootId && seats.length > 1 ? (
        <LitRule
          keepLinks={ownLines !== null}
          places={[...new Set(seats.map(seat => seat.computerId))]}
          rootId={rootId}
        />
      ) : null}
      {ownLines ? <OwnLinesRule computerId={ownLines} /> : null}
    </>
  );
}
