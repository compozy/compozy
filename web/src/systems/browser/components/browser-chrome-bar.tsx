import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useState, type ReactNode, type Ref } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuShortcut,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  Pill,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  Kbd,
  useMeasure,
  toast,
} from "@compozy/ui";
import {
  ArrowLeft,
  ArrowRight,
  Ellipsis,
  History,
  ImageIcon,
  MousePointerClick,
  RotateCw,
  Smartphone,
  X,
  Minus,
  Plus,
  ShieldCheck,
} from "@compozy/ui/icons";
import { BrowserSiteIcon } from "./browser-site-icon";
import { browserAddress } from "../lib/browser-address";

import { nextBrowserZoom } from "../hooks/use-browser-window";
export interface BrowserChromeBarProps {
  canUseDesktop: boolean;
  protectedPage: boolean;
  url: string;
  favicon?: string;
  desktop: boolean;
  remote: boolean;
  profile?: string;
  incognito?: boolean;
  viewer: boolean;
  locked: boolean;
  loading: boolean;
  active: boolean;
  drawer: boolean;
  device: boolean;
  annotating: boolean;
  devtools: boolean;
  zoom: number;
  appearance: string;
  back?: () => void;
  forward?: () => void;
  navigate: (url: string) => void;
  reload: () => void;
  stop?: () => void;
  more: (action: string) => void;
  setZoom: (value: number) => void;
  setAppearance: (value: string) => void;
  addressRef?: Ref<HTMLInputElement>;
  downloads?: ReactNode;
  onClose?: () => void;
  onRelease?: () => void;
}

function pageActions(p: BrowserChromeBarProps, locale: Locale = getLocale()) {
  return [
    {
      id: "annotate",
      label: m.browser_annotate({}, { locale }),
      icon: MousePointerClick,
      pressed: p.annotating,
      disabled: (!p.annotating && p.locked) || !p.active,
      min: 400,
    },
    {
      id: "screenshot",
      label: m.browser_screenshot({}, { locale }),
      icon: ImageIcon,
      disabled: !p.active || p.locked || p.protectedPage || p.incognito,
      min: 480,
    },
    {
      id: "device",
      label: m.browser_device_toolbar({}, { locale }),
      icon: Smartphone,
      pressed: p.device,
      disabled: !p.active || p.locked,
      min: 540,
    },
    {
      id: "journal",
      label: m.browser_journal_and_logs({}, { locale }),
      icon: History,
      pressed: p.drawer,
      disabled: false,
      min: 600,
    },
  ];
}

export function BrowserChromeBar(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const [row, { width }] = useMeasure<HTMLDivElement>();
  const named = props.profile && props.profile !== "default";
  const space = width - (named && width >= 540 ? 96 : 0) - (props.downloads ? 60 : 0);
  const actions = pageActions(props, locale);
  const visible: typeof actions = [];
  const overflow: typeof actions = [];
  for (const item of actions) {
    if (space < item.min) overflow.push(item);
    else if (item.id !== "journal") visible.push(item);
  }
  return (
    <div ref={row} className="flex h-10 min-w-0 flex-1 items-center gap-1">
      <BrowserHistoryButtons {...props} />
      {named && width >= 540 && (
        <Pill form="hollow" className="max-w-24 truncate">
          {props.profile}
        </Pill>
      )}
      <AddressBar {...props} />
      {visible.map(item => (
        <Tooltip key={item.id}>
          <TooltipTrigger
            render={
              <Button
                variant="quiet"
                size={item.id === "annotate" && space >= 620 ? "sm" : "icon"}
                data-browser-action={item.id}
                aria-label={item.label}
                aria-pressed={item.pressed}
                disabled={item.disabled}
                onClick={() => props.more(item.id)}
              />
            }
          >
            <item.icon />
            {item.id === "annotate" && space >= 620 && item.label}
          </TooltipTrigger>
          <TooltipContent>{item.label}</TooltipContent>
        </Tooltip>
      ))}
      {props.downloads}
      {space >= 600 && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant="quiet"
                size="icon"
                data-browser-action="journal"
                aria-label={m.browser_journal_and_logs({}, { locale })}
                aria-pressed={props.drawer}
                onClick={() => props.more("journal")}
              />
            }
          >
            <History />
          </TooltipTrigger>
          <TooltipContent>{m.browser_journal_and_logs({}, { locale })}</TooltipContent>
        </Tooltip>
      )}
      <DropdownMenu>
        <Tooltip>
          <TooltipTrigger
            render={
              <DropdownMenuTrigger
                render={
                  <Button
                    variant="quiet"
                    size="icon"
                    data-browser-action="more"
                    aria-label={m.browser_more({}, { locale })}
                  />
                }
              />
            }
          >
            <Ellipsis />
          </TooltipTrigger>
          <TooltipContent>{m.browser_more({}, { locale })}</TooltipContent>
        </Tooltip>
        <DropdownMenuContent align="end" className="w-64">
          {named && width < 540 && (
            <DropdownMenuGroup>
              <DropdownMenuLabel>{props.profile}</DropdownMenuLabel>
            </DropdownMenuGroup>
          )}
          {overflow.map(item => (
            <DropdownMenuItem
              key={item.id}
              disabled={item.disabled}
              onClick={() => props.more(item.id)}
            >
              <item.icon />
              {item.label}
            </DropdownMenuItem>
          ))}
          <BrowserMenuItems {...props} />
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

