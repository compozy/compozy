import type { HeaderProps } from "./header";
import {
  linkedWork,
  worktreeBlocked,
  type Example,
} from "@/systems/session/mocks/session-header-fixtures";
export function hasSessionSignals(active: Example) {
  return Boolean(
    active.move ||
    active.archived ||
    active.unrestricted ||
    active.worktree ||
    (active.stream && !active.computerOffline) ||
    active.agentMode ||
    active.superseded
  );
}

export function showInlineWork({ active, phone, links, viewer }: HeaderProps) {
  if (phone || active.computerOffline || worktreeBlocked(active)) return false;
  return active.id === "linked" ? links.items.length > 0 || !viewer : Boolean(linkedWork(active));
}
