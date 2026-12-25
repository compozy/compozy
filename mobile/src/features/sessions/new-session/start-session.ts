import { createPromptSend } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_new_session";

import { isSuspended, toComputerApiError } from "@/data/api-error";
import type {
  SessionAgentOption,
  SessionProjectOption,
  SessionRef,
  SessionsApi,
} from "@/data/sessions";

import type { OptionList } from "./new-session-sheet";
import type { AttemptStorage, StartAttempt } from "./start-attempt";

export interface StartInput {
  computerId: string;
  projectId: string;
  agentName: string;
  prompt: string;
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

/**
 * Creates a session and sends its first prompt (US-016.AC-1). An answer can get lost, and the prompt
 * can fail after the session exists. The next attempt then uses the same session, and the same
 * prompt if it did not change.
 */
export class SessionStarter {
  private attempt: StartAttempt | null = null;

  constructor(
    private readonly api: SessionsApi,
    private readonly createId: () => string,
    private readonly stored: AttemptStorage
  ) {}

  async start(input: StartInput): Promise<SessionRef> {
    const attempt = this.attemptFor(input);
    this.keep(attempt);
    const ref = attempt.ref ?? (await this.create(input, attempt.key));
    if (!attempt.ref) this.keep({ ...attempt, ref });
    try {
      await this.api.sendPrompt(ref, attempt.send);
    } catch (cause) {
      // The session of an earlier attempt can be gone from the computer. This start needs a new one.
      if (!attempt.ref || toComputerApiError(cause).status !== 404) throw cause;
      this.forget(attempt.key);
      return this.start(input);
    }
    this.forget(attempt.key);
    return ref;
  }

  private attemptFor({ computerId, projectId, agentName, prompt }: StartInput): StartAttempt {
    const choice = JSON.stringify([computerId, projectId, agentName]);
    const text = prompt.trim();
    const open = this.attempt?.choice === choice ? this.attempt : this.stored.find(choice, text);
    if (open?.send.text === text) return open;
    const send = createPromptSend({ text }, this.createId);
    if (open) return { ...open, send };
    return { choice, key: this.createId(), ref: null, send, startedAt: Date.now() };
  }

  private async create({ computerId, projectId, agentName }: StartInput, idempotencyKey: string) {
    const input = { workspaceId: projectId, agentName, idempotencyKey };
    const session = await this.api.create(computerId, input);
    return { computerId, workspaceId: session.workspace_id, sessionId: session.id };
  }

  private keep(attempt: StartAttempt) {
    this.attempt = attempt;
    this.stored.save(attempt);
  }

  private forget(key: string) {
    this.attempt = null;
    this.stored.remove(key);
  }
}

const SIGNED_OUT_CODES = new Set(["provider_not_authenticated", "provider_auth_required"]);

/** Why a start failed. It has no words, because the hook keeps it. */
export type NewSessionError =
  /** The computer's own reason stays in its language. Null when it sent none. */
  | { kind: "failed"; computerName: string; reason: string | null }
  /** The provider says that it needs a sign-in on the computer. */
  | { kind: "signed_out"; computerName: string; reason: string | null };

/** Null when the app went to the background, which is no failure. */
export function startSessionError(cause: unknown, computerName: string): NewSessionError | null {
  if (isSuspended(cause)) return null;
  const error = toComputerApiError(cause);
  if (error.code !== null && SIGNED_OUT_CODES.has(error.code)) {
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
  if (kind === "signed_out") {
    return {
      title: reason ?? failed,
      detail: m.mobile_new_session_sign_in_on({ computer: computerName }, { locale }),
    };
  }
  return { title: failed, detail: reason };
}
