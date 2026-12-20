import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { blockAction } from "../../lib/panel-actions";
import type { PanelBlock } from "../../types";
import { PanelActionButton, PanelActionMenu } from "./panel-action-button";

/** `action`: one button with an optional description; the host draws its confirmation. */
export function ActionBlock({ block }: { block: PanelBlock }) {
  const action = blockAction(block);
  if (!action) return null;
  if (!block.text) {
    return (
      <div className="flex min-w-0" data-slot="panel-action-block">
        <PanelActionButton action={action} />
      </div>
    );
  }
  return (
    <div
      className="flex min-w-0 items-center justify-between gap-3 border-b border-line-soft pb-2 last:border-b-0 last:pb-0"
      data-slot="panel-action-block"
    >
      <p className="m-0 min-w-0 flex-1 text-meta leading-snug text-fg">{block.text}</p>
      <PanelActionButton action={action} className="shrink-0 items-end" />
    </div>
  );
}

/** `menu`: a dropdown of actions, from `menu` or from one inline binding. */
export function MenuBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const inline = blockAction(block);
  const items = block.menu && block.menu.length > 0 ? block.menu : inline ? [inline] : [];
  return (
    <div className="flex min-w-0" data-slot="panel-menu-block">
      <PanelActionMenu
        items={items}
        label={block.label ?? block.title ?? m.panels_actions({}, { locale })}
      />
    </div>
  );
}
