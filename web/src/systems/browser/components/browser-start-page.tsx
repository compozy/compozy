import { QuickLinks } from "./browser-start-links";
import { useEffect, useId, useRef, useState } from "react";
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Empty,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  Kbd,
  ListGroup,
  ListingRow,
  ListingRowSkeleton,
  Spinner,
  formatRelativeTime,
} from "@compozy/ui";
import {
  AlertCircle,
  Check,
  ChevronDown,
  Globe,
  History,
  KeyRound,
  ServerIcon,
} from "@compozy/ui/icons";
import { BrowserSiteIcon } from "./browser-site-icon";
import { browserAddress, browserLocation, directAddress } from "../lib/browser-address";
import { BrowserStartTabs, type StartTab } from "./browser-start-tabs";
import { EngineProgress, HostSetup } from "./engine-status";

export interface StartLink {
  title: string;
  url: string;
  detail: string;
}
export interface StartProps {
  tabs: StartTab[];
  servers: StartLink[];
  recent: StartLink[];
  profiles: { id: string; name: string }[];
  profile: string;
  initialUrl?: string;
  searchUrl?: string;
  readOnly?: boolean;
  focused?: boolean;
  loading?: boolean;
  noProject?: boolean;
  opening?: boolean;
  closing?: boolean;
  listError?: boolean;
  error?: string;
  openError?: string;
  onEdit?: () => void;
  setup?: string;
  installing?: { bytes_downloaded: number; bytes_total: number };
  queued?: boolean;
  limit?: boolean;
  onProfile: (value: string) => void;
  onOpen: (url: string) => void;
  onClose: (ids: string[]) => Promise<void>;
  onOpenTab: (id: string) => void;
  onJournal: (tabId?: string, kind?: string) => void;
  onSettings: () => void;
  onRetry: () => void;
  onReload: () => void;
  onChoose?: () => void;
  profileAction?: React.ReactNode;
}
export function BrowserStartPage(props: StartProps) {
  const [input, setInput] = useState(props.initialUrl ?? "");

  const term = input.trim().toLowerCase();
  const matches = (item: StartTab | StartLink) =>
    [item.title, browserLocation(item.url).path, "session" in item ? item.session : ""].some(s =>
      s?.toLowerCase().includes(term)
    );
  const tabs = props.limit ? props.tabs : props.tabs.filter(matches);

  const first = !props.tabs.length && !props.loading && !props.listError;
  if (props.noProject)
    return (
      <Empty
        icon={Globe}
        title="Choose a project to use Browser"
        action={props.onChoose && <Button onClick={props.onChoose}>Choose project</Button>}
      />
    );
  return (
    <div className="min-h-0 flex-1 overflow-y-auto bg-canvas [container-type:size]">
      <div
        className="mx-auto flex min-h-full w-full max-w-3xl flex-col gap-8 px-6 pt-10 pb-10"
        style={{ paddingTop: first ? "18cqh" : undefined }}
      >
        <div className="sticky top-0 z-10 bg-canvas py-2">
          <AddressField
            {...props}
            input={input}
            onInput={value => {
              props.onEdit?.();
              setInput(value);
            }}
            tabs={tabs}
            recent={props.recent.filter(matches)}
            servers={props.servers.filter(matches)}
          />
        </div>
        <PendingSignIns {...props} />
        <EngineNotice {...props} />
        <StartResults
          props={props}
          tabs={tabs}
          first={first}
          onClear={() => {
            props.onEdit?.();
            setInput("");
          }}
        />
        {!props.readOnly && (
          <>
            <QuickLinks
              icon={ServerIcon}
              title="Dev servers"
              links={props.servers}
              onOpen={props.onOpen}
            />
            <QuickLinks
              icon={History}
              title="Recent"
              links={props.recent}
              onOpen={props.onOpen}
              onJournal={() => props.onJournal(undefined, "navigate")}
            />
          </>
        )}
      </div>
    </div>
  );
}

