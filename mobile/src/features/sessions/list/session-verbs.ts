import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import * as Clipboard from "expo-clipboard";
import { Platform, Share } from "react-native";

import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import { sessionTitle } from "../session-status";
import { sessionNoticeStoreFor } from "./session-notice-store";
import { sessionChangesStoreFor, type SessionChange } from "./session-changes-store";
import type { SessionAction } from "./session-menu";
import { changedTo, familySeen, seen, stoppedTo } from "./session-row-changes";
import { sessionSearchStoreFor } from "./session-search-store";
import type { SessionTarget } from "./session-sheet-routes";
import { sessionsListStoreFor } from "./sessions-list-store";

/** The verbs that run without another question. The others have a sheet, or open a session. */
export type DirectVerb = Exclude<SessionAction, "open" | "rename" | "labels" | "later" | "fork">;

/** The title of the alert when a verb fails. */
export function verbFailed(verb: DirectVerb, locale: Locale): string {
  switch (verb) {
    case "mark-family-seen":
    case "mark-seen":
      return m.mobile_list_couldnt_mark_as_seen({}, { locale });
    case "pin":
      return m.mobile_list_couldnt_pin({}, { locale });
    case "unpin":
      return m.mobile_list_couldnt_unpin({}, { locale });
    case "copy-title":
      return m.mobile_list_couldnt_copy_title({}, { locale });
    case "copy-branch":
      return m.mobile_list_couldnt_copy_branch({}, { locale });
    case "share-pull-request":
      return m.mobile_list_couldnt_share_pull_request({}, { locale });
    case "resume":
      return m.mobile_list_couldnt_bring_back({}, { locale });
    case "archive":
      return m.mobile_list_couldnt_archive({}, { locale });
    case "unarchive":
      return m.mobile_list_couldnt_unarchive({}, { locale });
    case "stop":
      return m.mobile_list_couldnt_stop({}, { locale });
    case "delete":
      return m.mobile_list_couldnt_delete({}, { locale });
  }
}

/**
 * Reads the sessions of a computer again after the phone changed one, so the rows do not wait for
 * the change stream. When the computer does not answer, the poll reads them later.
 */
export async function reloadSessions(api: SessionsApi, computerId: string): Promise<void> {
  await Promise.all([
    sessionsListStoreFor(api).refreshComputer(computerId),
    sessionSearchStoreFor(api).refresh(),
  ]);
}

type SessionRefs = readonly [SessionRef, ...SessionRef[]];

/** Draws a change on each session. */
function show(api: SessionsApi, refs: SessionRefs, change: SessionChange) {
  const store = sessionChangesStoreFor(api);
  const shown = refs.map(ref => store.apply(ref, change));
  return {
    /**
     * Writes the confirmed change into the list, then reads again. A failed read must not bring the
     * old rows back. The change stays drawn until then, because a search has rows of its own.
     */
    settle: async () => {
      for (const { confirm } of shown) confirm();
      sessionsListStoreFor(api).keep(refs, change);
      await reloadSessions(api, refs[0].computerId);
    },
    end: () => {
      for (const { end } of shown) end();
    },
  };
}

/** Shows a change that the computer confirmed, then reads its list again. */
export async function settleSessions(
  api: SessionsApi,
  refs: SessionRefs,
  confirmed: SessionChange
): Promise<void> {
  const { settle, end } = show(api, refs, confirmed);
  try {
    await settle();
  } finally {
    end();
  }
}

function shareLink(url: string) {
  // Android shares text only. iOS gives a URL its own preview and targets.
  return Share.share(Platform.OS === "ios" ? { url } : { message: url });
}

const refOf = (parent: SessionRef, { id, workspace_id }: SessionSummary): SessionRef => ({
  computerId: parent.computerId,
  workspaceId: workspace_id,
  sessionId: id,
});

