import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";

import { isSuspended, toComputerApiError, type ComputerApiError } from "@/data/api-error";
import type { RuntimeOptions } from "@/data/session-actions";
import { sessionRuntimeProjection } from "@/data/session-runtime";
import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import { actionFailureReason } from "../list/session-action-failure";
import { runtimeDraft, runtimeSelection, sameRuntime, type RuntimeDraft } from "./runtime-draft";

/** Why the sheet did not load or save. It has no words, because the store keeps it. */
export type RuntimeError =
  /** The selection changed on the computer first. */
  "conflict" | "unreachable" | "widens_permissions" | ComputerApiError;

export interface RuntimeState {
  status: "loading" | "error" | "ready";
  options: RuntimeOptions;
  /** What the next message runs without a change here. */
  current: RuntimeDraft | null;
  draft: RuntimeDraft | null;
  /** The session has a saved selection, so it can go back to what it used last. */
  canReset: boolean;
  saving: boolean;
  error: RuntimeError | null;
}

type RuntimeApi = Pick<SessionsApi, "get" | "runtimeOptions" | "setRuntime" | "clearRuntime">;

const FIRST: RuntimeState = {
  status: "loading",
  options: { providers: [] },
  current: null,
  draft: null,
  canReset: false,
  saving: false,
  error: null,
};

/** The change would drop a provider setting that limits what the session can do. */
const WIDENS_PERMISSIONS = "runtime_change_widens_permissions";

export function runtimeErrorText(error: RuntimeError, locale: Locale): string {
  switch (error) {
    case "conflict":
      return m.mobile_composer_runtime_conflict({}, { locale });
    case "unreachable":
      return m.mobile_composer_runtime_unreachable({}, { locale });
    case "widens_permissions":
      return m.mobile_composer_runtime_widens_permissions({}, { locale });
    default:
      return actionFailureReason(error, locale);
  }
}

function savedState({ runtime }: SessionSummary) {
  const projection = sessionRuntimeProjection(runtime);
  const current = runtimeDraft(projection.next ?? projection.current);
  return { current, draft: current, canReset: Boolean(runtime.selected) };
}

/** The runtime of one session while its sheet is open. The computer applies it to the next message. */
export class RuntimeStore {
  private state = FIRST;
  /** The computer refuses a change over a selection that this phone did not see. */
  private revision = 0;
  private readonly listeners = new Set<() => void>();

  constructor(
    private readonly api: RuntimeApi,
    private readonly ref: SessionRef
  ) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = () => this.state;

  load = async (): Promise<void> => {
    this.set(FIRST);
    try {
      const [summary, options] = await Promise.all([
        this.api.get(this.ref),
        this.api.runtimeOptions(this.ref.computerId),
      ]);
      this.revision = summary.runtime.selection_revision;
      this.set({ status: "ready", options, ...savedState(summary) });
    } catch (cause) {
      // An older computer refuses the options already, so its reason belongs here too.
      const error = isSuspended(cause) ? null : toComputerApiError(cause);
      this.set({ status: "error", error });
    }
  };

  change = (draft: RuntimeDraft) => this.set({ draft, error: null });

  /** True when the computer has the selection. */
  save = async (): Promise<boolean> => {
    const { draft, current } = this.state;
    if (!draft || sameRuntime(draft, current)) return false;
    return this.write(() => this.api.setRuntime(this.ref, runtimeSelection(draft), this.revision));
  };

  /** Removes the saved selection, so the session runs what it used last. */
  reset = (): Promise<boolean> => this.write(() => this.api.clearRuntime(this.ref, this.revision));

  private async write(request: () => Promise<SessionSummary>): Promise<boolean> {
    if (this.state.saving) return false;
    this.set({ saving: true, error: null });
    try {
      await request();
      this.set({ saving: false });
      return true;
    } catch (cause) {
      this.set({ error: await this.refusal(cause), saving: false });
      return false;
    }
  }

  /** Keep the user's draft unless the computer reports a different revision. */
  private async refusal(cause: unknown): Promise<RuntimeError | null> {
    if (isSuspended(cause)) return null;
    const error = toComputerApiError(cause);
    // A save can change the active session before persistence or the response fails.
    const uncertain = error.status === 0 || error.status >= 500;
    if ((uncertain || error.status === 409) && (await this.readRevision())) return "conflict";
    if (error.status === 0) return "unreachable";
    return error.code === WIDENS_PERMISSIONS ? "widens_permissions" : error;
  }

  private async readRevision(): Promise<boolean> {
    try {
      const summary = await this.api.get(this.ref);
      const moved = summary.runtime.selection_revision !== this.revision;
      this.revision = summary.runtime.selection_revision;
      if (moved) this.set(savedState(summary));
      return moved;
    } catch {
      return false;
    }
  }

  private set(change: Partial<RuntimeState>) {
    this.state = { ...this.state, ...change };
    for (const listener of this.listeners) listener();
  }
}
