/** The land of one island, and the sea under all islands. */
import type { GroundProps } from "../contract";
import { islandOf } from "./island";
import { IslandArt } from "./land";

export function IslandGround({ plan, computer, detail }: GroundProps) {
  return (
    <svg aria-hidden="true" className="absolute overflow-visible" height="1" width="1">
      <IslandArt
        far={detail === "far"}
        island={islandOf(plan, computer)}
        quiet={computer.link !== "online"}
      />
    </svg>
  );
}

export function Sea() {
  return <div className="is-sea" />;
}
