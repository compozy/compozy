import type { components } from "@compozy/client";
import type { SendPromptResult } from "@compozy/client-core";

import type { RuntimeIdentity } from "./session-runtime";
import type { SessionSummary } from "./session-summary";
import type { QueuedInput, SessionRef } from "./sessions";

type Schemas = components["schemas"];

export type SessionLabel = Schemas["SessionLabel"];
export type SessionLabelCatalog = Schemas["SessionLabelCatalog"];
export type SessionLabels = Schemas["RootLabels"];
export type SessionLabelChange = Schemas["RootLabelChange"];
export type SessionChanges = Schemas["SessionChangesResponse"];
export type SessionChangeFile = Schemas["FileChangePayload"];
export type SessionChangePatch = Schemas["ChangePatchPayload"];
export type SessionUsage = Schemas["SessionUsagePayload"];

/** What the computer does with the background processes of a session that ends. */
export type SessionProcessPolicy = NonNullable<Schemas["StopSessionRequest"]["processes"]>;

export interface RemoveSessionOptions {
  /** Applies the action to every session under this one too. `descendants` lists them. */
  withChildren?: boolean;
  /** The processes of the session continue when this is absent. */
  processes?: SessionProcessPolicy;
}

export interface ArchiveSessionOptions extends RemoveSessionOptions {
  /** Stops a live session first. Without it, the computer refuses to archive one. */
  stop?: boolean;
}

/** Mint it once for each tap. A repeat with the same identity has no second effect. */
export interface PromptIdentity {
  messageId: string;
  idempotencyKey: string;
}

export interface RuntimeModelOption {
  id: string;
  name: string;
  /** Efforts that the model takes. Empty when it has none to select. */
  efforts: string[];
  defaultEffort: string | null;
  speeds: ("normal" | "fast")[];
}

export interface RuntimeProviderOption {
  id: string;
  name: string;
  /** Empty when the provider selects the model by itself. */
  models: RuntimeModelOption[];
}

/** What a session of one computer can run now. */
export interface RuntimeOptions {
  providers: RuntimeProviderOption[];
}

/**
 * What the user can do with a session besides the conversation (Business Rule 18c). Every method
 * throws `ComputerApiError`. A method that returns a summary returns the state after the action.
 */
export interface SessionActionsApi {
  rename(ref: SessionRef, name: string): Promise<SessionSummary>;
  setPinned(ref: SessionRef, pinned: boolean): Promise<SessionSummary>;
  archive(ref: SessionRef, options?: ArchiveSessionOptions): Promise<SessionSummary>;
  unarchive(ref: SessionRef): Promise<SessionSummary>;
  /** Deletes the session and its history. The caller asks for confirmation and for biometrics. */
  remove(ref: SessionRef, options?: RemoveSessionOptions): Promise<void>;
  /** The sessions that `withChildren` includes. The list pages can leave some of them out. */
  descendants(ref: SessionRef): Promise<SessionSummary[]>;

  /** Sets the session aside. `returnAt` is an ISO time. Without it, the user brings it back. */
  moveToLater(
    ref: SessionRef,
    options?: { reason?: string; returnAt?: string }
  ): Promise<SessionSummary>;
  resumeFromLater(ref: SessionRef, options?: { withChildren?: boolean }): Promise<SessionSummary>;

  unbindWorktree(ref: SessionRef, expectedWorktreeId: string): Promise<SessionSummary>;

  /** Starts a new session from this one, up to `messageId` or to its end. */
  fork(
    ref: SessionRef,
    input: { messageId?: string; name?: string; idempotencyKey: string }
  ): Promise<SessionRef>;

  /** Every label and group of the computer that is not archived. */
  labelCatalog(computerId: string): Promise<SessionLabelCatalog>;
  /**
   * Labels belong to the top session of a tree. For another session the computer answers with the
   * code `session_label_root_required`.
   */
  labels(ref: SessionRef): Promise<SessionLabels>;
  /** Takes the revisions of `labels`. The computer refuses a change over newer labels. */
  changeLabels(ref: SessionRef, change: SessionLabelChange): Promise<SessionLabels>;

  /** `queueEntryId` is the `id` of a `QueuedInput`, not its message ID. */
  replaceQueued(
    ref: SessionRef,
    queueEntryId: string,
    text: string,
    identity: PromptIdentity
  ): Promise<QueuedInput>;
  /** Sends a queued message into the running turn. `expectedTurnId` refuses any other turn. */
  steerQueued(
    ref: SessionRef,
    queueEntryId: string,
    text: string,
    identity: PromptIdentity,
    options?: { expectedTurnId?: string }
  ): Promise<SendPromptResult>;
  removeQueued(ref: SessionRef, queueEntryId: string): Promise<void>;

  /** The providers that a session can use now (`GET /api/mobile/runtime-options`). */
  runtimeOptions(computerId: string): Promise<RuntimeOptions>;
  /**
   * Selects what the next messages run. `expectedRevision` is `runtime.selection_revision` of the
   * summary that the user saw.
   */
  setRuntime(
    ref: SessionRef,
    selection: RuntimeIdentity,
    expectedRevision: number
  ): Promise<SessionSummary>;
  /** Removes the saved selection. The next message runs what the session used last. */
  clearRuntime(ref: SessionRef, expectedRevision: number): Promise<SessionSummary>;

  /** The changed files of the working copy. Never store them on the phone (Business Rule 35). */
  changes(ref: SessionRef): Promise<SessionChanges>;
  /**
   * The diffs of some files of `changes`, at its `revision`. The code `changes_stale` means that
   * the working copy moved after that read: read `changes` again.
   */
  changePatches(
    ref: SessionRef,
    revision: string,
    files: readonly Pick<SessionChangeFile, "path" | "old_path">[]
  ): Promise<SessionChangePatch[]>;

  /** Tokens, cost, and context of the session. */
  usage(ref: SessionRef): Promise<SessionUsage>;
}
