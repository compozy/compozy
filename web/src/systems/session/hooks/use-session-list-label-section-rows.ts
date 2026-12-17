import { use } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import {
  SessionListGroupSelectionContext,
  type SessionListGroupSelection,
} from "../contexts/session-list-group-selection-context-value";
import { sessionListGroupRank } from "../lib/session-list-group-rows";
import {
  sessionListOccurrenceSessions,
  sessionListOccurrenceThreadOrder,
} from "../lib/session-list-label-occurrence";
import type { LabelBucketSpec } from "../lib/session-list-label-buckets";
import type { SessionThreadModel } from "../lib/session-list-threads";
import type { SessionThreadFoldSet } from "../lib/session-sidebar-scope";
import type { SessionPayload } from "../types";
import { usePublishSessionListGroupRows } from "./use-session-list-group-rows";

const EMPTY_SESSIONS: readonly SessionPayload[] = [];

/**
 * Publishes the rows of one expanded, writable label section to the list's one selection,
 * in section order. A Multiple section publishes occurrence copies, so a root in two
 * sections is two rows in the selection and its range order.
 */
export function usePublishLabelSectionRows({
  bucket,
  sectionIndex,
  occurrenceKey,
  collapsed,
  readOnly,
  listed,
  threads,
  props,
}: {
  bucket: LabelBucketSpec;
  sectionIndex: number;
  occurrenceKey: string | null;
  collapsed: boolean;
  readOnly: boolean;
  listed: readonly SessionPayload[];
  threads: readonly SessionThreadModel[];
  props: {
    view: { computerId?: ComputerId };
    groupSelection?: SessionListGroupSelection;
    rankPrefix?: readonly number[];
    collapsedThreads: SessionThreadFoldSet;
  };
}) {
  const groupSelection = use(SessionListGroupSelectionContext) ?? props.groupSelection;
  const computerId = props.view.computerId;
  const selectable = collapsed || readOnly ? EMPTY_SESSIONS : listed;
  usePublishSessionListGroupRows(
    readOnly || occurrenceKey === null ? undefined : groupSelection?.rows,
    `label:${computerId ?? "local"}:${bucket.key}`,
    {
      rank: sessionListGroupRank([...(props.rankPrefix ?? []), sectionIndex]),
      computerId,
      sessions: sessionListOccurrenceSessions(selectable, occurrenceKey, computerId),
      visibleOrder:
        selectable.length === 0
          ? []
          : sessionListOccurrenceThreadOrder(threads, props.collapsedThreads, occurrenceKey),
      pair: null,
    }
  );
}