/** Shows a change from the tap on. When the computer refuses it, the old state returns. */
async function change(
  api: SessionsApi,
  refs: SessionRefs,
  call: () => Promise<unknown>,
  shown: SessionChange
): Promise<void> {
  const { settle, end } = show(api, refs, shown);
  try {
    await call();
    await settle();
  } finally {
    end();
  }
}

/** Marks a session and every session below it as seen, and says how many changed. */
async function markFamilySeen(api: SessionsApi, { ref, session }: SessionTarget): Promise<void> {
  const children = sessionsListStoreFor(api).descendantsOf(ref);
  const { marked, acknowledged, skipped, failures } = await api.markFamilySeen(ref);
  const failed = failures.length > 0;
  sessionNoticeStoreFor(api).show({ kind: "seen", marked, acknowledged, skipped, failed });
  if (failed) {
    await reloadSessions(api, ref.computerId);
    return;
  }
  await settleSessions(
    api,
    [ref, ...children.map(child => refOf(ref, child))],
    familySeen([session, ...children])
  );
}

/** Brings sessions back from the archive. The parent goes first, because a child waits for it. */
export async function unarchiveSessions(
  api: SessionsApi,
  ref: SessionRef,
  children: readonly SessionSummary[] = []
): Promise<void> {
  await api.unarchive(ref);
  const below = children.map(child => refOf(ref, child));
  await Promise.all(below.map(child => api.unarchive(child)));
  await settleSessions(api, [ref, ...below], { kind: "unarchived" });
}

/** Brings a session back from Later, with the child sessions that went there with it. */
export async function resumeSession(api: SessionsApi, ref: SessionRef): Promise<void> {
  await api.resumeFromLater(ref, { withChildren: true });
  const parked = sessionsListStoreFor(api)
    .descendantsOf(ref)
    .filter(child => child.later);
  const below = parked.map(child => refOf(ref, child));
  await settleSessions(api, [ref, ...below], changedTo({ later: undefined }));
}

export interface VerbOptions {
  /** The child sessions that an archive or a delete also takes. */
  children?: readonly SessionSummary[];
  /** Stops the session before an archive, although the phone shows it as stopped. */
  stop?: boolean;
}

/** Runs one verb. It throws when the verb fails, and the list then shows the old state again. */
export async function runSessionVerb(
  api: SessionsApi,
  verb: DirectVerb,
  { ref, session }: SessionTarget,
  { children = [], stop = false }: VerbOptions = {}
): Promise<void> {
  const only = [ref] as const;
  const tree = [ref, ...children.map(child => refOf(ref, child))] as const;
  const withChildren = children.length > 0;
  const at = new Date().toISOString();

  switch (verb) {
    case "mark-seen":
      return change(
        api,
        only,
        () => api.markSeen(ref, { acknowledgeBlockers: true }),
        seen(session)
      );
    case "mark-family-seen":
      return markFamilySeen(api, { ref, session });
    case "stop":
      return settleSessions(api, only, stoppedTo(await api.stop(ref)));
    case "pin":
      return change(api, only, () => api.setPinned(ref, true), { kind: "pinned", at });
    case "unpin":
      return change(api, only, () => api.setPinned(ref, false), { kind: "pinned", at: null });
    case "resume":
      return resumeSession(api, ref);
    case "archive": {
      // The computer archives only stopped sessions. The menu says "Stop and archive" for others.
      const stops = stop || session.state !== "stopped" || withChildren;
      return change(api, tree, () => api.archive(ref, { stop: stops, withChildren }), {
        kind: "archived",
        at,
      });
    }
    case "unarchive":
      return unarchiveSessions(api, ref);
    case "delete":
      return change(api, tree, () => api.remove(ref, { withChildren }), { kind: "deleted" });
    case "copy-title":
      await Clipboard.setStringAsync(sessionTitle(session, getLocale()));
      return;
    case "copy-branch":
      await Clipboard.setStringAsync(session.branch ?? "");
      return;
    case "share-pull-request":
      if (session.pull_request) await shareLink(session.pull_request.url);
      return;
  }
}
