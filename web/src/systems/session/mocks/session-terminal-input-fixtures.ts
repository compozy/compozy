/** Terminal requests of one conversation, shared by the stories and the tests of the card. */
import {
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  CONFIRMATION_REQUEST,
  DETECTED_PASSWORD_REQUEST,
  PASSWORD_REQUEST,
} from "@/systems/terminal/mocks/terminal-fixtures";

import type { SessionTerminalInput, SessionTerminalInputNote } from "../lib/session-terminal-input";

/** One minute after the first request, so a capture reads the same on any day. */
export const TERMINAL_INPUT_NOW = Date.parse(PASSWORD_REQUEST.requested_at) + 60_000;

const sudo: SessionTerminalInput = {
  request: DETECTED_PASSWORD_REQUEST,
  program: AGENT_SUDO_TERMINAL.foreground?.command,
  state: { kind: "waiting" },
};

const staging: SessionTerminalInput = {
  request: PASSWORD_REQUEST,
  program: "psql",
  state: { kind: "waiting" },
};

const confirmation: SessionTerminalInput = {
  request: {
    ...CONFIRMATION_REQUEST,
    terminal_id: AGENT_RUNNING_TERMINAL.id,
    requested_at: PASSWORD_REQUEST.requested_at,
  },
  state: { kind: "waiting" },
};

function ended(note: SessionTerminalInputNote): SessionTerminalInput {
  return {
    ...sudo,
    request: { ...sudo.request, id: `${sudo.request.id}-${note}` },
    state: { kind: "settled", note },
  };
}

export const SESSION_TERMINAL_INPUT_STATES = {
  password: [sudo],
  agent: [staging],
  question: [confirmation],
  unnamed: [{ ...sudo, program: undefined }],
  sending: [{ ...sudo, state: { kind: "sending" } }],
  two: [sudo, staging],
  many: [sudo, staging, confirmation],
  sent: [ended("sent")],
  retry: [
    ended("sent"),
    { ...sudo, request: { ...sudo.request, id: "req-5d03", prompt_excerpt: "Sorry, try again." } },
  ],
  ended: [
    ended("sent"),
    ended("refused"),
    ended("answered"),
    ended("superseded"),
    ended("expired"),
  ],
} satisfies Record<string, readonly SessionTerminalInput[]>;
