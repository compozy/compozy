import { createPromptSend, type PromptSend } from "@compozy/client-core";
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

interface CreatedSession {
  ref: SessionRef;
  choice: string;
  send: PromptSend | null;
}

/**
 * Creates a session and sends its first prompt (US-016.AC-1). When the prompt fails after the
 * session exists, the next attempt uses the same session, and the same prompt if it did not change.
 */
export class SessionStarter {
  private created: CreatedSession | null = null;

  constructor(
    private readonly api: SessionsApi,
    private readonly createId: () => string
  ) {}

  async start({ computerId, projectId, agentName, prompt }: StartInput): Promise<SessionRef> {
    const choice = JSON.stringify([computerId, projectId, agentName]);
    if (this.created?.choice !== choice) {
      const session = await this.api.create(computerId, { workspaceId: projectId, agentName });
      const ref = { computerId, workspaceId: session.workspace_id, sessionId: session.id };
      this.created = { ref, choice, send: null };
    }
    const { created } = this;
    const text = prompt.trim();
    if (created.send?.text !== text) created.send = createPromptSend({ text }, this.createId);
    await this.api.sendPrompt(created.ref, created.send);
    this.created = null;
    return created.ref;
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
