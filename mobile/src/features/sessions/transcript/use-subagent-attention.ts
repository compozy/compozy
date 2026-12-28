import { useEffect, useState } from "react";
import { Alert } from "react-native";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useOptionalDataSource } from "@/data/data-source-context";
import { toComputerApiError } from "@/data/api-error";
import type { SessionRef, SessionsApi } from "@/data/sessions";
import { actionFailureReason } from "../list/session-action-failure";
import { reloadSessions } from "../list/session-verbs";

/** After a dropped stream or an unanswered read, this time passes before the next try. */
const RETRY_MS = 4_000;

type Child = Awaited<ReturnType<SessionsApi["subagents"]>>["subagents"][number];

async function readRoster(api: SessionsApi, ref: SessionRef, current: () => boolean) {
  const members = new Map<string, Child>();
  const cursors = new Set<string>();
  let cursor: string | undefined;
  do {
    const page = await api.subagents(ref, cursor);
    for (const row of page.subagents) {
      if (
        row.origin === "delegated" &&
        row.parent_session_id === ref.sessionId &&
        row.child_session_id
      )
        members.set(row.subagent_id, row);
    }
    cursor = page.next_cursor ?? undefined;
    if (!cursor || cursors.has(cursor)) break;
    cursors.add(cursor);
  } while (current());
  return members;
}

// The transcript names the delegation. Only the parent's roster identifies its child session.
export function useSubagentAttention(ref: SessionRef | null) {
  const api = useOptionalDataSource()?.sessions;
  const { computerId, workspaceId, sessionId } = ref ?? {};
  const [members, setMembers] = useState<ReadonlyMap<string, Child>>(new Map());
  const [pending, setPending] = useState<string | null>(null);
  const [revision, setRevision] = useState(0);
  const [lost, setLost] = useState(false);
  useEffect(() => {
    if (!lost) return;
    // The new stream does not repeat the changes that came before it, so the roster is read again.
    const timer = setTimeout(() => {
      setLost(false);
      setRevision(value => value + 1);
    }, RETRY_MS);
    return () => clearTimeout(timer);
  }, [lost]);
  useEffect(() => {
    if (!api || !computerId || !workspaceId || !sessionId) return;
    let current = true;
    let stream: ReturnType<SessionsApi["watchList"]> | undefined;
    const parent = { computerId, workspaceId, sessionId };
    void readRoster(api, parent, () => current)
      .then(rows => {
        if (!current) return;
        setMembers(rows);
        const ids = new Set([...rows.values()].map(row => row.child_session_id));
        stream = api.watchList(computerId, {
          onEvent: event => {
            if (!event.activityOnly && event.sessionIds.some(id => ids.has(id) || id === sessionId))
              setRevision(value => value + 1);
          },
          // The source reconnects by itself or closes. Only a close needs a new stream.
          onError: () => undefined,
          onClose: () => {
            if (current) setLost(true);
          },
        });
      })
      .catch((error: unknown) => {
        if (!current) return;
        const { status } = toComputerApiError(error);
        // Older computers deny this optional read. Leave transcript content and controls intact.
        if (status > 0 && status < 500) setMembers(new Map());
        else setLost(true);
      });
    return () => {
      current = false;
      stream?.close();
    };
  }, [api, computerId, workspaceId, sessionId, revision]);
  async function markSeen(row: Child) {
    if (!api || !ref || !row.child_session_id || pending || row.parent_session_id !== ref.sessionId)
      return;
    setPending(row.subagent_id);
    try {
      await api.markSeen(
        { ...ref, sessionId: row.child_session_id },
        { acknowledgeBlockers: true }
      );
      setRevision(value => value + 1);
      await reloadSessions(api, ref.computerId);
    } catch (error) {
      const locale = getLocale();
      Alert.alert(
        m.mobile_list_couldnt_mark_as_seen({}, { locale }),
        actionFailureReason(error, locale)
      );
    } finally {
      setPending(null);
    }
  }
  return { members, pending, markSeen };
}
