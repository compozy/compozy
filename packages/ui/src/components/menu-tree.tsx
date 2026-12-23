/**
 * One menu tree, two hosts. A product builds its menu once as `MenuTreeNode`s; `MenuTreeItems`
 * renders the same tree inside a context menu (right-click) or a dropdown (`…`), so the two
 * entry points of one object can never drift. Grouping follows DESIGN.md: frequent verbs at the
 * top level, related verbs behind a submenu, destructive verbs last.
 */
import { Check } from "../icons";
import type { MenuTreeHost, MenuTreeNode } from "../lib/menu-tree";

import {
  ContextMenuGroup,
  ContextMenuItem,
  ContextMenuLabel,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuSub,
  ContextMenuSubContent,
  ContextMenuSubTrigger,
} from "./context-menu";
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
} from "./dropdown-menu";

const KITS = {
  context: {
    Group: ContextMenuGroup,
    Item: ContextMenuItem,
    Label: ContextMenuLabel,
    Separator: ContextMenuSeparator,
    Shortcut: ContextMenuShortcut,
    Sub: ContextMenuSub,
    SubTrigger: ContextMenuSubTrigger,
    SubContent: ContextMenuSubContent,
  },
  dropdown: {
    Group: DropdownMenuGroup,
    Item: DropdownMenuItem,
    Label: DropdownMenuLabel,
    Separator: DropdownMenuSeparator,
    Shortcut: DropdownMenuShortcut,
    Sub: DropdownMenuSub,
    SubTrigger: DropdownMenuSubTrigger,
    SubContent: DropdownMenuSubContent,
  },
} as const;

/** DESIGN.md section 8: a 14 px glyph sits inline with 13 px text. `sm` is the compact 12 px one. */
const GLYPH_CLASS = { sm: "size-3", md: "size-3.5" } as const;

/** What assistive tech hears for a member of a set or an option, not just a glyph. */
function checkedProps({ checked, toggled }: { checked?: boolean; toggled?: boolean }) {
  if (checked !== undefined) return { role: "menuitemradio", "aria-checked": checked };
  if (toggled !== undefined) return { role: "menuitemcheckbox", "aria-checked": toggled };
  return {};
}

/**
 * The tree's rows for `host`. Place it inside that host's content (`ContextMenuContent` or
 * `DropdownMenuContent`). `openSubs` names submenus that start expanded, for reviews and stories.
 */
export function MenuTreeItems({
  nodes,
  host,
  openSubs,
  glyph = "sm",
}: {
  nodes: readonly MenuTreeNode[];
  host: MenuTreeHost;
  openSubs?: ReadonlySet<string>;
  /** The size of every glyph in the tree. */
  glyph?: keyof typeof GLYPH_CLASS;
}) {
  const { Group, Item, Label, Separator, Shortcut, Sub, SubTrigger, SubContent } = KITS[host];
  const glyphClass = GLYPH_CLASS[glyph];
  return (
    <>
      {nodes.map(node => {
        switch (node.kind) {
          case "separator":
            return <Separator key={node.id} />;
          case "group":
            return (
              <Group key={node.id}>
                <Label>{node.label}</Label>
                <MenuTreeItems
                  nodes={node.children}
                  host={host}
                  openSubs={openSubs}
                  glyph={glyph}
                />
              </Group>
            );
          case "sub":
            return (
              <Sub key={node.id} defaultOpen={openSubs?.has(node.id) ?? false}>
                <SubTrigger data-testid={node.testId} disabled={node.disabled}>
                  {node.icon ? <node.icon aria-hidden="true" className={glyphClass} /> : null}
                  <span className="min-w-0 truncate">{node.label}</span>
                  {node.hint ? (
                    <Shortcut className="mr-1 whitespace-nowrap">{node.hint}</Shortcut>
                  ) : null}
                </SubTrigger>
                <SubContent className="max-w-md min-w-52">
                  <MenuTreeItems
                    nodes={node.children}
                    host={host}
                    openSubs={openSubs}
                    glyph={glyph}
                  />
                </SubContent>
              </Sub>
            );
          case "item": {
            const Icon = node.checked || node.toggled ? Check : node.icon;
            return (
              <Item
                key={node.id}
                {...checkedProps(node)}
                closeOnClick={node.closeOnClick}
                data-testid={node.testId}
                disabled={node.disabled}
                onClick={node.onSelect}
                title={node.title}
                variant={node.destructive ? "destructive" : undefined}
              >
                {Icon ? <Icon aria-hidden="true" className={glyphClass} /> : null}
                <span className="min-w-0 truncate">{node.label}</span>
                {node.hint ? <Shortcut className="whitespace-nowrap">{node.hint}</Shortcut> : null}
              </Item>
            );
          }
        }
      })}
    </>
  );
}
