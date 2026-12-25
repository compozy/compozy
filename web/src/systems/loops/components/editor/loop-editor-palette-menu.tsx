import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Plus } from "@compozy/ui/icons";

import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  KindIcon,
  type KindIconRegistry,
} from "@compozy/ui";

import {
  LOOP_CALL_TOOL_ICON,
  LOOP_NODE_KIND_ICONS,
  loopNodeClassIcon,
} from "../../lib/loop-node-kind-icons";
import { LOOP_PALETTE, paletteKindKey, type PaletteItem } from "../../lib/loop-palette";

interface LoopEditorPaletteMenuProps {
  onAddNode: (item: PaletteItem) => void;
  disabled?: boolean;
}

const LOOP_EDITOR_KIND_ICON_REGISTRY = {
  ...LOOP_NODE_KIND_ICONS,
  "": LOOP_CALL_TOOL_ICON,
} satisfies KindIconRegistry;

export function LoopEditorPaletteMenu({ onAddNode, disabled = false }: LoopEditorPaletteMenuProps) {
  const locale = useLocale();

  return (
    <div data-testid="loop-editor-palette-menu">
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              data-testid="loop-editor-add-node"
              disabled={disabled}
              size="sm"
              type="button"
              variant="secondary"
            />
          }
        >
          <Plus aria-hidden="true" className="size-3.5" />
          {m.loops_add_node({}, { locale })}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="min-w-52">
          {LOOP_PALETTE(locale).map((group, index) => (
            <DropdownMenuGroup key={group.items[0]?.nodeClass}>
              {index > 0 ? <DropdownMenuSeparator /> : null}
              <DropdownMenuLabel>{group.label}</DropdownMenuLabel>
              {group.items.map(item => (
                <DropdownMenuItem
                  data-testid={`loop-palette-menu-item-${item.kindLabel}`}
                  disabled={disabled}
                  key={item.kindLabel}
                  onClick={() => onAddNode(item)}
                >
                  <KindIcon
                    className="size-3.5"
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
                  {item.label}
                </DropdownMenuItem>
              ))}
            </DropdownMenuGroup>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
