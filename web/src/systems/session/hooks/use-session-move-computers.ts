import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { accountStatusOptions } from "@/systems/account";
import {
  computerIconKind,
  normalizeComputerPlatform,
  normalizeComputerStatus,
  remoteStatusOptions,
  useComputers,
} from "@/systems/computers";

import type { ComputerPayload, ComputerStatus } from "@/systems/computers/types";

import type { SessionMoveComputerMark } from "../lib/session-move-preflight-view";
import { sessionMoveEntry, type SessionMoveEntry } from "../lib/session-move-state";
import type { SessionMoveComputer } from "../lib/session-move-view";

const FALLBACK_MARK: SessionMoveComputerMark = { platform: "linux_x86_64", iconKind: "linux" };

export interface SessionMoveComputers {
  /** This computer by its account id; empty while it is not linked. */
  localId: string;
  /** The other computers of the account. */
  linked: readonly ComputerPayload[];
  /** The registry answered, so an empty `linked` means that the account has no other computer. */
  listed: boolean;
  /** The mark of a computer by its account id; this computer's own id gives its local mark. */
  mark: (computerId: string) => SessionMoveComputerMark;
  /** A computer id from the move wire, as this client scopes it: this computer is `local`. */
  scope: (computerId: string) => ComputerId;
  /** A session's computer as the move surfaces name it. */
  computer: (computerId: ComputerId, fallbackName?: string) => SessionMoveComputer;
  /** A computer the transcript names without an id (move markers), marked when the registry knows it. */
  named: (name: string) => SessionMoveComputer;
  /** A computer's link status by its account id; `unlinked` when the account no longer lists it. */
  status: (computerId: string) => ComputerStatus | "unlinked";
  /** What "Continue on another computer…" opens, or null while the account state loads. */
  entry: SessionMoveEntry | null;
}

/**
 * The computer registry facts the move surfaces need: marks, this computer's account id, and the
 * Pro and link state behind `sessionMoveEntry` (`_uiux.md` S11). A browser on a hosted route
 * reads none of them: it never starts a move.
 */
export function useSessionMoveComputers(enabled = true): SessionMoveComputers {
  const locale = useLocale();

  const readable = enabled && !isHostedBrowserMode();
  const registry = useComputers({ enabled: readable, passive: true });
  const remote = useQuery(remoteStatusOptions(readable));
  const account = useQuery(accountStatusOptions(readable));
  const localId = remote.data?.computer_id?.trim() ?? "";
  const localMark: SessionMoveComputerMark = {
    platform: registry.localView.platform,
    iconKind: registry.localView.iconKind,
  };
  const localName = remote.data?.name?.trim() || m.session_actions_this_computer({}, { locale });
  const mark = (computerId: string): SessionMoveComputerMark => {
    if (computerId === LOCAL_COMPUTER_ID || (localId !== "" && computerId === localId)) {
      return localMark;
    }
    const known = registry.computers.find(computer => computer.id === computerId);
    if (!known) return FALLBACK_MARK;
    return {
      platform: normalizeComputerPlatform(known.platform),
      iconKind: computerIconKind(known),
    };
  };
  const scope = (computerId: string): ComputerId =>
    localId !== "" && computerId === localId ? LOCAL_COMPUTER_ID : computerId;
  const computer = (computerId: ComputerId, fallbackName = ""): SessionMoveComputer => {
    const remoteComputer = isRemoteComputerId(computerId)
      ? registry.computers.find(entry => entry.id === computerId)
      : undefined;
    const name = isRemoteComputerId(computerId)
      ? remoteComputer?.name || fallbackName || computerId
      : fallbackName || localName;
    return { name, ...mark(computerId) };
  };
  const named = (name: string): SessionMoveComputer => {
    if (name === localName) return { name, ...localMark };
    const known = registry.computers.find(entry => entry.name === name);
    return { name, ...(known ? mark(known.id) : FALLBACK_MARK) };
  };
  const status = (computerId: string): ComputerStatus | "unlinked" => {
    if (computerId === LOCAL_COMPUTER_ID || (localId !== "" && computerId === localId)) {
      return "connected";
    }
    const known = registry.computers.find(entry => entry.id === computerId);
    // The registry has not loaded yet: do not call a computer unlinked on an empty list.
    if (!known) return registry.computers.length === 0 ? "connecting" : "unlinked";
    return normalizeComputerStatus(known.status);
  };
  const entry =
    account.data && remote.data
      ? sessionMoveEntry({ pro: account.data.plan === "pro", linked: localId !== "" })
      : null;
  return {
    localId,
    linked: registry.computers,
    listed: registry.data !== undefined,
    mark,
    scope,
    computer,
    named,
    status,
    entry,
  };
}