function BrowserHistoryButtons(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const actions = [
    { label: m.browser_back({}, { locale }), key: "⌘[", icon: ArrowLeft, run: props.back },
    { label: m.browser_forward({}, { locale }), key: "⌘]", icon: ArrowRight, run: props.forward },
    {
      label: props.loading ? m.browser_stop({}, { locale }) : m.browser_reload({}, { locale }),
      key: props.loading ? undefined : "⌘R",
      icon: props.loading ? X : RotateCw,
      run: props.loading ? props.stop : props.reload,
    },
  ];
  return actions.map(({ label, key, icon: Icon, run }) => (
    <Tooltip key={label}>
      <TooltipTrigger
        render={
          <Button
            variant="quiet"
            size="icon"
            aria-label={label}
            disabled={props.locked || !run || !props.active}
            onClick={run}
          />
        }
      >
        <Icon />
      </TooltipTrigger>
      <TooltipContent>
        {label}
        {key && <Kbd>{key}</Kbd>}
      </TooltipContent>
    </Tooltip>
  ));
}

function AddressBar(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { url, locked, zoom } = props;
  const [draft, setDraft] = useState<string>();
  return (
    <InputGroup
      className={props.incognito ? "min-w-0 flex-1 bg-info-tint" : "min-w-0 flex-1 bg-sunken"}
    >
      <InputGroupAddon>
        {props.incognito ? <ShieldCheck /> : <BrowserSiteIcon src={props.favicon} />}
      </InputGroupAddon>
      <Tooltip>
        <TooltipTrigger
          render={
            <InputGroupInput
              ref={props.addressRef}
              data-browser-address=""
              aria-label={m.browser_address({}, { locale })}
              aria-keyshortcuts="Meta+L Control+L"
              value={draft ?? url}
              readOnly={locked}
              placeholder={m.browser_search_or_enter_an_address({}, { locale })}
              onChange={event => setDraft(event.target.value)}
              onFocus={event => {
                setDraft(event.target.value);
                event.target.select();
              }}
              onBlur={() => setDraft(undefined)}
              onKeyDown={event => {
                if (event.nativeEvent.isComposing) return;
                if (event.key === "Escape") {
                  setDraft(url);
                  event.stopPropagation();
                }
                if (event.key === "Enter" && !locked && event.currentTarget.value.trim()) {
                  props.navigate(event.currentTarget.value);
                  event.currentTarget.blur();
                }
              }}
            />
          }
        />
        <TooltipContent>
          {m.browser_address({}, { locale })}
          <Kbd>⌘L</Kbd>
        </TooltipContent>
      </Tooltip>
      {zoom !== 100 && (
        <InputGroupAddon align="inline-end">
          <Tooltip>
            <TooltipTrigger
              render={
                <InputGroupButton
                  size="xs"
                  aria-label={m.browser_reset_zoom({}, { locale })}
                  disabled={locked}
                  onClick={() => props.setZoom(100)}
                />
              }
            >
              {zoom}%
            </TooltipTrigger>
            <TooltipContent>
              {m.browser_reset_zoom({}, { locale })}
              <Kbd>⌘0</Kbd>
            </TooltipContent>
          </Tooltip>
        </InputGroupAddon>
      )}
    </InputGroup>
  );
}

function BrowserMenuItems(p: BrowserChromeBarProps) {
  const locale = useLocale();

  const { more, locked } = p;
  const safe = /^https?:\/\//i.test(p.url) ? browserAddress(p.url) : null;
  return (
    <>
      <DropdownMenuItem
        onClick={() => more("find")}
        disabled={!p.active || locked || p.protectedPage}
      >
        {m.browser_find_on_page({}, { locale })}
        <DropdownMenuShortcut>⌘F</DropdownMenuShortcut>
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

  const { more, locked } = p;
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
          <DropdownMenuShortcut>⌘W</DropdownMenuShortcut>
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

  const { zoom, locked } = p;
  return (
    <div className="flex items-center gap-1 px-2 py-1 text-small-body">
      <span className="mr-auto">{m.browser_zoom({}, { locale })}</span>
      {[
        { delta: -1, label: m.browser_zoom_out({}, { locale }), key: "⌘−" },
        { delta: 0, label: m.browser_reset_zoom({}, { locale }), key: "⌘0" },
        { delta: 1, label: m.browser_zoom_in_label({}, { locale }), key: "⌘+" },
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
                  disabled={locked || value === undefined || value === zoom}
                  onClick={() => {
                    if (value !== undefined) p.setZoom(value);
                  }}
                />
              }
            >
              {delta === 0 ? zoom + "%" : delta > 0 ? <Plus /> : <Minus />}
            </TooltipTrigger>
            <TooltipContent>
              {label} <Kbd>{key}</Kbd>
            </TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
}
