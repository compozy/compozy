import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import type { ReactNode, Ref } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
  Kbd,
  Pill,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  useMeasure,
} from "@compozy/ui";
import {
  ArrowLeft,
  ArrowRight,
  Ellipsis,
  History,
  ImageIcon,
  MessageSquarePlus,
  MousePointerClick,
  RotateCw,
  Smartphone,
  X,
} from "@compozy/ui/icons";
import type { BrowserChipProps } from "../hooks/use-browser-control-state";
import type { AddressSources } from "../lib/browser-address-suggestions";
import { fixedBrowserShortcuts, type BrowserShortcutLabels } from "../lib/browser-shortcut-labels";
import type { BlockedPopup } from "./browser-blocked-popups";
import { BrowserChromeAddress } from "./browser-chrome-address";
import { BrowserChromeMenuItems } from "./browser-chrome-menu";
import { BrowserControlChip } from "./browser-control-chip";
import { BrowserLoadStatus, type BrowserLoadStatusProps } from "./browser-load-progress";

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
  /** An agent has control, but the operator can find, zoom and copy. */
  passive?: boolean;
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
  /** Receives a complete HTTP or HTTPS address. */
  navigate: (url: string) => void;
  reload: () => void;
  stop?: () => void;
  more: (action: string) => void;
  /** Attaches an image of the page to the conversation. Absent when no composer can receive it. */
  onAddScreenshot?: () => void;
  setZoom: (value: number) => void;
  setAppearance: (value: string) => void;
  addressRef?: Ref<HTMLInputElement>;
  onAddressFocusChange?: (focused: boolean) => void;
  /** Suggestions of the address field, without the current tab. */
  places?: AddressSources;
  searchUrl?: string;
  onOpenTab?: (id: string) => void;
  /** Pages that the current page tried to open without the operator. */
  popups?: readonly BlockedPopup[];
  onOpenPopup?: (popup: BlockedPopup) => void;
  shortcuts?: BrowserShortcutLabels;
  downloads?: ReactNode;
  /** Who has control of the page. Absent on a page that no agent used. */
  control?: BrowserChipProps;
  load?: BrowserLoadStatusProps;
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
      disabled: !p.active || p.viewer || p.protectedPage || p.incognito,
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

/** Below this width the control action leaves the address too short to name the site. */
const TIGHT_WIDTH = 480;

/**
 * A tight bar gives the space of history actions to the address. Under the lock of an agent, Back,
 * Forward and Reload do nothing, so all three go. While the operator has control, only Forward goes
 * to the menu. The width is zero until the bar has a layout.
 */
function isTight({ control }: BrowserChromeBarProps, width: number) {
  return Boolean(control?.onAction) && width > 0 && width < TIGHT_WIDTH;
}

/** The part of the bar that the chip and a slow load take. The page actions give their space first. */
function statusWidth({ control, load }: BrowserChromeBarProps, width: number) {
  const chip = control ? (width >= 576 ? 120 : 32) + (control.onAction ? 100 : 0) : 0;
  const stall = load?.stage === "stalled" ? (width >= 672 ? 200 : 0) + 56 : 0;
  return chip + stall;
}

export function BrowserChromeBar(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const [row, { width }] = useMeasure<HTMLDivElement>();
  const named = Boolean(props.profile) && props.profile !== "default";
  const space =
    width -
    (named && width >= 540 ? 96 : 0) -
    (props.downloads ? 60 : 0) -
    statusWidth(props, width);
  const tight = isTight(props, width);
  const actions = pageActions(props, locale);
  const overflow = actions.filter(item => space < item.min);
  const visible = actions.filter(item => space >= item.min && item.id !== "journal");
  const journal = actions.find(item => item.id === "journal");
  return (
    <div ref={row} className="@container/browser-bar flex h-10 min-w-0 flex-1 items-center gap-1">
      {!(tight && props.locked) && <BrowserHistoryButtons {...props} tight={tight} />}
      {named && width >= 540 && (
        <Pill form="hollow" className="max-w-24 truncate">
          {props.profile}
        </Pill>
      )}
      <BrowserChromeAddress {...props} />
      <BrowserControlChip chip={props.control} />
      {props.load && <BrowserLoadStatus {...props.load} />}
      {visible.map(item => (
        <BrowserActionButton
          key={item.id}
          item={item}
          named={item.id === "annotate" && space >= 620}
          more={props.more}
        />
      ))}
      {props.downloads}
      {journal && space >= journal.min && <BrowserActionButton item={journal} more={props.more} />}
      <BrowserMoreMenu
        {...props}
        overflow={overflow}
        profileHidden={named && width < 540}
        forwardHidden={tight && !props.locked}
      />
    </div>
  );
}

