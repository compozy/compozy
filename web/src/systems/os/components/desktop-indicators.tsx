import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Ellipsis } from "@compozy/ui/icons";
import { useReducedMotionConfig } from "motion/react";
import * as React from "react";

import { Button, Tooltip, TooltipContent, TooltipProvider, TooltipTrigger, cn } from "@compozy/ui";

import { useDesktopIndicatorRoving } from "../hooks/use-desktop-indicator-roving";
import { DESKTOP_DROP_TARGET_ATTRIBUTE } from "../hooks/use-os-tab-drag";
import {
  DESKTOP_OVERFLOW_ATTRIBUTE,
  desktopBarControls,
  desktopIndicatorLabel,
  desktopOverflowLabel,
  type DesktopBarControl,
  type DesktopIndicatorItem,
  type DesktopOverflowDirection,
  type DesktopOverflowRequest,
} from "../lib/desktop-indicator-controls";
import { DesktopIndicatorMenu } from "./desktop-indicator-menu";

export interface DesktopIndicatorsProps extends Omit<React.ComponentProps<"nav">, "children"> {
  desktops: readonly DesktopIndicatorItem[];
  activeDesktopId: string;
  /** Desktop switches and changes stay unavailable until the daemon has a live registered client. */
  canSwitchDesktop?: boolean;
  /** A tab is being dragged from this desktop: the indicators are drop targets. */
  dragSourceDesktopId?: string | null;
  /**
   * What the drag moves: a whole tab, or one window leaving its split (a window head), which
   * lands on the target desktop as its own tab.
   */
  dragKind?: "tab" | "window";
  /** The desktop the dragged tab would move to on release. */
  dropTargetDesktopId?: string | null;
  /** The overflow control the dragged tab rests on. */
  overflowHover?: DesktopOverflowDirection | null;
  onSelectDesktop: (desktopId: string) => void;
  onOpenOverview: (request: DesktopOverflowRequest) => void;
  onRenameDesktop: (desktopId: string) => void;
  onReorderDesktop: (desktopId: string, order: number) => void;
  onCloseDesktop: (desktopId: string) => void;
  onCreateDesktop: () => void;
}

function IndicatorDot({ active, needsYou }: { active: boolean; needsYou: boolean }) {
  const reduced = useReducedMotionConfig();
  return (
    <span
      aria-hidden="true"
      className={cn(
        "block h-1.5 shrink-0 rounded-pill",
        !reduced &&
          "app-motion-safe:transition-[width,background-color] duration-shell-base ease-spring",
        active && "w-4.5 bg-fg",
        !active && "w-1.5",
        !active && (needsYou ? "bg-attn" : "bg-indicator group-hover/button:bg-muted-foreground")
      )}
    />
  );
}

/**
 * Top-bar desktop indicators (shell-rail v2 `.dots`): 6px dots, the active desktop as an 18px
 * pill, an amber dot for an off-screen desktop that needs you. A click switches; right-click or
 * the menu keys open the desktop menu; past seven desktops, overflow controls on either side open
 * the overview. While a tab is dragged the indicators grow into labelled drop targets.
 */
