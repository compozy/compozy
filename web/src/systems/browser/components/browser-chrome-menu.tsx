import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import {
  Button,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  Kbd,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";
import { Minus, Plus } from "@compozy/ui/icons";
import { browserAddress } from "../lib/browser-address";
import { fixedBrowserShortcuts } from "../lib/browser-shortcut-labels";
import { nextBrowserZoom } from "../lib/browser-zoom";
import type { BrowserChromeBarProps } from "./browser-chrome-bar";

/** The content of the More menu, after the actions that the toolbar has no room for. */
export function BrowserChromeMenuItems(p: BrowserChromeBarProps) {
  const locale = useLocale();

  const { more, locked, shortcuts = fixedBrowserShortcuts } = p;
  const safe = /^https?:\/\//i.test(p.url) ? browserAddress(p.url) : null;
  return (
    <>
      <DropdownMenuItem
        onClick={() => more("find")}
        disabled={!p.active || (locked && !p.passive) || p.protectedPage}
      >
        {m.browser_find_on_page({}, { locale })}
        {shortcuts.find && <DropdownMenuShortcut>{shortcuts.find}</DropdownMenuShortcut>}
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={!safe}
        onClick={() =>
          void navigator.clipboard
            .writeText(p.url)
            .catch(() => toast.error(m.browser_could_not_copy_the_address({}, { locale })))
        }
      >
        {m.browser_copy_address({}, { locale })}
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={!safe}
        onClick={() => {
          if (safe) window.open(safe, "_blank", "noopener,noreferrer");
        }}
      >
        {m.browser_open_in_system_browser({}, { locale })}
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <BrowserZoomMenu {...p} />
      <DropdownMenuGroup>
        <DropdownMenuLabel>{m.browser_appearance_label({}, { locale })}</DropdownMenuLabel>
        <DropdownMenuRadioGroup
          value={p.appearance}
          onValueChange={v => p.setAppearance(String(v))}
        >
          {(["System", "Light", "Dark"] as const).map(mode => (
            <DropdownMenuRadioItem key={mode} value={mode} disabled={locked}>
              {
                {
                  System: m.browser_system({}, { locale }),
                  Light: m.browser_light({}, { locale }),
                  Dark: m.browser_dark({}, { locale }),
                }[mode]
              }
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuGroup>
      <DropdownMenuSeparator />
      <BrowserRuntimeItems {...p} />
    </>
  );
}
function BrowserRuntimeItems(p: BrowserChromeBarProps) {
  const locale = useLocale();

  const { more, locked, shortcuts = fixedBrowserShortcuts } = p;
  return (
    <>
      {p.onRelease && (
        <DropdownMenuItem disabled={locked || !p.active} onClick={p.onRelease}>
          {m.browser_release_control({}, { locale })}
        </DropdownMenuItem>
      )}
      <BrowserDesktopItems {...p} />
      <DropdownMenuItem onClick={() => more("settings")}>
        {m.browser_browser_settings({}, { locale })}
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      {!p.viewer && !p.incognito && (
        <DropdownMenuItem variant="destructive" disabled={locked} onClick={() => more("clear")}>
          {m.browser_clear_cookies_and_cache_2({}, { locale })}
        </DropdownMenuItem>
      )}
      {p.onClose && (
        <DropdownMenuItem onClick={p.onClose}>
          {m.browser_close_tab({}, { locale })}
          {shortcuts.close && <DropdownMenuShortcut>{shortcuts.close}</DropdownMenuShortcut>}
        </DropdownMenuItem>
      )}
    </>
  );
}

function BrowserDesktopItems(p: BrowserChromeBarProps) {
  const locale = useLocale();

  if (p.viewer) return null;
  return (
    <>
      {p.active && p.canUseDesktop && p.desktop && (
        <DropdownMenuItem disabled={p.annotating} onClick={() => p.more("devtools")}>
          {p.devtools
            ? m.browser_close_devtools({}, { locale })
            : m.browser_open_devtools({}, { locale })}
        </DropdownMenuItem>
      )}
      {!p.incognito && !p.remote && (p.desktop || p.canUseDesktop) && (
        <DropdownMenuItem disabled={p.locked} onClick={() => p.more("switch")}>
          {p.desktop
            ? m.browser_switch_to_streamed({}, { locale })
            : m.browser_use_this_computer({}, { locale })}
        </DropdownMenuItem>
      )}
    </>
  );
}

function BrowserZoomMenu(p: BrowserChromeBarProps) {
  const locale = useLocale();

  const { zoom, shortcuts = fixedBrowserShortcuts } = p;
  return (
    <div className="flex items-center gap-1 px-2 py-1 text-small-body">
      <span className="mr-auto">{m.browser_zoom({}, { locale })}</span>
      {[
        { delta: -1, label: m.browser_zoom_out({}, { locale }), key: shortcuts.zoomOut },
        { delta: 0, label: m.browser_reset_zoom({}, { locale }), key: shortcuts.zoomReset },
        { delta: 1, label: m.browser_zoom_in_label({}, { locale }), key: shortcuts.zoomIn },
      ].map(({ delta, label, key }) => {
        const value = nextBrowserZoom(zoom, delta);
        return (
          <Tooltip key={label}>
            <TooltipTrigger
              render={
                <Button
                  size={delta ? "icon-sm" : "sm"}
                  variant="ghost"
                  aria-label={label}
                  disabled={(p.locked && !p.passive) || value === undefined || value === zoom}
                  onClick={() => {
                    if (value !== undefined) p.setZoom(value);
                  }}
                />
              }
            >
              {delta === 0 ? zoom + "%" : delta > 0 ? <Plus /> : <Minus />}
            </TooltipTrigger>
            <TooltipContent>
              {label} {key && <Kbd>{key}</Kbd>}
            </TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
}
