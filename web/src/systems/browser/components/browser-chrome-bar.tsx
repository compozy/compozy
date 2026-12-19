import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
  Pill,
} from "@compozy/ui";
import {
  ArrowLeft,
  ArrowRight,
  Ellipsis,
  ExternalLink,
  Globe,
  History,
  ImageIcon,
  Lock,
  MousePointerClick,
  RotateCw,
  Smartphone,
  X,
} from "@compozy/ui/icons";
import { browserAddress } from "../lib/browser-address";
const zoomSteps = [25, 33, 50, 67, 75, 80, 90, 100, 110, 125, 150, 175, 200, 250, 300, 400, 500];
export interface BrowserChromeBarProps {
  canUseDesktop: boolean;
  protectedPage: boolean;
  url: string;
  desktop: boolean;
  remote: boolean;
  profile?: string;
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
  back: () => void;
  forward?: () => void;
  navigate: (url: string) => void;
  reload: () => void;
  more: (action: string) => void;
  setZoom: (value: number) => void;
  setAppearance: (value: string) => void;
}

export function BrowserChromeBar(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { profile, locked, active, more } = props;
  const devices = props.device;
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      <div className="no-scrollbar flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        <BrowserHistoryButtons {...props} />
        {profile && (
          <Pill form="hollow" title={m.browser_browser_profile({}, { locale })}>
            {profile === "Incognito" ? m.browser_incognito({}, { locale }) : profile}
          </Pill>
        )}
        <AddressBar key={props.url} {...props} />
        <Button
          size="sm"
          variant="ghost"
          aria-pressed={props.annotating}
          disabled={(!props.annotating && locked) || !active}
          onClick={() => more("annotate")}
        >
          <MousePointerClick />
          {m.browser_annotate({}, { locale })}
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label={m.browser_screenshot({}, { locale })}
          title={m.browser_screenshot({}, { locale })}
          disabled={!active || locked || props.protectedPage || profile === "Incognito"}
          onClick={() => more("screenshot")}
        >
          <ImageIcon />
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label={m.browser_device_toolbar({}, { locale })}
          title={m.browser_device_toolbar({}, { locale })}
          aria-pressed={devices}
          disabled={!active || locked}
          onClick={() => more("device")}
        >
          <Smartphone />
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label={m.browser_journal_and_logs({}, { locale })}
          title={m.browser_journal_and_logs({}, { locale })}
          aria-pressed={props.drawer}
          onClick={() => more("journal")}
        >
          <History />
        </Button>
      </div>
      <BrowserMenu {...props} />
    </div>
  );
}

export function BrowserHistoryButtons(
  props: Pick<BrowserChromeBarProps, "loading" | "locked" | "url" | "back" | "forward" | "reload">
) {
  const locale = useLocale();

  const { loading, locked, url } = props;
  return (
    <>
      <Button
        variant="quiet"
        size="icon"
        aria-label={m.browser_back({}, { locale })}
        disabled={locked || !url}
        onClick={props.back}
      >
        <ArrowLeft />
      </Button>
      <Button
        variant="quiet"
        size="icon"
        aria-label={m.browser_forward({}, { locale })}
        disabled={locked || !props.forward}
        onClick={props.forward}
      >
        <ArrowRight />
      </Button>
      <Button
        variant="quiet"
        size="icon"
        aria-label={loading ? m.browser_stop({}, { locale }) : m.browser_reload({}, { locale })}
        disabled={locked || !url}
        onClick={props.reload}
      >
        {loading ? <X /> : <RotateCw />}
      </Button>
    </>
  );
}

function AddressBar(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { url, locked, active } = props;
  const [input, setInput] = useState(url);
  return (
    <InputGroup className="group/address mx-1 min-w-40 flex-1 bg-sunken">
      <InputGroupAddon>{url.startsWith("https://") ? <Lock /> : <Globe />}</InputGroupAddon>
      <InputGroupInput
        data-browser-address=""
        aria-label={m.browser_address({}, { locale })}
        value={input}
        readOnly={locked}
        placeholder={m.browser_search_or_enter_an_address({}, { locale })}
        onChange={event => setInput(event.target.value)}
        onFocus={event => event.target.select()}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing || locked) return;
          if (event.key === "Escape") setInput(url);
          if (event.key === "Enter" && input.trim()) props.navigate(input);
        }}
      />
      {url && (
        <InputGroupAddon align="inline-end">
          <InputGroupButton
            aria-label={m.browser_open_in_system_browser({}, { locale })}
            size="icon-xs"
            disabled={!active}
            className="opacity-0 group-hover/address:opacity-100 group-focus-within/address:opacity-100"
            onClick={() => {
              const safe = browserAddress(url);
              if (safe && /^https?:\/\//i.test(url))
                window.open(safe, "_blank", "noopener,noreferrer");
            }}
          >
            <ExternalLink />
          </InputGroupButton>
        </InputGroupAddon>
      )}
    </InputGroup>
  );
}

function BrowserMenu(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { more, active, locked } = props;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={<Button variant="quiet" size="icon" aria-label={m.browser_more({}, { locale })} />}
      >
        <Ellipsis />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuItem
          onClick={() => more("find")}
          disabled={!active || locked || props.protectedPage}
        >
          {m.browser_find_on_page({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={props.reload} disabled={!active || locked}>
          {m.browser_reload_page({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <PageDisplayItems {...props} /> <DropdownMenuSeparator />
        <RuntimeMenuItems {...props} />
        <DropdownMenuItem
          disabled={locked || props.profile === "Incognito"}
          onClick={() => more("clear")}
        >
          {m.browser_clear_cookies_and_cache_2({}, { locale })}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => more("settings")}>
          {m.browser_browser_settings({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function RuntimeMenuItems(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { more, locked } = props;
  if (!props.active || props.viewer) return null;
  return (
    <>
      {props.canUseDesktop && props.desktop && (
        <DropdownMenuItem disabled={props.annotating} onClick={() => more("devtools")}>
          {props.devtools
            ? m.browser_close_devtools({}, { locale })
            : m.browser_open_devtools({}, { locale })}
        </DropdownMenuItem>
      )}
      {!props.remote && (props.desktop || props.canUseDesktop) && (
        <DropdownMenuItem disabled={locked} onClick={() => more("switch")}>
          {props.desktop
            ? m.browser_switch_to_headless({}, { locale })
            : m.browser_switch_to_desktop({}, { locale })}
        </DropdownMenuItem>
      )}
    </>
  );
}

function PageDisplayItems(props: BrowserChromeBarProps) {
  const locale = useLocale();

  const { zoom, locked } = props;
  const larger = zoomSteps.find(step => step > zoom);
  const smaller = zoomSteps.filter(step => step < zoom).at(-1);
  return (
    <>
      <DropdownMenuItem
        disabled={larger === undefined || locked}
        onClick={() => props.setZoom(larger ?? zoom)}
      >
        {m.browser_zoom_in({}, { locale })} {zoom}%
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={smaller === undefined || locked}
        onClick={() => props.setZoom(smaller ?? zoom)}
      >
        {m.browser_zoom_out({}, { locale })}
      </DropdownMenuItem>
      {Object.entries({
        System: m.browser_system({}, { locale }),
        Light: m.browser_light({}, { locale }),
        Dark: m.browser_dark({}, { locale }),
      }).map(([mode, modeLabel]) => (
        <DropdownMenuItem key={mode} disabled={locked} onClick={() => props.setAppearance(mode)}>
          {m.browser_appearance({}, { locale })} {modeLabel}
          {props.appearance === mode ? " ✓" : ""}
        </DropdownMenuItem>
      ))}
    </>
  );
}
