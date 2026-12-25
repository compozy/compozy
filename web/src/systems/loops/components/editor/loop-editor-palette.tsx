import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useId, useState, type KeyboardEvent } from "react";

import {
  cn,
  Eyebrow,
  hasKeyModifier,
  isImeKey,
  KindIcon,
  SearchInput,
  type KindIconRegistry,
} from "@compozy/ui";

import {
  LOOP_CALL_TOOL_ICON,
  LOOP_NODE_KIND_ICONS,
  loopNodeClassIcon,
} from "../../lib/loop-node-kind-icons";
import {
  filterPaletteItems,
  LOOP_PALETTE,
  paletteKindKey,
  type PaletteItem,
} from "../../lib/loop-palette";

interface LoopEditorPaletteProps {
  onAddNode: (item: PaletteItem) => void;
  disabled?: boolean;
}

const LOOP_EDITOR_KIND_ICON_REGISTRY = {
  ...LOOP_NODE_KIND_ICONS,
  "": LOOP_CALL_TOOL_ICON,
} satisfies KindIconRegistry;

// Kinds are list rows, not boxes: space groups them and the hover plate marks
// the row under the pointer; the active option holds the selected plate.
const PALETTE_ITEM_CLASS = [
  "group flex items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors",
  "hover:bg-surface-2",
  "disabled:cursor-not-allowed disabled:opacity-60",
];

function optionId(listId: string, item: PaletteItem): string {
  return `${listId}-${item.kindLabel}`;
}

export function LoopEditorPalette({ onAddNode, disabled = false }: LoopEditorPaletteProps) {
  const locale = useLocale();

  const listId = useId();
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const groups: { label: string; items: PaletteItem[] }[] = [];
  for (const group of LOOP_PALETTE(locale)) {
    const items = filterPaletteItems(group.items, query);
    if (items.length > 0) groups.push({ label: group.label, items });
  }
  const matches = groups.flatMap(group => group.items);

  const activeItem = matches[Math.min(activeIndex, matches.length - 1)] ?? null;

  const addItem = (item: PaletteItem) => {
    if (disabled) return;
    onAddNode(item);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (isImeKey(event) || hasKeyModifier(event)) return;
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActiveIndex(index => Math.min(index + 1, Math.max(matches.length - 1, 0)));
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      setActiveIndex(index => Math.max(index - 1, 0));
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      if (activeItem) addItem(activeItem);
      return;
    }
    if (event.key === "Escape" && query !== "") {
      event.preventDefault();
      setQuery("");
      setActiveIndex(0);
    }
  };

  return (
    <aside
      className="flex min-h-0 flex-col gap-3 overflow-y-auto border-e border-line bg-canvas px-3 py-3.5"
      data-testid="loop-editor-palette"
    >
      <Eyebrow className="text-subtle">{m.loops_add_node({}, { locale })}</Eyebrow>
      <SearchInput
        aria-activedescendant={activeItem ? optionId(listId, activeItem) : undefined}
        aria-controls={listId}
        aria-label={m.loops_filter_node_kinds({}, { locale })}
        containerClassName="min-w-0"
        data-testid="loop-palette-search"
        disabled={disabled}
        onChange={next => {
          setQuery(next);
          setActiveIndex(0);
        }}
        onKeyDown={handleKeyDown}
        placeholder={m.loops_filter_kinds({}, { locale })}
        value={query}
      />
      {matches.length === 0 ? (
        <p className="px-0.5 text-form-hint text-subtle" data-testid="loop-palette-empty">
          {m.loops_no_kinds_match({}, { locale })}
          {query.trim()}”.
        </p>
      ) : (
        <div
          aria-label={m.loops_node_kinds({}, { locale })}
          className="flex flex-col gap-4"
          id={listId}
          role="listbox"
        >
          {groups.map(group => (
            <div
              aria-label={group.label}
              className="flex flex-col gap-0.5"
              key={group.items[0]?.nodeClass}
              role="group"
            >
              <Eyebrow variant="caps" className="mb-1 px-2 text-faint">
                {group.label}
              </Eyebrow>
              {group.items.map(item => {
                const active = item === activeItem;
                return (
                  <button
                    aria-selected={active}
                    className={cn(PALETTE_ITEM_CLASS, active && "bg-selected")}
                    data-testid={`loop-palette-item-${item.kindLabel}`}
                    disabled={disabled}
                    id={optionId(listId, item)}
                    key={item.kindLabel}
                    onClick={() => addItem(item)}
                    role="option"
                    title={item.hint}
                    type="button"
                  >
                    <span className="grid size-4 shrink-0 place-items-center rounded-xs bg-surface-2 app-motion-safe:transition-transform app-motion-safe:group-hover:scale-110">
                      <KindIcon
                        className="size-2.5"
                        fallback={loopNodeClassIcon({
                          nodeClass: item.nodeClass,
                          isFanOut: item.kindLabel === "fan-out",
                          isGate: item.kindLabel === "gate",
                        })}
                        kind={paletteKindKey(item.kindLabel)}
                        registry={LOOP_EDITOR_KIND_ICON_REGISTRY}
                        size="xs"
                        tone="muted"
                      />
                    </span>
                    <span className="truncate text-form-label font-medium text-fg-strong">
                      {item.label}
                    </span>
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      )}
    </aside>
  );
}
