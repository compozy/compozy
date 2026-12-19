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
  const { profile, locked, active, more } = props;
  const devices = props.device;
  return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      <div className="no-scrollbar flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        <BrowserHistoryButtons {...props} />
        {profile && (
          <Pill form="hollow" title="Browser profile">
            {profile}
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
          Annotate
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label="Screenshot"
          title="Screenshot"
          disabled={!active || locked || props.protectedPage || profile === "Incognito"}
          onClick={() => more("screenshot")}
        >
          <ImageIcon />
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label="Device toolbar"
          title="Device toolbar"
          aria-pressed={devices}
          disabled={!active || locked}
          onClick={() => more("device")}
        >
          <Smartphone />
        </Button>
        <Button
          variant="quiet"
          size="icon"
          aria-label="Journal and logs"
          title="Journal and logs"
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
  const { loading, locked, url } = props;
  return (
    <>
      <Button
        variant="quiet"
        size="icon"
        aria-label="Back"
        disabled={locked || !url}
        onClick={props.back}
      >
        <ArrowLeft />
      </Button>
      <Button
        variant="quiet"
        size="icon"
        aria-label="Forward"
        disabled={locked || !props.forward}
        onClick={props.forward}
      >
        <ArrowRight />
      </Button>
      <Button
        variant="quiet"
        size="icon"
        aria-label={loading ? "Stop" : "Reload"}
        disabled={locked || !url}
        onClick={props.reload}
      >
        {loading ? <X /> : <RotateCw />}
      </Button>
    </>
  );
}

function AddressBar(props: BrowserChromeBarProps) {
  const { url, locked, active } = props;
  const [input, setInput] = useState(url);
  return (
    <InputGroup className="group/address mx-1 min-w-40 flex-1 bg-sunken">
      <InputGroupAddon>{url.startsWith("https://") ? <Lock /> : <Globe />}</InputGroupAddon>
      <InputGroupInput
        data-browser-address=""
        aria-label="Address"
        value={input}
        readOnly={locked}
        placeholder="Search or enter an address"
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
            aria-label="Open in system browser"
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
  const { more, active, locked } = props;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="quiet" size="icon" aria-label="More" />}>
        <Ellipsis />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuItem
          onClick={() => more("find")}
          disabled={!active || locked || props.protectedPage}
        >
          Find on page
        </DropdownMenuItem>
        <DropdownMenuItem onClick={props.reload} disabled={!active || locked}>
          Reload page
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <PageDisplayItems {...props} /> <DropdownMenuSeparator />
        <RuntimeMenuItems {...props} />
        <DropdownMenuItem
          disabled={locked || props.profile === "Incognito"}
          onClick={() => more("clear")}
        >
          Clear cookies and cache
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => more("settings")}>Browser settings</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function RuntimeMenuItems(props: BrowserChromeBarProps) {
  const { more, locked } = props;
  if (!props.active || props.viewer) return null;
  return (
    <>
      {props.canUseDesktop && props.desktop && (
        <DropdownMenuItem disabled={props.annotating} onClick={() => more("devtools")}>
          {props.devtools ? "Close DevTools" : "Open DevTools"}
        </DropdownMenuItem>
      )}
      {!props.remote && (props.desktop || props.canUseDesktop) && (
        <DropdownMenuItem disabled={locked} onClick={() => more("switch")}>
          {props.desktop ? "Switch to headless" : "Switch to desktop"}
        </DropdownMenuItem>
      )}
    </>
  );
}

function PageDisplayItems(props: BrowserChromeBarProps) {
  const { zoom, locked } = props;
  const larger = zoomSteps.find(step => step > zoom);
  const smaller = zoomSteps.filter(step => step < zoom).at(-1);
  return (
    <>
      <DropdownMenuItem
        disabled={larger === undefined || locked}
        onClick={() => props.setZoom(larger ?? zoom)}
      >
        Zoom in · {zoom}%
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={smaller === undefined || locked}
        onClick={() => props.setZoom(smaller ?? zoom)}
      >
        Zoom out
      </DropdownMenuItem>
      {["System", "Light", "Dark"].map(mode => (
        <DropdownMenuItem key={mode} disabled={locked} onClick={() => props.setAppearance(mode)}>
          Appearance · {mode}
          {props.appearance === mode ? " ✓" : ""}
        </DropdownMenuItem>
      ))}
    </>
  );
}
