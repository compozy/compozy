import type { Species } from "../contract";
import type { CharacterPose } from "./poses";

const FILES = import.meta.glob<string>("./art/{robot,monster,worker,visitor}-*.webp", {
  eager: true,
  import: "default",
  query: "?url",
});

export function spriteUrl(species: Species, pose: CharacterPose): string {
  const url = FILES[`./art/${species}-${pose}.webp`];
  if (!url) throw new Error(`No sprite for ${species} ${pose}`);
  return url;
}
