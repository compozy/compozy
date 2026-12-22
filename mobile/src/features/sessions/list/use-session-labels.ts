import { useCallback, useEffect, useRef, useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionLabel, SessionLabelCatalog, SessionLabels } from "@/data/session-actions";
import type { SessionRef } from "@/data/sessions";

import { labelChange, toggledLabels } from "./session-labels-model";
import type { SessionLabelsState } from "./session-labels-sheet";
import { reloadSessions } from "./session-verbs";

interface Loaded {
  catalog: SessionLabelCatalog;
  assigned: SessionLabels;
}

type Read =
  | { status: "loading" }
  | { status: "error"; cause: unknown }
  | ({ status: "ready" } & Loaded);

/** The label sheet of one session: its two reads, and one change at a time. */
export function useSessionLabels({ computerId, workspaceId, sessionId }: SessionRef) {
  const { sessions: api } = useDataSource();
  const [read, setRead] = useState<Read>({ status: "loading" });
  /** The labels of a change on its way. Null shows what the computer says. */
  const [pending, setPending] = useState<ReadonlySet<string> | null>(null);
  const [failure, setFailure] = useState<{ cause: unknown } | null>(null);
  /** An answer to an older read is dropped. */
  const latest = useRef(0);

  const load = useCallback(async () => {
    const current = (latest.current += 1);
    const next = await Promise.all([
      api.labelCatalog(computerId),
      api.labels({ computerId, workspaceId, sessionId }),
    ]).then(
      ([catalog, assigned]): Read => ({ status: "ready", catalog, assigned }),
      (cause: unknown): Read => ({ status: "error", cause })
    );
    if (latest.current !== current) return;
    // A failed read leaves the labels that are already on the screen.
    setRead(shown => (next.status === "error" && shown.status === "ready" ? shown : next));
  }, [api, computerId, workspaceId, sessionId]);

  useEffect(() => {
    void load();
    return () => {
      latest.current += 1;
    };
  }, [load]);

  const toggle = async (label: SessionLabel) => {
    if (read.status !== "ready" || pending) return;
    const { catalog, assigned } = read;
    const next = toggledLabels(catalog, new Set(assigned.label_ids), label);
    setPending(next);
    setFailure(null);
    await api
      .changeLabels({ computerId, workspaceId, sessionId }, labelChange(catalog, assigned, next))
      .then(saved => {
        setRead({ status: "ready", catalog, assigned: saved });
        void reloadSessions(api, computerId);
      })
      .catch((cause: unknown) => {
        setFailure({ cause });
        // Another device can have changed the labels, so the next try needs the new revisions.
        return load();
      })
      .finally(() => setPending(null));
  };

  const state: SessionLabelsState =
    read.status === "ready"
      ? {
          status: "ready",
          catalog: read.catalog,
          assigned: pending ?? new Set(read.assigned.label_ids),
        }
      : read;
  const retry = () => {
    setRead({ status: "loading" });
    setFailure(null);
    void load();
  };
  return { state, busy: pending !== null, failure, toggle, retry };
}
