import * as m from "@compozy/i18n/messages/session_list";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sessionListParentId } from "./session-hierarchy";
import {
  SESSION_LABEL_MAX_ACTIVE,
  SESSION_LABEL_MAX_GROUPS,
  SESSION_LABEL_MAX_NAME_LENGTH,
  type SessionLabelGroupMode,
  type SessionLabelGroupPayload,
  type SessionLabelPayload,
  type SessionLabelRef,
  type SessionLabelSourceCatalog,
} from "./session-labels-types";
import { sameSessionLabelRef } from "./session-labels-view-state";

export const UNGROUPED_LABEL_GROUP_ID = "";

/** Client-side draft comparison key (trim + NFC + lowercase). Cross-computer matching uses server `name_key`. */
export function normalizeLabelDraftKey(name: string): string {
  return name.trim().normalize("NFC").toLowerCase();
}

export function unicodeCodePointCount(value: string): number {
  return [...value.trim().normalize("NFC")].length;
}

export function hasControlCharacters(value: string): boolean {
  for (let index = 0; index < value.length; index++) {
    const code = value.charCodeAt(index);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

export function validateLabelName(
  name: string,
  peers: readonly { id: string; name: string; name_key?: string }[],
  editingId?: string
): string {
  const trimmed = name.trim();
  if (!trimmed) return m.session_list_enter_a_name();
  if (hasControlCharacters(trimmed))
    return m.session_list_remove_control_characters_from_the_name();
  if (unicodeCodePointCount(trimmed) > SESSION_LABEL_MAX_NAME_LENGTH) {
    return m.session_list_use_value_characters_or_fewer({ value: SESSION_LABEL_MAX_NAME_LENGTH });
  }
  const key = normalizeLabelDraftKey(trimmed);
  if (
    peers.some(peer => {
      if (peer.id === editingId) return false;
      const peerKey = peer.name_key ?? normalizeLabelDraftKey(peer.name);
      return peerKey === key;
    })
  ) {
    return m.session_list_that_name_is_already_in_use();
  }
  return "";
}

export function validateLabelColor(color: string): string {
  return /^#[0-9a-fA-F]{6}$/.test(color.trim()) ? "" : m.session_list_enter_a_six_digit_hex_color();
}

export function validateLabelDraft(
  draft: { id?: string; name: string; color: string },
  activeLabels: readonly SessionLabelPayload[]
): string {
  const nameError = validateLabelName(draft.name, activeLabels, draft.id);
  if (nameError) return nameError;
  const colorError = validateLabelColor(draft.color);
  if (colorError) return colorError;
  if (!draft.id && activeLabels.length >= SESSION_LABEL_MAX_ACTIVE) {
    return m.session_list_archive_a_label_before_adding_another_this_profile({
      session_label_max_active: SESSION_LABEL_MAX_ACTIVE,
    });
  }
  return "";
}

export function validateGroupDraft(
  draft: { id?: string; name: string },
  groups: readonly SessionLabelGroupPayload[]
): string {
  const nameError = validateLabelName(draft.name, groups, draft.id);
  if (nameError) return nameError;
  if (!draft.id && groups.length >= SESSION_LABEL_MAX_GROUPS) {
    return m.session_list_this_profile_already_has_session_label_max_groups({
      session_label_max_groups: SESSION_LABEL_MAX_GROUPS,
    });
  }
  return "";
}

export function sourceCatalogKey(computerId: ComputerId, profileId: string): string {
  return `${normalizeComputerId(computerId)}\u0000${profileId.trim()}`;
}

/** One option inside a shared label facet, mapped to each participating source's exact label ID. */
export interface SharedLabelChoice {
  /** Anchor ref (first participating source in display order). */
  anchor: SessionLabelRef;
  label: SessionLabelPayload;
  /** Source key (`computerId\0profileId`) -> that source's exact label ID. */
  bySource: Map<
    string,
    {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      profileName: string;
      label: SessionLabelPayload;
    }
  >;
  archived: boolean;
  ambiguous: boolean;
}

/** One shared group (or standalone bucket when `group === null`) across authorized sources. */
export interface SharedLabelFacet {
  /** Stable UI key derived from typed tuple or qualified source identity. */
  key: string;
  /** Anchor ref for the group (null for standalone Ungrouped). */
  anchor: SessionLabelRef | null;
  group: SessionLabelGroupPayload | null;
  mode: SessionLabelGroupMode | "standalone";
  /** Source key -> that source's exact group definition. */
  bySource: Map<
    string,
    {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      profileName: string;
      group: SessionLabelGroupPayload | null;
    }
  >;
  /** Ordered choices: local order first, then unseen remote active values, then used archived. */
  options: SharedLabelChoice[];
  /** True when two profiles on the same computer expose matching `(name_key, mode)`. */
  ambiguousOnComputer: boolean;
}

/**
 * Matches definitions across authorized sources following ADR-002 (`_spec.md` §Combined reads):
 * - Groups match by typed tuple `(group.name_key, mode)` across distinct computers.
 * - Active members match by `(groupTuple, label.name_key)` or `(standalone, label.name_key)`.
 * - If one computer exposes multiple profiles with the same group tuple or standalone key,
 *   those entries stay profile-qualified and never merge.
 * - Archived entries always retain source identity and never merge across sources.
 * - Order follows first eligible local source, then remote-only values in source registry order.
 */
export function buildSharedLabelFacets(
  sources: readonly SessionLabelSourceCatalog[]
): SharedLabelFacet[] {
  const readySources = sources.filter(
    source => source.status === "ok" || source.status === "offline"
  );

  // Detect intra-computer multi-profile collisions before merging across computers.
  const computerGroupCounts = new Map<string, number>();
  const computerStandaloneCounts = new Map<string, number>();
  for (const source of readySources) {
    const cid = normalizeComputerId(source.computerId);
    const seenGroups = new Set<string>();
    for (const group of source.groups) {
      const gk = `${cid}\u0000${group.name_key}\u0000${group.mode}`;
      if (!seenGroups.has(gk)) {
        seenGroups.add(gk);
        computerGroupCounts.set(gk, (computerGroupCounts.get(gk) ?? 0) + 1);
      }
    }
    const seenStandalone = new Set<string>();
    for (const label of source.labels) {
      if (label.group_id !== null || label.archived) continue;
      const sk = `${cid}\u0000${label.name_key}`;
      if (!seenStandalone.has(sk)) {
        seenStandalone.add(sk);
        computerStandaloneCounts.set(sk, (computerStandaloneCounts.get(sk) ?? 0) + 1);
      }
    }
  }

  const facets: SharedLabelFacet[] = [];
  const facetByKey = new Map<string, SharedLabelFacet>();

  function getOrCreateFacet(
    source: SessionLabelSourceCatalog,
    group: SessionLabelGroupPayload | null
  ): SharedLabelFacet {
    const cid = normalizeComputerId(source.computerId);
    const sk = sourceCatalogKey(cid, source.profileId);
    if (group === null) {
      const key = "standalone";
      let facet = facetByKey.get(key);
      if (!facet) {
        facet = {
          key,
          anchor: null,
          group: null,
          mode: "standalone",
          bySource: new Map(),
          options: [],
          ambiguousOnComputer: false,
        };
        facetByKey.set(key, facet);
        facets.push(facet);
      }
      facet.bySource.set(sk, {
        computerId: cid,
        computerName: source.computerName,
        profileId: source.profileId,
        profileName: source.profileName,
        group: null,
      });
      return facet;
    }

    const collisionKey = `${cid}\u0000${group.name_key}\u0000${group.mode}`;
    const ambiguous = (computerGroupCounts.get(collisionKey) ?? 0) > 1;
    const key = ambiguous
      ? `group:qualified:${sk}:${group.id}`
      : `group:${group.mode}:${group.name_key}`;
    let facet = facetByKey.get(key);
    if (!facet) {
      facet = {
        key,
        anchor: {
          computerId: cid,
          profileId: source.profileId,
          id: group.id,
          fallbackGroupName: group.name,
          fallbackGroupNameKey: group.name_key,
          fallbackGroupMode: group.mode,
        },
        group,
        mode: group.mode,
        bySource: new Map(),
        options: [],
        ambiguousOnComputer: ambiguous,
      };
      facetByKey.set(key, facet);
      facets.push(facet);
    }
    facet.bySource.set(sk, {
      computerId: cid,
      computerName: source.computerName,
      profileId: source.profileId,
      profileName: source.profileName,
      group,
    });
    return facet;
  }

  function addLabelToFacet(
    facet: SharedLabelFacet,
    source: SessionLabelSourceCatalog,
    group: SessionLabelGroupPayload | null,
    label: SessionLabelPayload
  ) {
    const cid = normalizeComputerId(source.computerId);
    const sk = sourceCatalogKey(cid, source.profileId);
    const standaloneAmbiguous =
      group === null &&
      !label.archived &&
      (computerStandaloneCounts.get(`${cid}\u0000${label.name_key}`) ?? 0) > 1;
    const ambiguous = facet.ambiguousOnComputer || standaloneAmbiguous;
    const canShare = !label.archived && !ambiguous;

    const existing = canShare
      ? facet.options.find(
          choice =>
            !choice.archived &&
            !choice.ambiguous &&
            choice.label.name_key === label.name_key &&
            !choice.bySource.has(sk)
        )
      : undefined;

    const entry = {
      computerId: cid,
      computerName: source.computerName,
      profileId: source.profileId,
      profileName: source.profileName,
      label,
    };

    if (existing) {
      existing.bySource.set(sk, entry);
      return;
    }

    const anchor: SessionLabelRef = {
      computerId: cid,
      profileId: source.profileId,
      id: label.id,
      fallbackName: label.name,
      fallbackNameKey: label.name_key,
      fallbackColor: label.color,
      fallbackGroupId: label.group_id,
      ...(group
        ? {
            fallbackGroupName: group.name,
            fallbackGroupNameKey: group.name_key,
            fallbackGroupMode: group.mode,
          }
        : {}),
      ...(label.archived ? { fallbackArchived: true } : {}),
    };
    const bySource = new Map([[sk, entry]]);
    facet.options.push({
      anchor,
      label,
      bySource,
      archived: label.archived,
      ambiguous,
    });
  }

  for (const source of readySources) {
    const sortedGroups = [...source.groups].sort(
      (a, b) => a.position - b.position || a.id.localeCompare(b.id)
    );
    const groupMap = new Map(sortedGroups.map(group => [group.id, group]));
    const allLabels = [
      ...source.labels,
      ...(source.archivedLabels ?? []).filter(
        archived => !source.labels.some(existing => existing.id === archived.id)
      ),
    ];

    for (const group of sortedGroups) {
      const facet = getOrCreateFacet(source, group);
      const members = allLabels
        .filter(label => label.group_id === group.id)
        .sort(
          (a, b) =>
            Number(a.archived) - Number(b.archived) ||
            a.position - b.position ||
            a.id.localeCompare(b.id)
        );
      for (const label of members) {
        addLabelToFacet(facet, source, group, label);
      }
    }

    const standalone = allLabels
      .filter(label => label.group_id === null || !groupMap.has(label.group_id))
      .sort(
        (a, b) =>
          Number(a.archived) - Number(b.archived) ||
          a.position - b.position ||
          a.id.localeCompare(b.id)
      );
    if (standalone.length > 0) {
      const standaloneFacet = getOrCreateFacet(source, null);
      for (const label of standalone) {
        addLabelToFacet(standaloneFacet, source, null, label);
      }
    }
  }

  // Keep active options ahead of archived options within each facet; Ungrouped last.
  for (const facet of facets) {
    const active = facet.options.filter(option => !option.archived);
    const archived = facet.options.filter(option => option.archived);
    facet.options = [...active, ...archived];
  }
  return facets.sort((left, right) => {
    const leftStandalone = left.group === null ? 1 : 0;
    const rightStandalone = right.group === null ? 1 : 0;
    return leftStandalone - rightStandalone;
  });
}

/**
 * Finds the shared facet owning a group ref (anchor ID first; never rebinds deleted IDs on its
 * owner). Falls back by normalized `name_key` + `mode` only when `ref`'s owner is absent from `facets`.
 */
export function findFacetByGroupRef(
  facets: readonly SharedLabelFacet[],
  ref: SessionLabelRef | null | undefined
): SharedLabelFacet | undefined {
  if (!ref) return undefined;
  const targetSource = sourceCatalogKey(ref.computerId, ref.profileId);
  let targetSourcePresent = false;
  for (const facet of facets) {
    if (facet.anchor && sameSessionLabelRef(facet.anchor, ref)) return facet;
    const matched = facet.bySource.get(targetSource);
    if (matched) targetSourcePresent = true;
    if (matched?.group?.id === ref.id) return facet;
  }
  if (!targetSourcePresent && ref.fallbackGroupNameKey) {
    return facets.find(
      facet =>
        facet.group?.name_key === ref.fallbackGroupNameKey &&
        (!ref.fallbackGroupMode || facet.group?.mode === ref.fallbackGroupMode)
    );
  }
  return undefined;
}

/**
 * Finds the shared choice matching a persisted label ref (exact source ID first; falls back by
 * normalized group + label `name_key` only when `ref`'s owner is absent from `facets`, e.g. in a
 * single-computer Separate or Scoped remote view).
 */
export function findChoiceByLabelRef(
  facets: readonly SharedLabelFacet[],
  ref: SessionLabelRef
): { facet: SharedLabelFacet; choice: SharedLabelChoice } | undefined {
  const targetSource = sourceCatalogKey(ref.computerId, ref.profileId);
  let targetSourcePresent = false;
  for (const facet of facets) {
    if (facet.bySource.has(targetSource)) targetSourcePresent = true;
    for (const choice of facet.options) {
      if (sameSessionLabelRef(choice.anchor, ref)) return { facet, choice };
      const matched = choice.bySource.get(targetSource);
      if (matched) targetSourcePresent = true;
      if (matched?.label.id === ref.id) return { facet, choice };
    }
  }
  if (!targetSourcePresent && ref.fallbackNameKey && !ref.fallbackArchived) {
    for (const facet of facets) {
      const groupMatches = ref.fallbackGroupNameKey
        ? facet.group?.name_key === ref.fallbackGroupNameKey &&
          (!ref.fallbackGroupMode || facet.group?.mode === ref.fallbackGroupMode)
        : facet.group === null;
      if (!groupMatches) continue;
      const choice = facet.options.find(
        candidate => !candidate.archived && candidate.label.name_key === ref.fallbackNameKey
      );
      if (choice) return { facet, choice };
    }
  }
  return undefined;
}

export {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compareCommonLabelSortTuples,
  compileLabelReadForSource,
  matchesOfflineLabelPredicates,
  projectSortOrderForSource,
  type CommonLabelSortTuple,
  type CompiledSourceLabelRead,
} from "./session-labels-query-model";

/** True when a session row is an eligible root target for label editing (`_spec.md` §Ownership). */
export function isSessionLabelOwner(session: SessionPayload): boolean {
  if (session.listContext) return false;
  if (session.label_root_id && session.label_root_id !== session.id) return false;
  const parentId = sessionListParentId(session);
  if (!session.label_root_id && parentId) return false;
  return Array.isArray(session.session_labels) || !parentId;
}

export { orderAssignedLabels } from "./session-label-ui";

export function formatSharedGroupTitle(
  facet: SharedLabelFacet,
  allFacets: readonly SharedLabelFacet[]
): string {
  if (!facet.group) return m.session_list_ungrouped();
  const sameName = allFacets.some(
    other => other !== facet && other.group && other.group.name_key === facet.group!.name_key
  );
  if (!sameName) return facet.group.name;
  const firstSource = [...facet.bySource.values()][0];
  const modeLabel =
    facet.group.mode === "single" ? m.session_list_single() : m.session_list_multiple();
  const parts = [facet.group.name, modeLabel];
  if (facet.ambiguousOnComputer && firstSource) {
    parts.push(`${firstSource.computerName} · ${firstSource.profileName}`);
  } else if (firstSource && facet.bySource.size === 1) {
    parts.push(firstSource.computerName);
  }
  return parts.join(" · ");
}

export function namedLabelGroupFacets(facets: readonly SharedLabelFacet[]): SharedLabelFacet[] {
  return facets.filter(facet => facet.group !== null && facet.anchor !== null);
}

export function formatSharedChoiceTitle(choice: SharedLabelChoice, multiSource: boolean): string {
  const first = [...choice.bySource.values()][0];
  const parts = [choice.label.name];
  if (choice.archived) parts.push(m.session_list_archived());
  if (choice.ambiguous && first) {
    parts.push(`${first.computerName} · ${first.profileName}`);
  } else if (multiSource && choice.bySource.size === 1 && first) {
    parts.push(first.computerName);
  }
  return parts.join(" · ");
}

export function isMultipleLabelGrouping(
  ref: SessionLabelRef | null | undefined,
  facet: SharedLabelFacet | undefined
): boolean {
  return !!ref && (facet?.mode ?? ref.fallbackGroupMode) === "multiple";
}