export function DesktopIndicators({
  desktops,
  activeDesktopId,
  canSwitchDesktop = true,
  dragSourceDesktopId = null,
  dragKind = "tab",
  dropTargetDesktopId = null,
  overflowHover = null,
  onSelectDesktop,
  onOpenOverview,
  onRenameDesktop,
  onReorderDesktop,
  onCloseDesktop,
  onCreateDesktop,
  className,
  "aria-label": ariaLabel,
  ...props
}: DesktopIndicatorsProps) {
  const locale = useLocale();
  const controls = desktopBarControls(desktops, activeDesktopId);
  const { controlProps, rove } = useDesktopIndicatorRoving(controls, activeDesktopId);
  const dragging = dragSourceDesktopId !== null;

  const listRef = React.useRef<HTMLOListElement>(null);
  const activePosition = controls.findIndex(
    control => control.kind === "desktop" && control.desktop.id === activeDesktopId
  );
  // The compact tray can leave room for just one dot. Keep focus in view
  // while roving, and otherwise follow the active desktop on resize.
  React.useLayoutEffect(() => {
    const list = listRef.current;
    const strip = list?.parentElement;
    if (!list || !strip || dragging || controls.length < 2) return;
    const reveal = () => {
      if (strip.scrollWidth <= strip.clientWidth) return;
      const target =
        list.querySelector<HTMLElement>("button:focus") ??
        list.querySelector<HTMLElement>('[aria-current="page"]');
      if (!target) return;
      const { left, right } = target.getBoundingClientRect();
      const bounds = strip.getBoundingClientRect();
      if (left < bounds.left) strip.scrollLeft += left - bounds.left;
      else if (right > bounds.right) strip.scrollLeft += right - bounds.right;
    };
    reveal();
    const observer = new ResizeObserver(reveal);
    observer.observe(strip);
    observer.observe(list);
    return () => observer.disconnect();
  }, [activePosition, controls.length, dragging]);

  if (desktops.length === 0) return null;

  const openOverflow = (control: Extract<DesktopBarControl, { kind: "overflow" }>) => {
    rove(control.key);
    onOpenOverview({
      direction: control.direction,
      hiddenDesktopIds: control.hiddenDesktopIds,
      anchorDesktopId: activeDesktopId,
    });
  };

  return (
    <nav
      aria-label={ariaLabel ?? m.shell_desktops({}, { locale })}
      data-slot="desktop-indicators"
      data-dragging={dragging ? "true" : undefined}
      className={cn(
        "no-scrollbar me-1 min-w-6 shrink overflow-x-auto overscroll-x-contain @max-[30rem]/bar:me-0",
        dragging && "@min-[60rem]/bar:max-w-[40cqi]",
        className
      )}
      {...props}
    >
      <TooltipProvider>
        <ol
          ref={listRef}
          aria-label={m.shell_desktop_positions({}, { locale })}
          className={cn("flex w-max items-center", dragging && "gap-1")}
        >
          {controls.map(control => {
            if (control.kind === "overflow") {
              const label = desktopOverflowLabel(control, locale);
              const hovered = overflowHover === control.direction;
              const overflowAttribute = { [DESKTOP_OVERFLOW_ATTRIBUTE]: control.direction };
              return (
                <li key={control.key}>
                  {dragging ? (
                    <button
                      {...controlProps(control)}
                      {...overflowAttribute}
                      aria-label={label}
                      className={cn(
                        "grid h-7.5 place-items-center rounded-sm border border-dashed border-line-strong px-2 text-muted-foreground",
                        hovered && "border-solid border-brand bg-brand-tint-strong text-fg"
                      )}
                      data-direction={control.direction}
                      data-slot="desktop-indicator-overflow"
                      type="button"
                      onClick={() => openOverflow(control)}
                    >
                      <span className="text-meta font-medium">
                        +{control.hiddenDesktopIds.length}
                      </span>
                    </button>
                  ) : (
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <Button
                            {...controlProps(control)}
                            {...overflowAttribute}
                            aria-label={label}
                            className="h-7.5 w-6 min-w-0 rounded-sm p-0 hover:bg-rail-hover focus-visible:shadow-focus-inset active:translate-y-0"
                            data-direction={control.direction}
                            data-slot="desktop-indicator-overflow"
                            type="button"
                            variant="ghost"
                            onClick={() => openOverflow(control)}
                          />
                        }
                      >
                        <Ellipsis aria-hidden="true" className="size-3.5 text-muted-foreground" />
                      </TooltipTrigger>
                      <TooltipContent side="bottom">{label}</TooltipContent>
                    </Tooltip>
                  )}
                </li>
              );
            }

            const { desktop } = control;
            const active = desktop.id === activeDesktopId;
            const needsYou = desktop.needsYou === true && !active;
            const label = desktopIndicatorLabel(control, desktops.length, active, locale);
            const select = () => {
              rove(control.key);
              if (!canSwitchDesktop || active) return;
              onSelectDesktop(desktop.id);
            };
            const target = desktop.id === dropTargetDesktopId;
            return (
              <DesktopIndicatorMenu
                key={control.key}
                count={desktops.length}
                desktopId={desktop.id}
                disabled={!canSwitchDesktop || dragging}
                index={control.position}
                onClose={() => onCloseDesktop(desktop.id)}
                onCreate={onCreateDesktop}
                onRename={() => onRenameDesktop(desktop.id)}
                onReorder={order => onReorderDesktop(desktop.id, order)}
              >
                <li
                  {...{ [DESKTOP_DROP_TARGET_ATTRIBUTE]: desktop.id }}
                  className="group/indicator"
                >
                  {dragging ? (
                    <button
                      {...controlProps(control)}
                      aria-label={
                        dragKind === "tab"
                          ? m.shell_move_tab_to({ name: desktop.name }, { locale })
                          : m.shell_move_window_to({ name: desktop.name }, { locale })
                      }
                      className={cn(
                        "flex h-7 items-center gap-1.5 rounded-sm border border-dashed px-2 text-meta font-medium",
                        target
                          ? "border-solid border-brand bg-brand-tint-strong text-fg"
                          : "border-line-strong text-fg-2",
                        desktop.id === dragSourceDesktopId && !target && "opacity-50"
                      )}
                      data-drop-target={target ? "true" : undefined}
                      data-slot="desktop-indicator-target"
                      type="button"
                      onClick={select}
                    >
                      <IndicatorDot active={active} needsYou={needsYou} />
                      {desktop.name}
                    </button>
                  ) : (
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <Button
                            {...controlProps(control)}
                            aria-current={active ? "page" : undefined}
                            aria-disabled={canSwitchDesktop ? undefined : true}
                            aria-label={label}
                            className={cn(
                              "h-7.5 w-6 min-w-0 rounded-sm p-0 hover:bg-rail-hover focus-visible:shadow-focus-inset active:translate-y-0",
                              "group-data-popup-open/indicator:bg-rail-hover",
                              "aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
                            )}
                            data-active={active ? "true" : undefined}
                            data-needs-you={needsYou ? "true" : undefined}
                            data-slot="desktop-indicator"
                            type="button"
                            variant="ghost"
                            onClick={select}
                          />
                        }
                      >
                        <IndicatorDot active={active} needsYou={needsYou} />
                      </TooltipTrigger>
                      <TooltipContent side="bottom">{desktop.name}</TooltipContent>
                    </Tooltip>
                  )}
                </li>
              </DesktopIndicatorMenu>
            );
          })}
        </ol>
      </TooltipProvider>
    </nav>
  );
}
