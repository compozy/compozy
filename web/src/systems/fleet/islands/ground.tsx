/** The land of one island, and the sea under all islands. */
import type { GroundProps } from "../contract";
import { IslandArt } from "./land";

export function IslandGround(props: GroundProps) {
  return (
    <svg aria-hidden="true" className="absolute overflow-visible" height="1" width="1">
      <IslandArt {...props} />
    </svg>
  );
}

export function Sea() {
  return <div className="is-sea" />;
}
