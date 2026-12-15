import type { ComputerId } from "@/lib/computer-scope";

/** Selection rule for a session label group (`_dx.md` §Catalog). */
export type SessionLabelGroupMode = "single" | "multiple";

/** One group in a profile's label catalog (`_dx.md` §Catalog). */
export interface SessionLabelGroupPayload {
  id: string;
  name: string;
  name_key: string;
  mode: SessionLabelGroupMode;
  position: number;
}

/** One label definition in a profile's label catalog (`_dx.md` §First label). */
export interface SessionLabelPayload {
  id: string;
  name: string;
  name_key: string;
  color: string;
  group_id: string | null;
  position: number;
  archived: boolean;
}

/** Bounded archive pagination metadata (`_dx.md` §Catalog). */
export interface SessionLabelCatalogPage {
  limit: number;
  has_more: boolean;
  next_cursor?: string;
}

/** Response of `GET /api/session-labels`. */
export interface SessionLabelCatalogResponse {
  revision: string;
  groups: SessionLabelGroupPayload[];
  labels: SessionLabelPayload[];
  page?: SessionLabelCatalogPage;
}

/** Request body for `POST /api/session-labels/edits`. */
export type SessionLabelCatalogEditRequest =
  | {
      op: "create_group";
      expected_revision: string;
      name: string;
      mode: SessionLabelGroupMode;
    }
  | {
      op: "update_group";
      expected_revision: string;
      group_id: string;
      name?: string;
      mode?: SessionLabelGroupMode;
    }
  | {
      op: "order_groups";
      expected_revision: string;
      group_ids: string[];
    }
  | {
      op: "delete_group";
      expected_revision: string;
      group_id: string;
    }
  | {
      op: "create_label";
      expected_revision: string;
      name: string;
      color?: string;
      group_id?: string | null;
    }
  | {
      op: "update_label";
      expected_revision: string;
      label_id: string;
      name?: string;
      color?: string;
      group_id?: string | null;
    }
  | {
      op: "order_labels";
      expected_revision: string;
      group_id: string | null;
      label_ids: string[];
    }
  | {
      op: "archive_label";
      expected_revision: string;
      label_id: string;
    }
  | {
      op: "restore_label";
      expected_revision: string;
      label_id: string;
    };

/** Response of `POST /api/session-labels/edits`. */
export interface SessionLabelCatalogEditResponse {
  revision: string;
  label?: SessionLabelPayload;
  group?: SessionLabelGroupPayload;
  label_ids?: string[];
  group_ids?: string[];
  ungrouped?: number;
}

/** Response of `GET` / `PATCH /api/workspaces/{workspace_id}/sessions/{session_id}/labels`. */
export interface SessionRootLabelsResponse {
  root_id: string;
  revision: string;
  catalog_revision: string;
  label_ids: string[];
}

/** Request body for `PATCH /api/workspaces/{workspace_id}/sessions/{session_id}/labels`. */
export interface SessionRootLabelsPatchRequest {
  expected_revision: string;
  catalog_revision: string;
  add?: string[];
  remove?: string[];
  clear_group?: string;
}

/** Server-computed sort key for a label-sorted unit (`_dx.md` §Combined reads). */
export interface SessionLabelSortKey {
  root_id: string;
  created_at: string;
  value_id: string | null;
  archived: boolean;
  position: number | null;
}

/** One group bucket total returned by `label_group_by` (`_dx.md` §Finding threads). */
export interface SessionLabelBucket {
  label_id: string | null;
  total: number;
  archived_label?: SessionLabelPayload | null;
}

/** Wire query fields added to `GET /api/sessions` and `GET /api/sessions/facets`. */
export interface SessionLabelQueryParams {
  include_labels?: boolean;
  label?: string[];
  exclude_label?: string[];
  unlabeled?: boolean;
  without_label_group?: string[];
  label_sort_group?: string;
  label_catalog_revision?: string;
  label_sort_order?: string[];
  label_view?: "rows" | "threads";
  label_group_by?: string;
  label_bucket?: string;
}

/** Deterministic error codes defined in `_dx.md` §Failure contract. */
export type SessionLabelErrorCode =
  | "session_label_invalid"
  | "session_label_forbidden"
  | "session_label_not_found"
  | "session_label_root_required"
  | "session_label_stale"
  | "session_label_conflict"
  | "session_label_archived"
  | "session_label_limit"
  | "session_labels_unavailable";

/**
 * Typed anchor to one source catalog definition (`_spec.md` §Web state and live updates).
 * Persisted in per-window `labelViews` so renames follow the ID and cross-computer choices
 * never rebind to a newly created same-name object after deletion.
 */
export interface SessionLabelRef {
  computerId: ComputerId;
  profileId: string;
  id: string;
  /** Optional snapshot of last confirmed label/group metadata while an anchor is offline. */
  fallbackName?: string;
  fallbackNameKey?: string;
  fallbackColor?: string;
  fallbackGroupId?: string | null;
  fallbackGroupName?: string;
  fallbackGroupNameKey?: string;
  fallbackGroupMode?: SessionLabelGroupMode;
  fallbackArchived?: boolean;
}

/** One per-window label view state entry, keyed by computer scope + profile lens. */
export interface SessionLabelViewState {
  include: SessionLabelRef[];
  exclude: SessionLabelRef[];
  withoutGroups: SessionLabelRef[];
  unlabeled: boolean;
  sortGroup: SessionLabelRef | null;
  groupBy: SessionLabelRef | null;
  columnGroup: SessionLabelRef | null;
  /** Fold flags keyed by axis, qualified group and bucket. */
  folds: Record<string, boolean>;
}

/** Verification state of an owner's complete paginated archived catalog (`_spec.md` §Combined reads #7). */
export type SessionLabelArchivedStatus = "idle" | "loading" | "verified" | "error";

/** One computer+profile catalog source loaded by the Web client. */
export interface SessionLabelSourceCatalog {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  profileName: string;
  revision: string;
  groups: readonly SessionLabelGroupPayload[];
  labels: readonly SessionLabelPayload[];
  /** Complete archived catalog for this owner at `archivedLabelsRevision`; `undefined` when unverified. */
  archivedLabels?: readonly SessionLabelPayload[];
  /** Catalog revision confirmed across all archived pages for `archivedLabels`. */
  archivedLabelsRevision?: string;
  /** Verification state of the archived catalog scan for this owner. */
  archivedLabelsStatus?: SessionLabelArchivedStatus;
  status: "ok" | "loading" | "offline" | "unsupported" | "forbidden" | "error";
  error?: string;
  canManage?: boolean;
}

export const SESSION_LABEL_MAX_NAME_LENGTH = 40;
export const SESSION_LABEL_MAX_ACTIVE = 100;
export const SESSION_LABEL_MAX_GROUPS = 20;
export const SESSION_LABEL_DEFAULT_COLOR = "#64748B";

export const SESSION_LABEL_SWATCHES = [
  "#EF4444",
  "#F97316",
  "#EAB308",
  "#22C55E",
  "#14B8A6",
  "#3B82F6",
  "#8B5CF6",
  "#EC4899",
  "#64748B",
] as const;
