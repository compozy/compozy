/**
 * Pure stand-in for S13 Command palette and Shortcuts cheatsheet (`_uiux.md` §S13).
 * Production `OsCommandPalette` and `OsShortcutsDialog` are containers bound to OS shell
 * stores; this stand-in reuses `@compozy/ui` `Command*`/`Kbd*` and the real pure
 * `OsPaletteFooter`, `OsShortcutChords`, and `palette-view-inset.ts` layout contracts.
 */
import {
  FileDiff,
  Keyboard,
  LockKeyhole,
  MessagesSquare,
  PanelRight,
  type LucideIcon,
} from "@compozy/ui/icons";
import { useState } from "react";

import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandShortcut,
  Eyebrow,
  Kbd,
  KbdGroup,
  Pill,
  PillGroup,
  cn,
} from "@compozy/ui";

import { OsPaletteFooter } from "@/systems/os/components/os-palette-footer";
import { OsShortcutChords } from "@/systems/os/components/os-shortcut-chords";
import {
  paletteGroupClass,
  paletteGroupFollowClass,
  paletteHeadClass,
  paletteInputRailClass,
  paletteListClass,
  paletteRowClass,
} from "@/systems/os/lib/palette-view-inset";

interface PaletteRowSpec {
  id: string;
  title: string;
  section: string;
  icon: LucideIcon;
  macChord: string;
  otherChord: string;
}

const PALETTE_ROWS: readonly PaletteRowSpec[] = [
  {
    id: "session.panel.toggle",
    title: "Toggle session panel",
    section: "This session",
    icon: PanelRight,
    macChord: "⌘⌥P",
    otherChord: "Ctrl+Alt+P",
  },
  {
    id: "session.side.toggle",
    title: "Toggle side chats",
    section: "This session",
    icon: MessagesSquare,
    macChord: "⌘⌥S",
    otherChord: "Ctrl+Alt+S",
  },
  {
    id: "session.review.toggle",
    title: "Toggle Changes panel",
    section: "This session",
    icon: FileDiff,
    macChord: "⌘⌥R",
    otherChord: "Ctrl+Alt+R",
  },
];