function BrowserMoreMenu({
  overflow,
  profileHidden,
  forwardHidden,
  ...props
}: BrowserChromeBarProps & {
  /** The page actions that do not fit in the bar. */
  overflow: ReturnType<typeof pageActions>;
  profileHidden: boolean;
  forwardHidden: boolean;
}) {
  const locale = useLocale();
  // The conversation action goes after Screenshot, or first when Screenshot is in the bar.
  const afterScreenshot = overflow.findIndex(item => item.id === "screenshot") + 1;
  return (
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
        {profileHidden && (
          <DropdownMenuGroup>
            <DropdownMenuLabel>{props.profile}</DropdownMenuLabel>
          </DropdownMenuGroup>
        )}
        {forwardHidden && (
          <DropdownMenuItem disabled={!props.forward || !props.active} onClick={props.forward}>
            <ArrowRight />
            {m.browser_forward({}, { locale })}
          </DropdownMenuItem>
        )}
        <BrowserOverflowItems items={overflow.slice(0, afterScreenshot)} more={props.more} />
        {props.onAddScreenshot && (
          <DropdownMenuItem disabled={!props.active} onClick={props.onAddScreenshot}>
            <MessageSquarePlus />
            {m.browser_add_screenshot_to_conversation({}, { locale })}
          </DropdownMenuItem>
        )}
        <BrowserOverflowItems items={overflow.slice(afterScreenshot)} more={props.more} />
        <BrowserChromeMenuItems {...props} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function BrowserActionButton({
  item,
  named = false,
  more,
}: {
  item: ReturnType<typeof pageActions>[number];
  /** The button shows its name beside the icon. */
  named?: boolean;
  more: (action: string) => void;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant="quiet"
            size={named ? "sm" : "icon"}
            data-browser-action={item.id}
            aria-label={item.label}
            aria-pressed={item.pressed}
            disabled={item.disabled}
            onClick={() => more(item.id)}
          />
        }
      >
        <item.icon />
        {named && item.label}
      </TooltipTrigger>
      <TooltipContent>{item.label}</TooltipContent>
    </Tooltip>
  );
}

function BrowserOverflowItems({
  items,
  more,
}: {
  items: ReturnType<typeof pageActions>;
  more: (action: string) => void;
}) {
  return items.map(item => (
    <DropdownMenuItem key={item.id} disabled={item.disabled} onClick={() => more(item.id)}>
      <item.icon />
      {item.label}
    </DropdownMenuItem>
  ));
}

function BrowserHistoryButtons({
  tight,
  ...props
}: BrowserChromeBarProps & {
  /** Forward is in the menu. */
  tight: boolean;
}) {
  const locale = useLocale();

  const { shortcuts = fixedBrowserShortcuts } = props;
  const actions = [
    {
      id: "back",
      label: m.browser_back({}, { locale }),
      key: shortcuts.back,
      icon: ArrowLeft,
      run: props.back,
    },
    {
      id: "forward",
      label: m.browser_forward({}, { locale }),
      key: shortcuts.forward,
      icon: ArrowRight,
      run: props.forward,
    },
    {
      // Reload and Stop are one button, so it keeps the focus when a load starts or ends.
      id: "load",
      label: props.loading ? m.browser_stop({}, { locale }) : m.browser_reload({}, { locale }),
      key: props.loading ? undefined : shortcuts.reload,
      icon: props.loading ? X : RotateCw,
      run: props.loading ? props.stop : props.reload,
    },
  ];
  const shown = tight ? actions.filter(({ id }) => id !== "forward") : actions;
  return shown.map(({ id, label, key, icon: Icon, run }) => (
    <Tooltip key={id}>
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
