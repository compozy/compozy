import {
  EMPTY_RIGHT_REGION,
  isRecord,
  normalizedReviewPreference,
  percentSize,
  type RightRegionKind,
  type SessionRightRegion,
} from "./right-region";

/**
 * The two stores the right region replaced (ADR-011 decision 2). They hold user state (SD-013
 * regime 1), so this reader is permanent: it has no removal release. It only reads these keys. It
 * never writes or removes them, so an older build still finds its own state after a downgrade.
 */
export const LEGACY_REVIEW_PANEL_STORAGE_KEY = "compozy:session:review-panel:v1";
export const LEGACY_INSPECTOR_STORAGE_KEY = "compozy:session:inspector:v2";

/** The `bySession` map inside a stored `{context, version}` persist envelope; null when unusable. */
function storedBySession(raw: string | null): Record<string, unknown> | null {
  if (raw === null || raw === "") return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (!isRecord(parsed) || !isRecord(parsed.context)) return null;
  const bySession = parsed.context.bySession;
  return isRecord(bySession) ? bySession : null;
}

/** One stored Review value as the old store read it: it needs a boolean `open`. */
function legacyReview(value: unknown): Record<string, unknown> | null {
  return isRecord(value) && typeof value.open === "boolean" ? value : null;
}

function migratedSession(
  review: Record<string, unknown> | null,
  inspectorOpen: boolean
): SessionRightRegion {
  // Both open for one session: Review wins, as the old pair rule settled it.
  const kind: RightRegionKind =
    review?.open === true ? "review" : inspectorOpen ? "inspector" : "none";
  const size = review ? percentSize(review.size) : undefined;
  return {
    ...EMPTY_RIGHT_REGION,
    kind,
    sizes: { ...(size ? { review: size } : {}), extension: {} },
    review: review ? normalizedReviewPreference(review) : {},
  };
}

/**
 * Builds the right-region map from the raw values of the two old keys. Every session either key
 * names keeps its Review `open`, `size`, `diffMode`, `scope`, `base` and `changesTree`, and its
 * Inspector open flag. Corrupt or missing values contribute nothing.
 */
export function migrateLegacyRightRegion(
  reviewRaw: string | null,
  inspectorRaw: string | null
): Record<string, SessionRightRegion> {
  const reviews = storedBySession(reviewRaw) ?? {};
  const inspectors = storedBySession(inspectorRaw) ?? {};
  const out: Record<string, SessionRightRegion> = {};
  for (const sessionId of new Set([...Object.keys(reviews), ...Object.keys(inspectors)])) {
    if (sessionId === "") continue;
    const review = legacyReview(reviews[sessionId]);
    const inspector = inspectors[sessionId];
    if (!review && typeof inspector !== "boolean") continue;
    out[sessionId] = migratedSession(review, inspector === true);
  }
  return out;
}

function readItem(storage: Storage, key: string): string | null {
  try {
    return storage.getItem(key);
  } catch {
    return null;
  }
}

/**
 * The first value of the right-region store: the migrated old keys while `currentKey` is absent,
 * else nothing (the persisted value then loads over it). Reading happens once per load.
 */
export function initialRightRegion(
  storage: Storage | undefined,
  currentKey: string
): Record<string, SessionRightRegion> {
  if (!storage || readItem(storage, currentKey) !== null) return {};
  return migrateLegacyRightRegion(
    readItem(storage, LEGACY_REVIEW_PANEL_STORAGE_KEY),
    readItem(storage, LEGACY_INSPECTOR_STORAGE_KEY)
  );
}