export function PaletteAndCheatsheetStandIn({
  onRunCommand,
  onDismiss,
}: {
  onRunCommand?: (commandId: string) => void;
  onDismiss?: () => void;
}) {
  const [query, setQuery] = useState("panel");
  const [selectedId, setSelectedId] = useState("session.panel.toggle");
  const [platform, setPlatform] = useState<"mac" | "other">("mac");

  const normalized = query.trim().toLowerCase();
  const visible = PALETTE_ROWS.filter(
    row =>
      normalized.length === 0 ||
      row.title.toLowerCase().includes(normalized) ||
      row.id.toLowerCase().includes(normalized)
  );

  return (
    <div
      className="absolute inset-0 z-30 flex items-start justify-center px-6 pt-12"
      data-testid="host-palette-cheatsheet-overlay"
    >
      {/* The scrim is its own control: a click outside the palette dismisses it. */}
      <button
        aria-label="Close the palette"
        className="absolute inset-0 cursor-default bg-overlay-scrim outline-none"
        onClick={() => onDismiss?.()}
        tabIndex={-1}
        type="button"
      />
      <div className="relative grid w-full max-w-4xl items-start gap-4 md:grid-cols-[minmax(0,1.15fr)_minmax(0,0.95fr)]">
        <div className="overflow-hidden rounded-lg border border-line bg-popover shadow-overlay">
          <Command
            className={paletteInputRailClass}
            data-testid="host-command-palette"
            onValueChange={setSelectedId}
            shouldFilter={false}
            value={selectedId}
          >
            <div className={cn("relative", paletteHeadClass)}>
              <CommandInput
                onValueChange={setQuery}
                placeholder="Search apps, sessions, and actions…"
                value={query}
                variant="quiet"
              />
            </div>
            <CommandList className={paletteListClass}>
              {visible.length === 0 ? (
                <CommandEmpty>No matching commands.</CommandEmpty>
              ) : (
                <CommandGroup className={paletteGroupClass} heading="This session">
                  {visible.map(row => {
                    const IconComp = row.icon;
                    const chord = platform === "mac" ? row.macChord : row.otherChord;
                    return (
                      <CommandItem
                        className={paletteRowClass}
                        data-testid={`host-palette-row-${row.id}`}
                        forceMount
                        key={row.id}
                        onSelect={() => onRunCommand?.(row.id)}
                        value={row.id}
                      >
                        <span
                          aria-hidden="true"
                          className="flex size-4 shrink-0 items-center justify-center text-muted-foreground"
                        >
                          <IconComp className="size-3.5" />
                        </span>
                        <span className="min-w-0 truncate leading-none">{row.title}</span>
                        <span className="hidden font-mono text-micro text-subtle sm:inline">
                          {row.id}
                        </span>
                        <CommandShortcut>
                          <OsShortcutChords label={chord} />
                        </CommandShortcut>
                      </CommandItem>
                    );
                  })}
                </CommandGroup>
              )}
              <CommandGroup
                className={cn(paletteGroupClass, paletteGroupFollowClass)}
                heading="Shortcuts"
              >
                <CommandItem
                  className={paletteRowClass}
                  forceMount
                  onSelect={() => onRunCommand?.("shortcuts.cheatsheet")}
                  value="shortcuts.cheatsheet"
                >
                  <span
                    aria-hidden="true"
                    className="flex size-4 shrink-0 items-center justify-center text-muted-foreground"
                  >
                    <Keyboard className="size-3.5" />
                  </span>
                  <span className="min-w-0 truncate leading-none">Keyboard shortcuts</span>
                  <CommandShortcut>
                    <OsShortcutChords label={platform === "mac" ? "⌘/" : "Ctrl+/"} />
                  </CommandShortcut>
                </CommandItem>
              </CommandGroup>
            </CommandList>
            <OsPaletteFooter actionsChord="⌘K" enterHint="run" />
          </Command>
        </div>

        <section
          aria-label="Keyboard shortcuts cheatsheet"
          className="flex flex-col overflow-hidden rounded-lg border border-line bg-popover shadow-overlay"
          data-testid="host-shortcuts-cheatsheet"
        >
          <div className="flex items-center justify-between gap-2 border-b border-line px-4 py-3">
            <div className="flex items-center gap-2">
              <h2 className="m-0 text-modal-title font-medium text-fg-strong">
                Keyboard shortcuts
              </h2>
              <Pill size="xs" tone="neutral">
                Live keymap
              </Pill>
            </div>
            <PillGroup
              aria-label="Platform key labels"
              items={[
                { value: "mac", label: "macOS" },
                { value: "other", label: "Linux / Win" },
              ]}
              onChange={value => setPlatform(value as "mac" | "other")}
              size="sm"
              value={platform}
            />
          </div>

          <div className="flex flex-col gap-3 px-4 py-3">
            <div>
              <Eyebrow className="mb-1.5 text-subtle">This session</Eyebrow>
              <dl className="m-0 flex flex-col gap-0.5 overflow-hidden rounded-lg bg-sunken p-1">
                {PALETTE_ROWS.map(row => (
                  <div
                    className={cn(
                      "flex min-h-9 items-center justify-between gap-4 rounded-md px-2.5 py-1.5",
                      row.id === "session.panel.toggle" && "bg-selected"
                    )}
                    data-testid={`host-cheatsheet-row-${row.id}`}
                    key={row.id}
                  >
                    <dt className="flex min-w-0 flex-col">
                      <span className="truncate text-small-body font-medium text-fg">
                        {row.title}
                      </span>
                      <span className="truncate font-mono text-micro text-subtle">{row.id}</span>
                    </dt>
                    <dd className="m-0 shrink-0">
                      <KbdGroup>
                        <Kbd>{row.macChord}</Kbd>
                        <span aria-hidden="true" className="text-faint">
                          /
                        </span>
                        <Kbd>{row.otherChord}</Kbd>
                      </KbdGroup>
                    </dd>
                  </div>
                ))}
              </dl>
            </div>

            <div>
              <Eyebrow className="mb-1.5 inline-flex items-center gap-1.5 text-subtle">
                <LockKeyhole aria-hidden="true" className="size-3" />
                In this surface · session panel
              </Eyebrow>
              <dl className="m-0 overflow-hidden rounded-lg bg-sunken">
                <div className="flex min-h-8 items-center justify-between gap-4 px-3 py-1.5">
                  <dt className="text-small-body text-fg">Close focused panel</dt>
                  <dd className="m-0 shrink-0">
                    <Kbd>Esc</Kbd>
                  </dd>
                </div>
              </dl>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}
