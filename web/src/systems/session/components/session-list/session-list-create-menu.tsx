import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { FolderPlus, MessageSquarePlus, Plus, UserPlus } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Icon,
  cn,
} from "@compozy/ui";

export interface SessionListCreateMenuProps {
  onNewSession: () => void;
  /** Present where folders apply; turns (+) into a New session / New folder menu. */
  onNewFolder?: () => void;
  /** Why folders cannot be added here; shows New folder disabled with the reason. */
  newFolderUnavailable?: string | null;
  /** Adds the Add always-on agent item; its overlay may ask where the agent lives first. */
  onAddAlwaysOn?: () => void;
  /** Rendered over the `+`: the picker that item opens. */
  overlay?: ReactNode;
  /** The folder item's name where it makes a specific kind of folder. */
  folderLabel?: string;
  /** Accessible name of the single-action button and of the menu trigger. */
  label?: { session: string; menu: string };
  variant?: "secondary" | "quiet";
  size?: "icon-sm" | "icon-xs";
  className?: string;
  /** `<id>-new-session` / `<id>-new` / `<id>-new-folder`. */
  testId: string;
}

const DEFAULT_LABEL = (locale: Locale) => ({
  get session() {
    return m.session_sidebar_new_session({}, { locale });
  },
  get menu() {
    return m.session_sidebar_new_session_or_folder({}, { locale });
  },
});

/**
 * A session list's create control. Secondary, not the inverted primary: the
 * composer's send owns that (P4). Where folders apply — or where they do not and
 * the operator should learn why — it opens a menu; elsewhere it creates a
 * session directly.
 */
export function SessionListCreateMenu({
  onNewSession,
  onNewFolder,
  newFolderUnavailable,
  onAddAlwaysOn,
  overlay,
  folderLabel: providedFolderLabel,
  label: providedLabel,
  variant = "secondary",
  size = "icon-sm",
  className,
  testId,
}: SessionListCreateMenuProps) {
  const locale = useLocale();
  const folderLabel = providedFolderLabel ?? m.session_sidebar_new_folder({}, { locale });
  const label = providedLabel ?? DEFAULT_LABEL(locale);

  if (!onNewFolder && !newFolderUnavailable && !onAddAlwaysOn) {
    return (
      <Button
        type="button"
        variant={variant}
        size={size}
        className={cn("shrink-0", className)}
        aria-label={label.session}
        data-testid={`${testId}-new-session`}
        onClick={onNewSession}
      >
        <Icon as={Plus} size="sm" />
      </Button>
    );
  }
  return (
    <span className="relative inline-flex shrink-0">
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={label.menu}
          data-testid={`${testId}-new`}
          render={
            <Button
              type="button"
              variant={variant}
              size={size}
              className={cn("shrink-0", className)}
            />
          }
        >
          <Icon as={Plus} size="sm" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-52">
          <DropdownMenuItem data-testid={`${testId}-new-session`} onClick={() => onNewSession()}>
            <Icon as={MessageSquarePlus} size="sm" />
            {m.session_sidebar_new_session({}, { locale })}
          </DropdownMenuItem>
          {onNewFolder || newFolderUnavailable ? (
            <DropdownMenuItem
              data-testid={`${testId}-new-folder`}
              disabled={!onNewFolder}
              onClick={onNewFolder}
            >
              <Icon as={FolderPlus} size="sm" />
              {onNewFolder ? (
                folderLabel
              ) : (
                <span className="flex min-w-0 flex-col">
                  {folderLabel}
                  <span
                    className="text-micro text-subtle"
                    data-testid={`${testId}-new-folder-unavailable`}
                  >
                    {newFolderUnavailable}
                  </span>
                </span>
              )}
            </DropdownMenuItem>
          ) : null}
          {onAddAlwaysOn ? (
            <DropdownMenuItem data-testid={`${testId}-add-always-on`} onClick={onAddAlwaysOn}>
              <Icon as={UserPlus} size="sm" />
              <span className="flex flex-col">
                {m.session_sidebar_add_always_on_agent({}, { locale })}
                <span className="text-eyebrow text-subtle">
                  {m.session_sidebar_stays_here_and_checks_in_on_its_own({}, { locale })}
                </span>
              </span>
            </DropdownMenuItem>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      {overlay}
    </span>
  );
}
