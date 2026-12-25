import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Input, cn, isImeKey } from "@compozy/ui";

import type { WindowManagerLayoutDesktop } from "../../lib/window-manager-layout-types";

interface LayoutDesktopTabsProps {
  desktops: readonly WindowManagerLayoutDesktop[];
  activeIndex: number;
  onSelect: (index: number) => void;
  onRename: (index: number, name: string) => void;
}

/**
 * Desktops are switched here and renamed here — but not created or removed:
 * those are semantic commands the workspace owns, not edits to a layout
 * document, and the strip says so rather than offering a button that would fail.
 */
export function LayoutDesktopTabs({
  desktops,
  activeIndex,
  onSelect,
  onRename,
}: LayoutDesktopTabsProps) {
  const locale = useLocale();

  const [renaming, setRenaming] = useState<number | null>(null);

  return (
    <div
      aria-label={m.settings_layout_desktops({}, { locale })}
      className="flex flex-wrap items-center gap-1 border-b border-line-soft px-2.5 py-2"
      data-testid="layout-desktop-tabs"
      role="tablist"
    >
      {desktops.map((desktop, index) => {
        const active = index === activeIndex;
        if (renaming === index) {
          return (
            <DesktopNameInput
              key={desktop.id}
              name={desktop.name}
              onCommit={name => {
                setRenaming(null);
                if (name !== desktop.name) onRename(index, name);
              }}
            />
          );
        }
        return (
          <button
            aria-selected={active}
            className={cn(
              "inline-flex h-control-compact items-center gap-1.5 rounded-pill px-2.5",
              "text-small-body font-medium text-muted-foreground transition-colors duration-base ease-out",
              "hover:bg-surface-2 hover:text-fg",
              "focus-visible:outline-none focus-visible:shadow-focus-ring",
              active && "bg-surface-2 text-fg"
            )}
            data-testid={`layout-desktop-tab-${desktop.id}`}
            key={desktop.id}
            role="tab"
            type="button"
            onClick={() => (active ? setRenaming(index) : onSelect(index))}
            onDoubleClick={() => setRenaming(index)}
          >
            <span className="font-mono text-badge text-faint">{index + 1}</span>
            <span className="truncate">{desktop.name}</span>
          </button>
        );
      })}
      <span className="flex-1" />
      <span className="text-form-hint text-faint">
        {m.settings_layout_desktops_are_created_and_removed_in_the_project({}, { locale })}
      </span>
    </div>
  );
}

/**
 * Uncontrolled on purpose: the field is mounted only while renaming and the name
 * it starts from is the one on screen, so mirroring the prop into state would
 * add a second copy of the truth for no gain.
 */
function DesktopNameInput({ name, onCommit }: { name: string; onCommit: (name: string) => void }) {
  const locale = useLocale();

  return (
    <Input
      aria-label={m.settings_layout_desktop_name({}, { locale })}
      autoFocus
      className="h-control-compact w-32"
      data-testid="layout-desktop-rename"
      defaultValue={name}
      onBlur={event => onCommit(event.target.value.trim() || name)}
      onKeyDown={event => {
        if (isImeKey(event)) return;
        if (event.key === "Enter") {
          event.preventDefault();
          event.currentTarget.blur();
        }
        if (event.key === "Escape") {
          event.preventDefault();
          onCommit(name);
        }
      }}
    />
  );
}
