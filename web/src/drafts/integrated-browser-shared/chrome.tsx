import { useEffect, useRef, useState } from "react";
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
  SearchInput,
  toast,
} from "@compozy/ui";
import {
  ArrowLeft,
  ArrowRight,
  ChevronDown,
  ChevronUp,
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
import { zoomSteps } from "@/systems/browser/mocks/browser-fixtures";
import { visit } from "./navigation";

function address(raw: string) {
  const value = raw.trim();
  if (/^(localhost|127\.0\.0\.1|\[::1\])([:/]|$)/i.test(value)) return "http://" + value;
  if (/^[a-z][\w+.-]*:/i.test(value)) return value;
  return /^[^\s/]+\.[^\s/]+/.test(value)
    ? "https://" + value
    : "https://duckduckgo.com/?q=" + encodeURIComponent(value);
}

interface ChromeProps {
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

export function BrowserChromeRow(props: ChromeProps) {
  const { profile, locked, active, more } = props;
  const devices = props.device;
  return (
    <div className="flex w-full min-w-fit items-center gap-1">
      <HistoryButtons {...props} />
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
        disabled={locked || !active}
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
        disabled={!active || props.viewer || profile === "Incognito"}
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
      <BrowserMenu {...props} />
    </div>
  );
}

function HistoryButtons(props: ChromeProps) {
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

function AddressBar(props: ChromeProps) {
  const { url, locked, active } = props;
  const [input, setInput] = useState(url);
  return (
    <InputGroup className="group/address mx-1 min-w-40 flex-1 bg-sunken">
      <InputGroupAddon>{url.startsWith("https://") ? <Lock /> : <Globe />}</InputGroupAddon>
      <InputGroupInput
        id="browser-address"
        aria-label="Address"
        value={input}
        readOnly={locked}
        placeholder="Search or enter an address"
        onChange={event => setInput(event.target.value)}
        onFocus={event => event.target.select()}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing || locked) return;
          if (event.key === "Escape") setInput(url);
          if (event.key === "Enter" && input.trim()) props.navigate(address(input));
        }}
      />
      {url && (
        <InputGroupAddon align="inline-end">
          <InputGroupButton
            aria-label="Open in system browser"
            size="icon-xs"
            disabled={!active}
            className="opacity-0 group-hover/address:opacity-100 group-focus-within/address:opacity-100"
            onClick={() => toast.info("System browser preview · " + url)}
          >
            <ExternalLink />
          </InputGroupButton>
        </InputGroupAddon>
      )}
    </InputGroup>
  );
}

function BrowserMenu(props: ChromeProps) {
  const { more, active, locked } = props;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="quiet" size="icon" aria-label="More" />}>
        <Ellipsis />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuItem onClick={() => more("find")} disabled={!active}>
          Find on page
        </DropdownMenuItem>
        <DropdownMenuItem onClick={props.reload} disabled={!active || locked}>
          Hard reload
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <PageDisplayItems {...props} /> <DropdownMenuSeparator />
        {props.desktop && active && !props.viewer && (
          <DropdownMenuItem onClick={() => more("devtools")}>
            {props.devtools ? "Close DevTools" : "Open DevTools"}
          </DropdownMenuItem>
        )}
        {!props.viewer && !props.remote && active && (
          <DropdownMenuItem disabled={locked} onClick={() => more("switch")}>
            {props.desktop ? "Switch to headless" : "Switch to desktop"}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem disabled={props.viewer} onClick={() => visit("settings", "clear")}>
          Clear cookies and cache
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => visit("settings")}>Browser settings</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function PageDisplayItems(props: ChromeProps) {
  const { zoom, locked } = props;
  const index = zoomSteps.indexOf(zoom);
  return (
    <>
      <DropdownMenuItem
        disabled={index === zoomSteps.length - 1 || locked}
        onClick={() => props.setZoom(zoomSteps[index + 1] ?? zoom)}
      >
        Zoom in · {zoom}%
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={index === 0 || locked}
        onClick={() => props.setZoom(zoomSteps[index - 1] ?? zoom)}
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

export function FindBar({
  query,
  onChange,
  close,
}: {
  query: string;
  onChange: (value: string) => void;
  close: () => void;
}) {
  const [match, setMatch] = useState(0);
  const host = useRef<HTMLDivElement>(null);
  const [count, setCount] = useState(0);
  useEffect(() => {
    const content = host.current?.parentElement?.querySelector("[data-browser-page]");
    if (!content) return;
    const selection = window.getSelection();
    const matches: Range[] = [];
    const needle = query.toLowerCase();
    if (needle) {
      const walker = document.createTreeWalker(content, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const text = node.textContent?.toLowerCase() ?? "";
        for (let i = text.indexOf(needle); i >= 0; i = text.indexOf(needle, i + needle.length)) {
          const range = document.createRange();
          range.setStart(node, i);
          range.setEnd(node, i + needle.length);
          matches.push(range);
        }
      }
    }
    setCount(matches.length);
    const current = matches[match];
    if (!current || !selection) return;
    selection.removeAllRanges();
    selection.addRange(current);
    current.startContainer.parentElement?.scrollIntoView({ block: "nearest" });
    return () => {
      if (selection.rangeCount && selection.getRangeAt(0) === current) selection.removeAllRanges();
    };
  }, [query, match]);
  const move = (delta: number) => count && setMatch((match + delta + count) % count);
  return (
    <div
      ref={host}
      className="absolute top-2 right-3 flex max-w-full items-center gap-1 rounded-md border border-line bg-popover p-2 shadow-pop"
    >
      <SearchInput
        autoFocus
        aria-label="Find on page"
        value={query}
        onChange={next => {
          setMatch(0);
          onChange(next);
        }}
        onKeyDown={event => {
          if (event.key === "Enter") move(event.shiftKey ? -1 : 1);
          if (event.key === "Escape") close();
        }}
      />
      <span className="mx-2 text-meta text-muted-foreground tabular-nums">
        {count ? match + 1 : 0}/{count}
      </span>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Previous match"
        disabled={!count}
        onClick={() => move(-1)}
      >
        <ChevronUp />
      </Button>
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label="Next match"
        disabled={!count}
        onClick={() => move(1)}
      >
        <ChevronDown />
      </Button>
      <Button variant="quiet" size="icon-sm" aria-label="Close find" onClick={close}>
        <X />
      </Button>
    </div>
  );
}
