import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { Minus, Plus, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { sideChatTitle } from "../../lib/session-side";
import { SessionSideActionsMenu } from "./session-side-actions-menu";
import { SessionSideClosedPopover } from "./session-side-closed-popover";
import type { SessionSideHeaderModel } from "./session-side-header-model";
import { SessionSideRenameInput } from "./session-side-rename-input";
import { SessionSideSwitcher } from "./session-side-switcher";

/** An icon-only header action with its tooltip. */
export function SessionSideHeaderButton({
  label,
  tooltip = label,
  testId,
  onClick,
  disabled = false,
  children,
}: {
  label: string;
  tooltip?: string;
  testId: string;
  onClick: () => void;
  disabled?: boolean;
  children: ReactNode;
}) {
  return (
    // Keyboard focus opens the tooltip, and its Escape handler stops the event at the trigger.
    // Escape belongs to the panel too (rename, drill-in, then hide), so it closes the tooltip and
    // still reaches the drawer.
    <Tooltip
      onOpenChange={(open, details) => {
        if (!open && details.reason === "escape-key") details.allowPropagation();
      }}
    >
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            data-testid={testId}
            disabled={disabled}
            onClick={onClick}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent>{tooltip}</TooltipContent>
    </Tooltip>
  );
}

/**
 * The panel's one header row (`min-h-11`), shared by the side chat header and the subagent
 * drill-in: its content, then Hide (`Minus`, ⌘⌥S).
 */
export function SessionSideHeaderRow({
  children,
  onHide,
  testId = "side-chat-header",
}: {
  children: ReactNode;
  onHide: () => void;
  testId?: string;
}) {
  const locale = useLocale();

  return (
    <header
      className="flex min-h-11 shrink-0 items-center gap-0.5 border-b border-line-soft bg-canvas px-3 py-2"
      data-testid={testId}
    >
      {children}
      <SessionSideHeaderButton
        label={sideMessages.composer_states_side_hide({}, { locale })}
        onClick={onHide}
        testId="side-chat-hide"
        tooltip={`${sideMessages.composer_states_side_hide({}, { locale })} · ⌘⌥S`}
      >
        <Minus aria-hidden="true" className="size-4" />
      </SessionSideHeaderButton>
    </header>
  );
}

function DraftActions({ model }: { model: SessionSideHeaderModel }) {
  const locale = useLocale();

  const { current, onDiscardDraft } = model;
  return (
    <>
      {current?.kind === "draft" && onDiscardDraft ? (
        <SessionSideHeaderButton
          label={sideMessages.composer_states_side_discard_draft({}, { locale })}
          onClick={() => onDiscardDraft(current.draft.id)}
          testId="side-chat-discard-draft"
        >
          <X aria-hidden="true" className="size-4" />
        </SessionSideHeaderButton>
      ) : null}
      <SessionSideHeaderButton
        label={sideMessages.composer_states_new_side_chat({}, { locale })}
        onClick={model.onNew}
        testId="side-chat-new"
      >
        <Plus aria-hidden="true" className="size-4" />
      </SessionSideHeaderButton>
    </>
  );
}

/**
 * The side chat panel header (`_uiux.md` S1, approved proto): one row with the conversation
 * switcher (or the inline rename input in its place), the side chat's `…` actions or a draft's
 * discard, New side chat, Closed side chats, and Hide. Pure: the drawer host binds the model.
 */
export function SessionSideHeader({ model }: { model: SessionSideHeaderModel }) {
  const locale = useLocale();

  const side = model.current?.kind === "side" ? model.current.side : null;
  const renaming = Boolean(side && model.renaming && !model.readOnly);
  return (
    <SessionSideHeaderRow onHide={model.onHide}>
      <div className="mr-2 flex min-w-0 flex-1 items-center">
        {side && renaming ? (
          <SessionSideRenameInput
            initialValue={sideChatTitle(side, locale)}
            key={side.id}
            onCancel={model.onRenameCancel}
            onCommit={title => model.onRenameCommit(side.id, title)}
          />
        ) : (
          <SessionSideSwitcher model={model} />
        )}
      </div>
      {side && !renaming && !model.readOnly ? (
        <SessionSideActionsMenu model={model} side={side} />
      ) : null}
      {model.readOnly ? null : <DraftActions model={model} />}
      <SessionSideClosedPopover
        closed={model.closed}
        onRetry={model.onClosedRetry}
        status={model.closedStatus}
        onDelete={model.onDelete}
        onOpenChange={model.onClosedOpenChange}
        onReopen={model.onReopen}
        open={model.closedOpen}
        readOnly={model.readOnly}
      />
    </SessionSideHeaderRow>
  );
}
