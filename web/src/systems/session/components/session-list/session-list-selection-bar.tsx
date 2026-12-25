import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Tag, Trash2, X } from "@compozy/ui/icons";

import {
  Button,
  Checkbox,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  Kbd,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  TopbarOverflowIcon,
} from "@compozy/ui";

import { isSingular } from "@/lib/plural";
import { cn } from "@/lib/utils";

import {
  selectionMembersLabel,
  type SessionSelectionVerbs,
} from "../../lib/session-selection-verbs";
import { SESSION_LIST_BAR_CLASS } from "../../lib/session-list-bar-class";
import { SessionSelectionMenuItems } from "./session-list-selection-menu";

interface SessionListSelectionBarProps {
  verbs: SessionSelectionVerbs;
  hiddenByFilter: number;
  allSelected: boolean;
  onSelectAll: () => void;
  onClear: () => void;
  testIdPrefix: string;
  /** The board's bar sits in the window head, so it drops the list strip's own padding. */
  className?: string;
}

/** The selection owns these verbs in both session list hosts. */
export function SessionListSelectionBar({
  verbs,
  hiddenByFilter,
  allSelected,
  onSelectAll,
  onClear,
  testIdPrefix,
  className,
}: SessionListSelectionBarProps) {
  const locale = useLocale();

  const { count, disabled, onDelete } = verbs;
  const allLabel = allSelected
    ? m.session_sidebar_clear_selection({}, { locale })
    : m.session_sidebar_select_all({}, { locale });
  const deleteLabel = m.session_sidebar_delete_value(
    { value: selectionMembersLabel(count, verbs.subagents?.count, locale) },
    { locale }
  );
  return (
    <div
      role="toolbar"
      aria-label={m.session_sidebar_selected_sessions({}, { locale })}
      className={cn(SESSION_LIST_BAR_CLASS, className)}
      data-testid={`${testIdPrefix}-selection-bar`}
    >
      <Tooltip>
        <TooltipTrigger
          render={
            <Checkbox
              className="ml-0.5"
              aria-label={allLabel}
              checked={allSelected}
              indeterminate={!allSelected}
              onCheckedChange={allSelected ? onClear : onSelectAll}
              data-testid={`${testIdPrefix}-selection-all`}
            />
          }
        />
        <TooltipContent>{allLabel}</TooltipContent>
      </Tooltip>
      <span
        className="ml-1.5 min-w-0 text-small-body font-medium text-fg tabular-nums"
        data-testid={`${testIdPrefix}-selection-count`}
      >
        {isSingular(count, locale)
          ? m.session_sidebar_selected_count_one({ count }, { locale })
          : m.session_sidebar_selected_count_other({ count }, { locale })}
        {hiddenByFilter > 0 ? (
          <span className="ml-1 inline-block whitespace-nowrap text-micro font-normal text-subtle">
            ·{" "}
            {isSingular(hiddenByFilter, locale)
              ? m.session_sidebar_hidden_count_one({ count: hiddenByFilter }, { locale })
              : m.session_sidebar_hidden_count_other({ count: hiddenByFilter }, { locale })}
          </span>
        ) : null}
      </span>
      <span className="min-w-0 flex-1" />
      {(verbs.labelable ?? 0) > 0 && verbs.onLabels ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={m.session_sidebar_edit_labels_for_value(
                  { value: selectionMembersLabel(verbs.labelable ?? 0, undefined, locale) },
                  { locale }
                )}
                disabled={disabled}
                onClick={verbs.onLabels}
                className="shrink-0"
                data-testid={`${testIdPrefix}-selection-labels`}
              >
                <Tag className="size-3.5" />
              </Button>
            }
          />
          <TooltipContent>{m.session_sidebar_labels_2({}, { locale })}</TooltipContent>
        </Tooltip>
      ) : null}
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={deleteLabel}
              disabled={disabled || !onDelete}
              onClick={onDelete}
              className="shrink-0 hover:bg-destructive-tint hover:text-destructive focus-visible:bg-destructive-tint focus-visible:text-destructive"
              data-testid={`${testIdPrefix}-selection-delete`}
            >
              <Trash2 className="size-3.5" />
            </Button>
          }
        />
        <TooltipContent>{deleteLabel}</TooltipContent>
      </Tooltip>
      <DropdownMenu>
        <Tooltip>
          <TooltipTrigger
            render={
              <DropdownMenuTrigger
                aria-label={m.session_sidebar_more_actions({}, { locale })}
                aria-haspopup="menu"
                data-testid={`${testIdPrefix}-selection-more`}
                render={
                  <Button variant="ghost" size="icon-sm" className="shrink-0" disabled={disabled} />
                }
              >
                <TopbarOverflowIcon aria-hidden="true" />
              </DropdownMenuTrigger>
            }
          />
          <TooltipContent>{m.session_sidebar_more_actions({}, { locale })}</TooltipContent>
        </Tooltip>
        <DropdownMenuContent align="end" className="w-auto min-w-56">
          <SessionSelectionMenuItems
            verbs={verbs}
            kind="dropdown"
            testId={`${testIdPrefix}-selection`}
          />
        </DropdownMenuContent>
      </DropdownMenu>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={m.session_sidebar_done({}, { locale })}
              className="shrink-0"
              onClick={onClear}
              data-testid={`${testIdPrefix}-selection-done`}
            >
              <X className="size-3.5" />
            </Button>
          }
        />
        <TooltipContent>
          {m.session_sidebar_done({}, { locale })} <Kbd>esc</Kbd>
        </TooltipContent>
      </Tooltip>
    </div>
  );
}
