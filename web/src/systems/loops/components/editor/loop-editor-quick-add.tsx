import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState, type KeyboardEvent } from "react";

import {
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  foldSearchText,
  searchTextIncludes,
  isImeKey,
  Kbd,
  KindIcon,
  Pill,
  type KindIconRegistry,
} from "@compozy/ui";

import {
  LOOP_CALL_TOOL_ICON,
  LOOP_NODE_KIND_ICONS,
  loopNodeClassIcon,
} from "../../lib/loop-node-kind-icons";
import {
  filterPaletteItems,
  loopPaletteItems,
  paletteKindKey,
  type PaletteItem,
} from "../../lib/loop-palette";

const QUICK_ADD_KIND_ICONS = {
  ...LOOP_NODE_KIND_ICONS,
  "": LOOP_CALL_TOOL_ICON,
} satisfies KindIconRegistry;

const OPEN_KIND_GLYPH = loopNodeClassIcon({ nodeClass: "action" });

export interface LoopEditorQuickAddNodeOption {
  id: string;
  kind: string;
  label: string;
}

export interface LoopEditorQuickAddProps {
  open: boolean;

  nodes: readonly LoopEditorQuickAddNodeOption[];

  readOnly?: boolean;
  onOpenChange: (open: boolean) => void;
  onAddNode: (item: PaletteItem) => void;
  onRevealNode: (nodeId: string) => void;
}

type QuickAddPanelProps = Omit<LoopEditorQuickAddProps, "open">;

function paletteGlyph(item: PaletteItem) {
  return loopNodeClassIcon({
    nodeClass: item.nodeClass,
    isFanOut: item.kindLabel === "fan-out",
    isGate: item.kindLabel === "gate",
  });
}

function matchesNode(option: LoopEditorQuickAddNodeOption, needle: string): boolean {
  if (needle === "") return true;
  return searchTextIncludes(`${option.id} ${option.kind} ${option.label}`, needle);
}

function QuickAddPanel({
  nodes,
  readOnly = false,
  onOpenChange,
  onAddNode,
  onRevealNode,
}: QuickAddPanelProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const typed = query.trim();
  const needle = foldSearchText(typed);
  const items = readOnly ? [] : filterPaletteItems(loopPaletteItems(locale), query);
  const matchedNodes = nodes.filter(option => matchesNode(option, needle));

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape" || isImeKey(event)) return;

    event.preventDefault();
    onOpenChange(false);
  };

  return (
    <Command data-testid="loop-editor-quick-add" onKeyDown={handleKeyDown} shouldFilter={false}>
      <CommandInput
        autoFocus
        data-testid="loop-quick-add-input"
        onValueChange={setQuery}
        placeholder={
          readOnly
            ? m.loops_jump_to_a_node({}, { locale })
            : m.loops_add_a_node_or_jump_to_one({}, { locale })
        }
        value={query}
      />
      <CommandList className="max-h-[46vh]">
        <CommandEmpty data-testid="loop-quick-add-empty">
          {readOnly
            ? m.loops_no_nodes_match_needle({ needle: typed }, { locale })
            : m.loops_no_kinds_or_nodes_match_needle({ needle: typed }, { locale })}
        </CommandEmpty>
        {items.length > 0 ? (
          <CommandGroup heading={m.loops_add_node({}, { locale })}>
            {items.map(item => (
              <CommandItem
                data-testid={`loop-quick-add-item-${item.kindLabel}`}
                key={item.kindLabel}
                onSelect={() => {
                  onAddNode(item);
                  onOpenChange(false);
                }}
                value={item.label}
              >
                <KindIcon
                  className="size-3.5"
                  fallback={paletteGlyph(item)}
                  kind={paletteKindKey(item.kindLabel)}
                  registry={QUICK_ADD_KIND_ICONS}
                  size="xs"
                  tone="muted"
                />
                <span className="min-w-0 truncate">{item.label}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        ) : null}
        {matchedNodes.length > 0 ? (
          <CommandGroup heading={m.loops_jump_to_node({}, { locale })}>
            {matchedNodes.map(option => (
              <CommandItem
                data-testid={`loop-quick-add-node-${option.id}`}
                key={option.id}
                onSelect={() => {
                  onRevealNode(option.id);
                  onOpenChange(false);
                }}
                value={option.id}
              >
                <KindIcon
                  className="size-3.5"
                  fallback={OPEN_KIND_GLYPH}
                  kind={option.kind}
                  registry={QUICK_ADD_KIND_ICONS}
                  size="xs"
                  tone="muted"
                />
                <span className="min-w-0 truncate">{option.label}</span>
                {option.kind === "" ? null : (
                  <Pill size="xs" tone="neutral" mono className="ml-auto">
                    {option.kind}
                  </Pill>
                )}
              </CommandItem>
            ))}
          </CommandGroup>
        ) : null}
      </CommandList>
      <div className="flex items-center gap-5 border-t border-line px-2.5 py-2 text-micro text-subtle">
        <span className="flex items-center gap-1.5">
          <Kbd>↑↓</Kbd>
          {m.loops_move({}, { locale })}
        </span>
        <span className="flex items-center gap-1.5">
          <Kbd>⏎</Kbd>
          {m.loops_select({}, { locale })}
        </span>
        <span className="ml-auto flex items-center gap-1.5">
          <Kbd>esc</Kbd>
          {m.loops_cancel_3({}, { locale })}
        </span>
      </div>
    </Command>
  );
}

export function LoopEditorQuickAdd({
  open,
  nodes,
  readOnly = false,
  onOpenChange,
  onAddNode,
  onRevealNode,
}: LoopEditorQuickAddProps) {
  const locale = useLocale();

  return (
    <CommandDialog
      description={
        readOnly
          ? m.loops_jump_to_a_node_already_on_the_canvas({}, { locale })
          : m.loops_add_a_node_to_the_canvas_or_jump({}, { locale })
      }
      onOpenChange={onOpenChange}
      open={open}
      title={readOnly ? m.loops_jump_to_node({}, { locale }) : m.loops_quick_add({}, { locale })}
    >
      <QuickAddPanel
        nodes={nodes}
        onAddNode={onAddNode}
        onOpenChange={onOpenChange}
        onRevealNode={onRevealNode}
        readOnly={readOnly}
      />
    </CommandDialog>
  );
}