function PendingSignIns(props: StartProps) {
  const [expanded, setExpanded] = useState(false);
  const needs = props.tabs.filter(t => t.deadline);
  return (
    <>
      {needs.length > 0 && (
        <ListGroup
          label="Needs you"
          count={needs.length}
          actions={
            needs.length > 3 && (
              <Button size="sm" variant="ghost" onClick={() => setExpanded(!expanded)}>
                {expanded ? "Show less" : "Show all (" + needs.length + ")"}
              </Button>
            )
          }
        >
          {needs.slice(0, expanded ? undefined : 3).map(tab => (
            <ListingRow key={tab.id} interactive={false} className="bg-attn-tint">
              <ListingRow.Icon>
                <KeyRound className="size-4 text-attn" />
              </ListingRow.Icon>
              <ListingRow.Main>
                <ListingRow.Title>
                  {tab.session || "An agent"} needs you to sign in
                </ListingRow.Title>
                <ListingRow.Description>
                  {browserLocation(tab.url).host} · expires {formatRelativeTime(tab.deadline!)}
                </ListingRow.Description>
              </ListingRow.Main>
              <Button size="sm" onClick={() => props.onOpenTab(tab.id)}>
                {props.readOnly ? "View" : "Sign in"}
              </Button>
            </ListingRow>
          ))}
        </ListGroup>
      )}
    </>
  );
}
function AddressField(props: StartProps & { input: string; onInput: (value: string) => void }) {
  const { input, onInput, readOnly } = props;
  const [show, setShow] = useState(false);
  const [rejected, setRejected] = useState<string>();
  const invalid = rejected === input || Boolean(props.openError);
  const field = useRef<HTMLInputElement>(null);
  const initialized = useRef(false);
  const errorId = useId();
  const text = input.trim();
  const suggest = show && Boolean(text) && !readOnly;
  useEffect(() => {
    const node = field.current;
    if (!node || node.disabled || props.focused === false) return;
    if (!initialized.current) {
      node.focus();
      initialized.current = true;
    }
    function focus(event: KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "l" &&
        node &&
        !node.closest("[inert]")
      ) {
        event.preventDefault();
        node.focus();
        node.select();
      }
    }
    window.addEventListener("keydown", focus);
    return () => window.removeEventListener("keydown", focus);
  }, [readOnly, props.focused]);
  function submit(value: string) {
    const url = browserAddress(value, props.searchUrl);
    setShow(false);
    setRejected(url ? undefined : value);
    if (url) props.onOpen(url);
  }
  const direct = Boolean(directAddress(text));
  const addressOption = (
    <CommandItem value="address" onSelect={() => submit(input)}>
      <Globe />
      <span className="truncate">{direct ? "Open " + text : "Search for “" + text + "”"}</span>
    </CommandItem>
  );
  return (
    <Command
      shouldFilter={false}
      label="Address"
      className="relative h-auto overflow-visible bg-transparent p-0"
      loop
    >
      <InputGroup className="h-11 rounded-lg bg-elevated">
        <InputGroupAddon>
          {props.profiles.length > 1 && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label="Browser profile"
                    disabled={readOnly}
                  >
                    {props.profiles.find(p => p.id === props.profile)?.name ?? "Default"}
                    <ChevronDown />
                  </Button>
                }
              />
              <DropdownMenuContent>
                {props.profiles.map(p => (
                  <DropdownMenuItem key={p.id} onClick={() => props.onProfile(p.id)}>
                    {props.profile === p.id && <Check />} {p.name}
                  </DropdownMenuItem>
                ))}
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={props.onSettings}>Manage profiles…</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </InputGroupAddon>
        <div className="min-w-0 flex-1">
          <CommandInput
            asChild
            variant="quiet"
            value={input}
            onValueChange={value => {
              onInput(value);
              setShow(true);
              setRejected(undefined);
            }}
          >
            <InputGroupInput
              ref={field}
              aria-label="Address"
              aria-expanded={suggest}
              aria-invalid={invalid}
              aria-describedby={invalid ? errorId : undefined}
              placeholder="Search or enter an address"
              disabled={readOnly}
              onBlur={() => setShow(false)}
              onFocus={() => setShow(true)}
              onKeyDown={event => {
                if (event.nativeEvent.isComposing) return;
                if (event.key === "Escape" && show) {
                  event.stopPropagation();
                  setShow(false);
                }
                if (event.key === "Enter" && !suggest) {
                  event.preventDefault();
                  event.stopPropagation();
                  submit(input);
                }
              }}
            />
          </CommandInput>
        </div>
        <InputGroupAddon align="inline-end">
          {props.opening ? <Spinner aria-label="Opening tab" /> : <Kbd>↵</Kbd>}
        </InputGroupAddon>
      </InputGroup>
      {invalid && (
        <p role="alert" id={errorId} className="mt-2 text-small-body text-destructive">
          {props.openError ?? "Enter an HTTP or HTTPS address."}
        </p>
      )}
      {suggest && (
        <CommandList
          className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-line bg-elevated p-1 shadow-pop"
          onMouseDown={event => event.preventDefault()}
        >
          {direct && addressOption}
          {props.tabs.length > 0 && (
            <CommandGroup heading="Open tabs">
              {props.tabs.slice(0, 5).map(tab => (
                <CommandItem
                  key={tab.id}
                  value={"tab:" + tab.id}
                  onSelect={() => {
                    setShow(false);
                    props.onOpenTab(tab.id);
                  }}
                >
                  <BrowserSiteIcon src={tab.icon} />
                  <span className="truncate">{tab.title}</span>
                  <span className="ms-auto truncate text-meta text-subtle">
                    {browserLocation(tab.url).host}
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          )}
          {[
            { name: "Dev servers", items: props.servers },
            { name: "Recent", items: props.recent },
          ].map(
            ({ name, items }) =>
              items.length > 0 && (
                <CommandGroup key={name} heading={name}>
                  {items.slice(0, 4).map(item => (
                    <CommandItem value={item.url} key={item.url} onSelect={() => submit(item.url)}>
                      <span className="truncate">{item.title}</span>
                      <span className="ms-auto truncate text-meta text-subtle">
                        {browserLocation(item.url).host}
                      </span>
                    </CommandItem>
                  ))}
                </CommandGroup>
              )
          )}
          {!direct && addressOption}
        </CommandList>
      )}
    </Command>
  );
}
function EngineNotice(props: StartProps) {
  if (props.readOnly)
    return (
      <Alert variant="info">
        <AlertTitle>All profiles is read-only. Choose a profile to open tabs.</AlertTitle>
        {props.profileAction ?? (
          <Button
            variant="secondary"
            size="sm"
            className="justify-self-start"
            onClick={props.onChoose}
          >
            Choose profile
          </Button>
        )}
      </Alert>
    );
  if (props.limit) return null;
  if (props.setup) return <HostSetup command={props.setup} cause={props.error} />;
  if (props.error)
    return (
      <Alert variant="destructive">
        <AlertCircle />
        <AlertTitle>Browser is unavailable</AlertTitle>
        <AlertDescription>{props.error}</AlertDescription>
        <div className="flex gap-2">
          <Button size="sm" variant="secondary" onClick={props.onRetry}>
            Retry
          </Button>
          <Button size="sm" variant="ghost" onClick={props.onSettings}>
            Open settings
          </Button>
        </div>
      </Alert>
    );
  if (props.installing)
    return (
      <Alert role="status">
        <EngineProgress {...props.installing} />
        {props.queued && <AlertDescription>Opens when the browser is ready.</AlertDescription>}
      </Alert>
    );
  return null;
}
function StartResults({
  props,
  tabs,
  first,
  onClear,
}: {
  props: StartProps;
  tabs: StartTab[];
  first: boolean;
  onClear: () => void;
}) {
  return (
    <>
      {props.listError && (
        <Alert variant="destructive">
          <AlertCircle />
          <AlertTitle>Tabs could not load.</AlertTitle>
          <Button
            className="justify-self-start"
            size="sm"
            variant="secondary"
            onClick={props.onReload}
          >
            Retry
          </Button>
        </Alert>
      )}
      {props.loading ? (
        <ListGroup label="Open tabs">
          <ListingRowSkeleton count={3} />
        </ListGroup>
      ) : tabs.length > 0 ? (
        <BrowserStartTabs {...props} tabs={tabs} />
      ) : props.tabs.length > 0 ? (
        <div className="flex items-center gap-2 px-4 text-small-body text-muted-foreground">
          No matching tabs
          <Button size="sm" variant="ghost" onClick={onClear}>
            Clear filters
          </Button>
        </div>
      ) : (
        first &&
        !props.readOnly &&
        !props.error &&
        !props.installing && (
          <p className="text-center text-small-body text-muted-foreground">
            Open a page, or let an agent open one. Tabs stay here until you close them.
          </p>
        )
      )}
    </>
  );
}
