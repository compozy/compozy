import { PROFILE_IDENTITY_SWATCHES } from "@/systems/profiles";

/** The colors that a look without a color can get. It reads them on use, not on import. */
export function agentAvatarColors(): string[] {
  return PROFILE_IDENTITY_SWATCHES.map(swatch => swatch.value);
}
