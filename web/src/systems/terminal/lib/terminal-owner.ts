import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";

import type { TerminalInfo } from "../types";

type TerminalOwner = NonNullable<TerminalInfo["owner"]>;

/** Who opened a terminal from another computer. For a device, only the computer name is set. */
export type TerminalRemoteOwner = NonNullable<TerminalOwner["remote"]>;

/**
 * The session of this computer that owns the terminal. An agent on another computer owns its
 * terminal from there, so its session is never one of these.
 */
export function terminalSessionOwner(
  terminal: Pick<TerminalInfo, "owner">
): TerminalOwner | undefined {
  const owner = terminal.owner;
  return owner && owner.opened_by !== "remote_agent" ? owner : undefined;
}

/** The agent on another computer that opened the terminal. The record can be empty. */
export function terminalRemoteOwner(
  terminal: Pick<TerminalInfo, "owner">
): TerminalRemoteOwner | undefined {
  const owner = terminal.owner;
  return owner?.opened_by === "remote_agent" ? (owner.remote ?? {}) : undefined;
}

export function terminalRemoteOwners(
  terminals: readonly TerminalInfo[]
): ReadonlyMap<string, TerminalRemoteOwner> {
  const owners = new Map<string, TerminalRemoteOwner>();
  for (const terminal of terminals) {
    const owner = terminalRemoteOwner(terminal);
    if (owner) owners.set(terminal.id, owner);
  }
  return owners;
}

function ownerComputer(owner: TerminalRemoteOwner, locale: Locale): string {
  return owner.computer_name?.trim() || m.terminal_another_computer({}, { locale });
}

/** "{agent} on {computer}", for a row that already says what the agent did. */
export function terminalRemoteAgentLabel(owner: TerminalRemoteOwner, locale: Locale): string {
  const agent = owner.agent_name?.trim() || m.terminal_an_agent({}, { locale });
  return m.terminal_agent_on_computer(
    { agent, computer: ownerComputer(owner, locale) },
    { locale }
  );
}

/** "Opened by {agent} on {computer}", for the head of the terminal. */
export function terminalOpenedByLabel(owner: TerminalRemoteOwner, locale: Locale): string {
  const agent = owner.agent_name?.trim();
  const computer = ownerComputer(owner, locale);
  return agent
    ? m.terminal_opened_by_agent_on_computer({ agent, computer }, { locale })
    : m.terminal_opened_by_an_agent_on_computer({ computer }, { locale });
}
