import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { sourceCatalogKey } from "./session-labels-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { SessionPayload } from "../types";

/**
 * Resolves the authorized label catalogs participating in a Kanban label-column view:
 * - Together mode includes every eligible (`ok` or `offline`) profile across all computers.
 * - A concrete local profile lens (`{ profile }`) restricts local strictly to that profile
 *   without synthesizing a missing local profile.
 * - Remote bands, peer-scoped views, and local `All profiles` include every authorized profile
 *   on that computer so distinct remote profiles (e.g. `work`) and sibling local profiles are
 *   never silently dropped (`_spec.md` §Combined reads).
 */
export function resolveBoardLabelActiveSources(options: {
  sources: readonly SessionLabelSourceCatalog[];
  computerId: ComputerId;
  lens: ProfileScopeParams;
  together: boolean;
}): SessionLabelSourceCatalog[] {
  const { sources, computerId, lens, together } = options;
  const eligible = sources.filter(
    src => src.status === "ok" || src.status === "offline" || src.status === "loading"
  );
  if (together) return eligible;
  const normalizedComputer = normalizeComputerId(computerId);
  const forComputer = eligible.filter(
    src => normalizeComputerId(src.computerId) === normalizedComputer
  );
  if (normalizedComputer === LOCAL_COMPUTER_ID && "profile" in lens && lens.profile) {
    return forComputer.filter(src => src.profileId === lens.profile);
  }
  return forComputer;
}

/**
 * Computes a deterministic owner identity key for stale-profile and scope-change invalidation.
 * Includes active `(computerId, profileId)` membership (not catalog revisions) so profile/scope
 * changes invalidate stale dialogs/drags while own label writes keep focus recovery intact.
 */
export function resolveBoardLabelOwnerKey(options: {
  together: boolean;
  computerId: ComputerId;
  lens: ProfileScopeParams;
  activeSources: readonly SessionLabelSourceCatalog[];
}): string {
  const { together, computerId, lens, activeSources } = options;
  const activeProfileKeys = activeSources
    .map(src => sourceCatalogKey(src.computerId, src.profileId))
    .join(",");
  if (together) return `together:${activeProfileKeys}`;
  const normalizedComputer = normalizeComputerId(computerId);
  const lensTag =
    !isRemoteComputerId(normalizedComputer) && "profile" in lens && lens.profile
      ? `profile:${lens.profile}`
      : "all";
  return `${normalizedComputer}:${lensTag}:${activeProfileKeys}`;
}

/**
 * Resolves a card's exact owning profile without ever synthesizing a local profile fallback
 * when multiple profiles participate or when the computer has no matching single owner.
 */
export function resolveBoardCardOwnerProfile(
  card: Pick<SessionPayload, "profile_name">,
  cardComputerId: ComputerId,
  activeSources: readonly SessionLabelSourceCatalog[]
): string | null {
  const explicit = card.profile_name?.trim();
  if (explicit) return explicit;
  const normalized = normalizeComputerId(cardComputerId);
  const forComputer = activeSources.filter(
    src => normalizeComputerId(src.computerId) === normalized
  );
  if (forComputer.length === 1) return forComputer[0]!.profileId;
  return null;
}
