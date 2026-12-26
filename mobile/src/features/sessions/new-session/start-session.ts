import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_new_session";

import { isSuspended, providerNeedsLogin, toComputerApiError } from "@/data/api-error";
import type {
  SessionAgentOption,
  SessionProjectOption,
  SessionRef,
  SessionsApi,
} from "@/data/sessions";

import type { OptionList } from "./new-session-sheet";
import type { AttemptStorage } from "./start-attempt";

export interface StartInput {
  computerId: string;
  projectId: string;
  agentName: string;
}

function firstKnown<Option>(
  items: readonly Option[],
  wanted: readonly (string | null)[],
  keyOf: (item: Option) => string
): Option | undefined {
  const byKey = new Map(items.map(item => [keyOf(item), item]));
  for (const key of wanted) {
    const item = key === null ? undefined : byKey.get(key);
    if (item) return item;
  }
  return undefined;
}

/** The first wanted project that the computer has, then its last used project. */
export function chooseProject(
  projects: OptionList<SessionProjectOption>,
  wanted: readonly (string | null)[]
): SessionProjectOption | undefined {
  if (projects.status !== "ready") return undefined;
  return firstKnown(projects.items, wanted, ({ id }) => id) ?? projects.items[0];
}

/** The first wanted agent that the project has, then the default agent of the project. */
export function chooseAgent(
  agents: OptionList<SessionAgentOption>,
  wanted: readonly (string | null)[]
): SessionAgentOption | undefined {
  if (agents.status !== "ready") return undefined;
  const { items } = agents;
  return (
    firstKnown(items, wanted, ({ name }) => name) ??
    items.find(({ isDefault }) => isDefault) ??
    items[0]
  );
}

/** A retry uses the same creation key even after the user closes the sheet. */
export class SessionStarter {
  constructor(
    private readonly api: Pick<SessionsApi, "create" | "get">,
    private readonly createId: () => string,
    private readonly stored: AttemptStorage
  ) {}

  async start({ computerId, projectId, agentName }: StartInput): Promise<SessionRef> {
    const choice = JSON.stringify([computerId, projectId, agentName]);
    const saved = this.stored.find(choice);
    if (
      saved?.ref &&
      saved.ref.computerId === computerId &&
      saved.ref.workspaceId === projectId &&
      saved.ref.sessionId
    ) {
      try {
        await this.api.get(saved.ref);
        this.stored.finish(saved.key, saved.ref);
        return saved.ref;
      } catch (cause) {
        if (toComputerApiError(cause).status !== 404) throw cause;
        // The session from the old app no longer exists. Its key still names that session.
      }
    }
    const attempt =
      saved && !saved.ref ? saved : { choice, key: this.createId(), startedAt: Date.now() };
    this.stored.save(attempt);
    const session = await this.api.create(computerId, {
      workspaceId: projectId,
      agentName,
      idempotencyKey: attempt.key,
    });
    const ref = { computerId, workspaceId: session.workspace_id, sessionId: session.id };
    this.stored.finish(attempt.key, ref);
    return ref;
  }
}

/** Why a start failed. It has no words, because the hook keeps it. */
export type NewSessionError =
  /** The computer's own reason stays in its language. Null when it sent none. */
  | { kind: "failed"; computerName: string; reason: string | null }
  | { kind: "choice_gone"; computerName: string; reason: null }
  /** The provider says that it needs a sign-in on the computer. */
  | { kind: "signed_out"; computerName: string; reason: string | null };

/** Null when the app went to the background, which is no failure. */
export function startSessionError(cause: unknown, computerName: string): NewSessionError | null {
  if (isSuspended(cause)) return null;
  const error = toComputerApiError(cause);
  if (
    error.code === "field_not_allowed_for_device_kind" ||
    error.code === "workspace_not_found" ||
    error.code === "agent_not_found"
  ) {
    return { kind: "choice_gone", computerName, reason: null };
  }
  if (providerNeedsLogin(error.code)) {
    return { kind: "signed_out", computerName, reason: error.reason };
  }
  return { kind: "failed", computerName, reason: error.reason };
}

/** The provider's text leads when it says what to do. The app can't translate it. */
export function newSessionErrorText(
  { kind, computerName, reason }: NewSessionError,
  locale: Locale
) {
  const failed = m.mobile_new_session_start_failed({ computer: computerName }, { locale });
  if (kind === "choice_gone") {
    return { title: failed, detail: m.mobile_new_session_choice_gone({}, { locale }) };
  }
  if (kind === "signed_out") {
    return {
      title: reason ?? failed,
      detail: m.mobile_new_session_sign_in_on({ computer: computerName }, { locale }),
    };
  }
  return { title: failed, detail: reason };
}
