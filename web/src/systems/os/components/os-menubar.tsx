import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Bell, ChevronDown, Command, LayoutGrid } from "@compozy/ui/icons";

import {
  Icon,
  Kbd,
  Logo,
  Menubar,
  MenubarTrigger,
  PillCount,
  StatusDot,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { cn } from "@/lib/utils";

/**
 * The desktop topbar: CompozyOS mark, All projects globe toggle, destination chip, app
 * menus, then the tray — desktop pager dots, All desktops, Provider usage, the
 * approvals bell, and the ⌘K palette button. Flat chrome on the rail surface across the full
 * window width with no bottom hairline: topbar and rail read as one surface
 * around the inset desk panel, which draws the only edge.
 *
 * The mark and the workspace chip are separate `role="menubar"`s so the globe
 * toggle can sit between them without becoming a menu item. App menus follow
 * in a third menubar. Compact chrome can hide Session/Go/Window/Help without
 * losing mark + toggle + chip. The pager, All desktops, the bell, and the palette
 * button stay outside all three: they are controls, not menus.
 *
 * The shell owns the menus themselves; a control renders as a real trigger only
 * when a menu owner is supplied, otherwise as truthful presentation.
 */
export interface OsMenuBarProps extends React.ComponentProps<"header"> {
  /**
   * Active scope identity. `worktree` is present only while a worktree can
   * actually receive work — a missing one reverts the chip to the workspace so
   * the bar never advertises a scope that cannot run anything.
   */
  workspace: {
    name: string;
    worktree?: string | null;
    /** Scope problem (e.g. the worktree fell back); a warning dot marks the chip. */
    warning?: string | null;
  };
  /** Functional notice rendered outside `role="menu"` (e.g. scope fell back). */
  scopeNotice?: React.ReactNode;
  /** Composed `<MenubarMenu>` children rendered after the workspace chip. */
  menus?: React.ReactNode;
  notifications?: number;
  /** System status with optional details, before the bell. */
  status?: React.ReactNode;
  /**
   * Interactive update offer, rendered before the approvals bell.
   * Kept separate from read-only status details because it can install an update.
   */
  updateIndicator?: React.ReactNode;
  onCommandClick?: () => void;
  /** Opens the desktops overview; omitted, the All desktops button is inert chrome. */
  onDesktopsClick?: () => void;
  /** The desktops overview is open (the All desktops button reads expanded). */
  desktopsOpen?: boolean;
  /**
   * The frameless macOS Electron window draws its traffic lights over the bar's
   * leading edge. `env(titlebar-area-*)` places the bar beside them; this only
   * supplies the fixed fallback reservation when those variables are missing.
   */
  trafficLights?: boolean;
  /** Live daemon binding for the command-palette chip. */
  commandShortcutLabel?: string;
  /** The same binding in `aria-keyshortcuts` syntax; absent until the keymap is known. */
  commandKeyShortcuts?: string;
  /** Renders the CompozyOS mark inside its system-menu owner (shell wiring). */
  logoMenu?: (trigger: React.ReactNode) => React.ReactNode;
  /** Renders the workspace chip inside its menu owner (shell wiring). */
  workspaceMenu?: (trigger: React.ReactNode) => React.ReactNode;
  /**
   * All projects globe toggle. Lives between the mark and the destination chip,
   * outside `role="menubar"`, so compact chrome can hide app menus without
   * losing mark + toggle + chip.
   */
  scopeControl?: React.ReactNode;
  /** Hosted browser computer picker + Sign out control (present on `*.compozy.run`). */
  hostedControl?: React.ReactNode;
  /** Desktop pager, the first control of the trailing tray (shell wiring). */
  pager?: React.ReactNode;
  /**
   * Provider usage control, right before the bell (shell wiring). Absent — not
   * disabled — while the feature is off or the profile has no target; while the
   * first usage read is pending the shell passes it in its loading shape so the
   * slot is held and the answer moves nothing.
   * Receives the tray icon-button footprint so the control matches its
   * neighbours without restating it.
   */
  usageControl?: (trayButtonClassName: string) => React.ReactNode;
  /** Wraps the bell in its popover owner (shell wiring). */
  wrapBellTrigger?: (trigger: React.ReactElement) => React.ReactNode;
}

const WINDOW_DRAG = "[app-region:drag]";
const WINDOW_NO_DRAG = "[app-region:no-drag]";
const INTERACTIVE = [
  WINDOW_NO_DRAG,
  "transition-colors duration-base hover:bg-rail-hover hover:text-fg",
  "data-popup-open:bg-rail-selected data-popup-open:text-fg",
  "focus-visible:shadow-focus-ring focus-visible:outline-none",
].join(" ");
/** Tray icon button (shell-rail v2 `.ib`): 34px pill, muted 16px glyph. */
const ICON_BUTTON =
  "relative grid size-8.5 shrink-0 place-items-center rounded-pill text-muted-foreground @max-[23rem]/bar:size-7.5";

interface ControlProps extends Omit<React.ComponentProps<"button">, "onClick" | "children"> {
  onClick?: () => void;
  children: React.ReactNode;
  /** Hands the button to an overlay owner (popover trigger `render`). */
  wrap?: (trigger: React.ReactElement) => React.ReactNode;
}

/**
 * Renders a <button> when a callback or overlay owner exists, else a
 * non-interactive span (truthful chrome, no dead buttons).
 */
function Control({ onClick, wrap, className, children, ...props }: ControlProps) {
  if (wrap) {
    return wrap(
      <button type="button" className={cn(INTERACTIVE, className)} {...props}>
        {children}
      </button>
    );
  }
  if (!onClick) {
    return (
      <span className={className} {...(props as React.ComponentProps<"span">)}>
        {children}
      </span>
    );
  }
  return (
    <button type="button" className={cn(INTERACTIVE, className)} onClick={onClick} {...props}>
      {children}
    </button>
  );
}

interface MenuControlProps extends Omit<React.ComponentProps<"button">, "children"> {
  children: React.ReactNode;
  /** Renders the trigger inside its `MenubarMenu` owner (shell wiring). */
  menu?: (trigger: React.ReactNode) => React.ReactNode;
}

/**
 * A menubar item: a real `MenubarTrigger` when a menu owns it, else inert
 * chrome. Chrome classes ride on the trigger itself so `MenubarTrigger`'s own
 * defaults are merged away instead of stacking.
 */
function MenuControl({ menu, className, children, ...props }: MenuControlProps) {
  if (!menu) {
    return (
      <span className={className} {...(props as React.ComponentProps<"span">)}>
        {children}
      </span>
    );
  }
  return menu(
    <MenubarTrigger className={cn(INTERACTIVE, className)} {...props}>
      {children}
    </MenubarTrigger>
  );
}

/** Styled, keyboard-reachable hint for an icon-only control (never native `title`). */
function ControlTooltip({
  label,
  children,
}: {
  label: React.ReactNode;
  children: React.ReactElement;
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent side="bottom" className="flex items-center gap-2">
        {label}
      </TooltipContent>
    </Tooltip>
  );
}

function WorkspaceChip({ workspace }: { workspace: OsMenuBarProps["workspace"] }) {
  return (
    <>
      <span className="flex min-w-0 items-center gap-2.25 @max-[40rem]/bar:flex-col @max-[40rem]/bar:items-start @max-[40rem]/bar:gap-0.5">
        <span
          className={cn(
            "max-w-full truncate text-item-title font-medium text-fg @max-[40rem]/bar:leading-none",
            workspace.worktree && "@min-[40rem]/bar:max-w-3/5 @min-[40rem]/bar:shrink-0"
          )}
        >
          {workspace.name}
        </span>
        {workspace.worktree ? (
          <span
            data-slot="os-menubar-worktree"
            className="max-w-42.5 truncate text-body text-muted-foreground @max-[40rem]/bar:max-w-full @max-[40rem]/bar:text-meta @max-[40rem]/bar:leading-none"
          >
            / {workspace.worktree}
          </span>
        ) : null}
      </span>
      {workspace.warning ? (
        <StatusDot
          tone="warning"
          size="sm"
          label={workspace.warning}
          data-slot="os-menubar-warning"
        />
      ) : null}
      <Icon
        as={ChevronDown}
        className="size-3.75 shrink-0 text-muted-foreground @max-[26rem]/bar:hidden"
      />
    </>
  );
}

function MenuBarIdentity({
  workspace,
  logoMenu,
  workspaceMenu,
  scopeControl,
  hostedControl,
}: Pick<
  OsMenuBarProps,
  "workspace" | "logoMenu" | "workspaceMenu" | "scopeControl" | "hostedControl"
>) {
  const locale = useLocale();
  // Compact (<960px, `OS_COMPACT_BREAKPOINT`): the shell stops passing `menus`;
  // mark, globe toggle, and chip stay leading. Hidden actions stay in the palette.
  const wrapMenus = Boolean(logoMenu || workspaceMenu);
  const logoControl = (
    <MenuControl
      data-slot="os-menubar-logo"
      aria-label="CompozyOS"
      className="grid size-8.5 shrink-0 place-items-center rounded-md p-0 text-fg @max-[23rem]/bar:size-7.5"
      menu={logoMenu}
    >
      <Logo variant="symbol" decorative className="size-5" />
    </MenuControl>
  );
  const workspaceControl = (
    <MenuControl
      data-slot="os-menubar-workspace"
      className="flex h-8.5 min-w-0 items-center gap-2.25 rounded-pill px-3 text-fg @max-[40rem]/bar:gap-1 @max-[40rem]/bar:rounded-sm @max-[40rem]/bar:px-1.5"
      menu={workspaceMenu}
    >
      <WorkspaceChip workspace={workspace} />
    </MenuControl>
  );

  return (
    <div data-slot="os-menubar-identity" className="contents [&>*]:[app-region:no-drag]">
      {wrapMenus ? (
        <Menubar
          aria-label={m.shell_system_menu({}, { locale })}
          className={cn("shrink-0 gap-0.5", WINDOW_NO_DRAG)}
        >
          {logoControl}
        </Menubar>
      ) : (
        logoControl
      )}
      {scopeControl}
      {wrapMenus ? (
        <Menubar
          aria-label={m.shell_project({}, { locale })}
          className={cn(
            "min-w-20 gap-0.5 @max-[26rem]/bar:min-w-15 @max-[23rem]/bar:min-w-14",
            // In a narrow bar the project name gives way before the desktop dots do.
            "@max-[26rem]/bar:shrink-99",
            WINDOW_NO_DRAG
          )}
        >
          {workspaceControl}
        </Menubar>
      ) : (
        workspaceControl
      )}
      {hostedControl ? (
        <div className="ms-1 flex shrink-0 items-center empty:hidden">{hostedControl}</div>
      ) : null}
    </div>
  );
}

export function OsMenuBar({
  workspace,
  scopeNotice,
  menus,
  notifications,
  status,
  updateIndicator,
  onCommandClick,
  onDesktopsClick,
  desktopsOpen = false,
  trafficLights = false,
  commandShortcutLabel,
  commandKeyShortcuts,
  logoMenu,
  workspaceMenu,
  scopeControl,
  hostedControl,
  wrapBellTrigger,
  pager,
  usageControl,
  className,
  ...props
}: OsMenuBarProps) {
  const locale = useLocale();
  return (
    <header
      data-slot="os-menubar"
      aria-label={m.shell_system_bar({}, { locale })}
      className={cn(
        "flex h-menubar shrink-0 items-center bg-rail select-none",
        WINDOW_DRAG,
        className
      )}
      {...props}
    >
      <div
        data-slot="os-menubar-safe-area"
        className={cn(
          "@container/bar h-full min-w-0",
          WINDOW_DRAG,
          // Beside the macOS traffic lights the mark follows them after the bar
          // gap; in the browser it centres over the rail column.
          trafficLights
            ? "ml-[env(titlebar-area-x,var(--width-traffic-lights))] w-[env(titlebar-area-width,calc(100%-var(--width-traffic-lights)))]"
            : "ml-[env(titlebar-area-x,0px)] w-[env(titlebar-area-width,100%)]"
        )}
      >
        {/* Keep the native titlebar reservation outside the scrollport. Extra status,
            update and hosted controls can then scroll without covering the traffic lights. */}
        <div
          className={cn(
            "flex h-full items-center gap-0.5 overflow-x-auto overscroll-x-contain pr-3.5 [scrollbar-width:thin]",
            trafficLights ? "pl-4" : "pl-3.25",
            "@max-[60rem]/bar:px-2 @max-[30rem]/bar:gap-0 @max-[30rem]/bar:px-1 @max-[23rem]/bar:px-0.5",
            WINDOW_DRAG
          )}
        >
          <MenuBarIdentity
            hostedControl={hostedControl}
            logoMenu={logoMenu}
            scopeControl={scopeControl}
            workspace={workspace}
            workspaceMenu={workspaceMenu}
          />
          {menus ? (
            <>
              <span aria-hidden="true" className="mx-1.5 h-4.5 w-px shrink-0 bg-line" />
              <Menubar
                data-slot="os-menubar-menus"
                aria-label={m.shell_app_menus({}, { locale })}
                className={cn("shrink-0 gap-0.5", WINDOW_NO_DRAG)}
              >
                {menus}
              </Menubar>
            </>
          ) : null}

          <span
            aria-hidden="true"
            className="min-w-3 flex-1 self-stretch @min-[60rem]/bar:mx-3.5 @max-[30rem]/bar:min-w-0"
          />

          <div
            data-slot="os-menubar-tray"
            className={cn(
              "flex shrink-0 items-center gap-0.5 @max-[60rem]/bar:contents [&>*]:[app-region:no-drag]",
              WINDOW_NO_DRAG
            )}
          >
            {pager}
            <ControlTooltip label={m.shell_all_desktops({}, { locale })}>
              <Control
                data-slot="os-menubar-desktops"
                aria-label={m.shell_all_desktops({}, { locale })}
                aria-haspopup={onDesktopsClick ? "dialog" : undefined}
                aria-expanded={onDesktopsClick ? desktopsOpen : undefined}
                className={cn(ICON_BUTTON, desktopsOpen && "bg-rail-selected text-fg")}
                onClick={onDesktopsClick}
              >
                <Icon as={LayoutGrid} className="size-4" />
              </Control>
            </ControlTooltip>
            {/* Outside the menubar's `role="menu"` subtree on purpose: a notice is
              not a menu item, and nesting it there breaks the menu's semantics. */}
            {scopeNotice}
            {status}
            {updateIndicator}
            {usageControl ? (
              <div data-slot="os-menubar-usage" className="contents">
                {usageControl(cn(INTERACTIVE, ICON_BUTTON))}
              </div>
            ) : null}
            <Control
              data-slot="os-menubar-bell"
              aria-label={
                notifications
                  ? m.shell_attention_waiting({ notifications }, { locale })
                  : m.shell_attention({}, { locale })
              }
              aria-haspopup={wrapBellTrigger ? "true" : undefined}
              className={ICON_BUTTON}
              wrap={wrapBellTrigger}
            >
              <Icon as={Bell} className="size-4" />
              {notifications ? (
                <PillCount
                  count={notifications}
                  className="absolute top-0.75 right-0.5 ring-2 ring-rail"
                />
              ) : null}
            </Control>
            <ControlTooltip
              label={
                <>
                  {m.shell_command_palette({}, { locale })}
                  {commandShortcutLabel ? <Kbd>{commandShortcutLabel}</Kbd> : null}
                </>
              }
            >
              <Control
                data-slot="os-menubar-command"
                aria-label={m.shell_command_palette({}, { locale })}
                aria-keyshortcuts={commandKeyShortcuts || undefined}
                className={ICON_BUTTON}
                onClick={onCommandClick}
              >
                <Icon as={Command} className="size-4" />
              </Control>
            </ControlTooltip>
          </div>
        </div>
      </div>
    </header>
  );
}
