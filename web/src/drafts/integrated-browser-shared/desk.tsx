import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import {
  Button,
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Pill,
  ThemeToggle,
  cn,
} from "@compozy/ui";
import { Globe, History, KeyRound, MessagesSquare, Plus, Settings } from "@compozy/ui/icons";
import { useMediaQuery } from "@/drafts/always-on-agents-shared/hooks/use-media-query";
import { useCanvasTheme } from "@/drafts/always-on-agents-shared/use-canvas-theme";
import { tabs, workspace } from "@/systems/browser/mocks/browser-fixtures";
import { OsDock, OsRailButton } from "@/systems/os/components/os-dock";
import { OsDockTabBar } from "@/systems/os/components/os-dock-tab-bar";
import { OsMenuBar, type OsMenuBarProps } from "@/systems/os/components/os-menubar";
import { dockStripDescriptors } from "@/systems/os/lib/app-catalog";
import { dockIconForApp } from "@/systems/os/lib/os-dock-model";
import { OS_COMPACT_BREAKPOINT } from "@/systems/os/lib/os-types";
import { applyTheme } from "@/systems/theme/lib/apply-theme";
import { visit, type Screen } from "./navigation";

type DeskProps = {
  children: ReactNode;
  active?: Screen;
  count?: number;
  pending?: boolean;
  palette?: string;
  wrapBell?: OsMenuBarProps["wrapBellTrigger"];
};

const windows = [
  { id: "session", title: "Review checkout", icon: MessagesSquare },
  { id: "tab", title: "Browser", icon: Globe },
  { id: "settings", title: "Settings", icon: Settings },
  { id: "vault", title: "Vault", icon: KeyRound },
] as const;

export function Desk({
  children,
  active = "tab",
  count = tabs.length,
  pending = false,
  palette,
  wrapBell,
}: DeskProps) {
  const theme = useCanvasTheme();
  const compact = useMediaQuery(`(max-width: ${OS_COMPACT_BREAKPOINT - 1}px)`);
  const [open, setOpen] = useState(palette !== undefined);
  const [query, setQuery] = useState(palette ?? "");
  const browser = active === "tab";
  const locale = useLocale();
  const items = dockStripDescriptors().map(app => ({
    id: app.id,
    name: app.title(locale),
    icon: dockIconForApp(app),
    active: app.id === active,
    running: app.id === "session" || app.id === active,
  }));
  function launch(id: string) {
    if (id === "session" || id === "vault") visit(id);
    else if (id === "dashboard") visit("desk");
    else setOpen(true);
  }
  const launcher = (
    <OsRailButton
      label={`Browser${count ? " · " + count + " live tabs" : ""}${pending ? " · Sign-in required" : ""}`}
      data-slot="os-dock-item"
      data-app="browser"
      aria-current={browser ? "true" : undefined}
      className={cn(browser && "bg-rail-selected text-fg")}
      onClick={() => visit("start", count ? "idle" : "empty")}
    >
      <Globe className="size-4.5" />
      {count > 0 && (
        <Pill
          size="count"
          tone={pending ? "attn" : "neutral"}
          solid={pending}
          className="absolute top-0.5 end-0.5 ring-2 ring-rail"
        >
          {count}
        </Pill>
      )}
    </OsRailButton>
  );
  const settings = (
    <OsRailButton label="Settings" onClick={() => visit("settings")}>
      <Settings className="size-4" />
    </OsRailButton>
  );
  return (
    <div
      className={cn(
        "grid h-dvh w-full overflow-hidden bg-rail text-body text-fg",
        compact
          ? "grid-cols-[minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)_auto]"
          : "grid-cols-[auto_minmax(0,1fr)] grid-rows-[auto_auto_minmax(0,1fr)]"
      )}
      onKeyDown={event => {
        if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
          event.preventDefault();
          setOpen(true);
        }
      }}
    >
      <OsMenuBar
        className="col-span-full"
        workspace={{ name: workspace, worktree: "fix/checkout" }}
        menus={
          compact
            ? undefined
            : ["Session", "Go", "Window", "Help"].map(menu => (
                <span key={menu} className="px-2.5 text-body text-muted-foreground">
                  {menu}
                </span>
              ))
        }
        notifications={pending ? 1 : 0}
        commandShortcutLabel="⌘K"
        onCommandClick={() => setOpen(true)}
        wrapBellTrigger={wrapBell}
      />
      {!compact && (
        <OsDock
          className="row-span-2"
          items={items}
          onSelect={launch}
          renderItemMenu={(item, child) =>
            item.id === "terminal" ? (
              <>
                {child}
                {launcher}
              </>
            ) : (
              child
            )
          }
          foot={
            <>
              <ThemeToggle
                resolvedTheme={theme}
                onClick={() => applyTheme(theme === "dark" ? "light" : "dark")}
              />
              {settings}
            </>
          }
        />
      )}
      <nav
        aria-label="Open windows"
        className="flex h-10 min-w-0 items-center gap-1 overflow-x-auto px-2"
      >
        {windows
          .filter(
            w =>
              w.id === "session" ||
              w.id === active ||
              (w.id === "tab" && count > 0 && active !== "desk")
          )
          .map(({ id, title, icon: Icon }) => (
            <Button
              key={id}
              variant="ghost"
              size="sm"
              onClick={() => visit(id)}
              className={cn(
                "w-44 justify-start gap-2 rounded-sm @max-sm:w-auto",
                active === id ? "bg-rail-selected" : "text-muted-foreground"
              )}
            >
              <Icon />
              {title}
            </Button>
          ))}
        <Button aria-label="New tab" variant="quiet" size="icon-sm" onClick={() => visit("start")}>
          <Plus />
        </Button>
      </nav>
      <div
        data-slot="os-desk"
        className="relative flex min-h-0 min-w-0 overflow-hidden rounded-tl-lg border-t border-l border-line bg-canvas"
      >
        {children}
      </div>
      {compact && (
        <OsDockTabBar
          items={items}
          onSelect={launch}
          trailing={
            <>
              {launcher}
              {settings}
            </>
          }
        />
      )}
      <CommandDialog open={open} onOpenChange={setOpen} title="Open an app">
        <Command>
          <CommandInput
            value={query}
            onValueChange={setQuery}
            placeholder="Search apps, sessions, and actions…"
          />
          <CommandList>
            <CommandEmpty>No matching commands.</CommandEmpty>
            <CommandGroup heading="Apps">
              <CommandItem onSelect={() => visit("start")}>
                <Globe />
                Browser
              </CommandItem>
              <CommandItem onSelect={() => visit("journal")}>
                <History />
                Browser Journal
              </CommandItem>
              <CommandItem onSelect={() => visit("settings")}>
                <Settings />
                Browser settings
              </CommandItem>
              <CommandItem onSelect={() => visit("vault")}>
                <KeyRound />
                Vault
              </CommandItem>
            </CommandGroup>
            {count > 0 && (
              <CommandGroup heading="Live browser tabs">
                {tabs.map(tab => (
                  <CommandItem key={tab.title} onSelect={() => visit("tab", tab.state)}>
                    <Globe />
                    {tab.title}
                    <span className="ml-auto text-meta text-muted-foreground">{tab.detail}</span>
                  </CommandItem>
                ))}
              </CommandGroup>
            )}
          </CommandList>
        </Command>
      </CommandDialog>
    </div>
  );
}
