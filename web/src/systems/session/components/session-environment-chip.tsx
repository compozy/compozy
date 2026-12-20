import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useState, type ReactNode } from "react";
import { FolderGit2Icon, FolderIcon, FolderPlusIcon } from "@compozy/ui/icons";

import {
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  InputGroupButton,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

export type SessionEnvironmentChipState = "root" | "worktree" | "new" | "pending" | "failed";

interface SessionEnvironmentChipProps {
  menu?: ReactNode;
  state: SessionEnvironmentChipState;
  label: string;
  /** Present only when the daemon says `/worktree` can run right now. */
  onFork?: () => void;
  /** Verbatim daemon reason for an unavailable fork. Never reworded here. */
  forkUnavailableReason?: string;
  /** Marks illustrative creation states in stories. */
  presentational?: boolean;
  /** Opens with the menu shown (prototypes and stories). */
  defaultMenuOpen?: boolean;
}

const ICON = {
  root: FolderIcon,
  worktree: FolderGit2Icon,
  new: FolderPlusIcon,
  pending: FolderPlusIcon,
  failed: FolderPlusIcon,
} as const;

function environmentAccessibleName(
  state: SessionEnvironmentChipState,
  label: string,
  hasMenu: boolean,
  unavailableReason: string | undefined,
  locale: Locale = getLocale()
) {
  const environment = `${state === "worktree" ? m.session_dialogs_worktree({}, { locale }) : m.session_dialogs_project({}, { locale })}: ${label}`;
  let action = "";
  if (hasMenu) action = m.session_dialogs_session_environment({}, { locale });
  else if (state === "root" || state === "worktree")
    action = m.session_dialogs_move_to_a_separate_copy_worktree({}, { locale });
  return `${environment}${action}${unavailableReason ? `. ${unavailableReason}` : ""}`;
}

/** Current execution environment, with optional environment actions. */
export function SessionEnvironmentChip({
  state,
  label,
  menu,
  onFork,
  forkUnavailableReason,
  presentational = false,
  defaultMenuOpen = false,
}: SessionEnvironmentChipProps) {
  const locale = useLocale();

  const [menuOpen, setMenuOpen] = useState(defaultMenuOpen);
  const Glyph = ICON[state];
  const forkAvailable = Boolean(onFork);
  const interactive = Boolean(menu) || forkAvailable;
  const accessibleName = environmentAccessibleName(
    state,
    label,
    Boolean(menu),
    forkUnavailableReason,
    locale
  );
  const toneClass = cn(
    state === "pending" && "border-dashed text-warning [&_svg]:text-warning",
    state === "failed" && "border-dashed text-destructive [&_svg]:text-destructive",
    state === "new" && "border-dashed"
  );

  const button = (
    <InputGroupButton
      aria-disabled={interactive ? undefined : true}
      aria-label={accessibleName}
      className={toneClass}
      data-binding={state === "root" ? "root" : "worktree"}
      data-fork={forkAvailable ? "available" : forkUnavailableReason ? "unavailable" : undefined}
      data-locked={menu ? undefined : ""}
      data-presentational={presentational ? "true" : undefined}
      data-slot="session-environment-chip"
      data-state={state}
      onClick={menu ? undefined : onFork}
      size="tool-icon"
      type="button"
    >
      <Glyph aria-hidden="true" />
    </InputGroupButton>
  );
  const triggerWithTooltip = (
    <Tooltip disabled={menuOpen}>
      <TooltipTrigger render={menu ? <DropdownMenuTrigger render={button} /> : button} />
      <TooltipContent>{accessibleName}</TooltipContent>
    </Tooltip>
  );
  return menu ? (
    <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
      {triggerWithTooltip}
      <DropdownMenuContent align="start">{menu}</DropdownMenuContent>
    </DropdownMenu>
  ) : (
    triggerWithTooltip
  );
}
