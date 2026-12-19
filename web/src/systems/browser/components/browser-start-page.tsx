import { useEffect, useId, useRef, useState } from "react";
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Command,
  CommandGroup,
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
import { AlertCircle, ChevronDown, Globe, History, KeyRound, ServerIcon } from "@compozy/ui/icons";
import { browserAddress, browserLocation } from "../lib/browser-address";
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
}
export function BrowserStartPage(props: StartProps) {
  const [input, setInput] = useState(props.initialUrl ?? "");

  const term = input.trim().toLowerCase();
  const matches = (item: StartTab | StartLink) =>
    [item.title, browserLocation(item.url).path, "session" in item ? item.session : ""].some(s =>
      s?.toLowerCase().includes(term)
    );
  const tabs = props.tabs.filter(matches);

  const first = !props.tabs.length && !props.loading && !props.listError;
  if (props.noProject)
    return (
      <Empty
        icon={Globe}
        title="Choose a project to use Browser"
        action={<Button onClick={props.onChoose}>Choose project</Button>}
      />
    );
  return (
    <div className="@container min-h-0 flex-1 overflow-y-auto bg-canvas">
      <div
        className="mx-auto flex min-h-full w-full max-w-3xl flex-col gap-8 px-6 pb-10"
        style={{ paddingTop: first ? "18cqh" : undefined }}
      >
        <div className={"sticky top-0 z-10 bg-canvas pb-2 " + (first ? "pt-2" : "pt-10")}>
          <AddressField
            {...props}
            input={input}
            onInput={setInput}
            tabs={tabs}
            recent={props.recent.filter(matches)}
            servers={props.servers.filter(matches)}
          />
        </div>
        <PendingSignIns {...props} />
        <EngineNotice {...props} />
        <StartResults props={props} tabs={tabs} first={first} />
        {!props.readOnly && (
          <>
            <QuickLinks title="Dev servers" links={props.servers} onOpen={props.onOpen} />
            <QuickLinks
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
                <ListingRow.Title>An agent needs you to sign in</ListingRow.Title>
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
  const [invalid, setInvalid] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const errorId = useId();
  const text = input.trim();
  const suggest = show && Boolean(text) && !readOnly;
  useEffect(() => {
    const node = field.current;
    if (!node || node.disabled || props.focused === false) return;
    node.focus();
    function focus(event: KeyboardEvent) {
      if (
        (event.metaKey || event.ctrlKey) &&
        event.key.toLowerCase() === "l" &&
        node?.getClientRects().length &&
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
    setInvalid(!url);
    if (url) props.onOpen(url);
  }
  return (
    <Command
      shouldFilter={false}
      label="Address suggestions"
      className="relative h-auto overflow-visible bg-transparent p-0"
      loop
    >
      <InputGroup className="h-11 rounded-lg bg-elevated">
        <InputGroupAddon>
          <Globe />
          {props.profiles.length > 1 && (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    variant="secondary"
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
                    {p.name}
                  </DropdownMenuItem>
                ))}
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={props.onSettings}>Manage profiles…</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </InputGroupAddon>
        <InputGroupInput
          ref={field}
          value={input}
          aria-label="Address"
          aria-invalid={invalid}
          aria-describedby={invalid ? errorId : undefined}
          autoComplete="off"
          placeholder="Search or enter an address"
          disabled={readOnly}
          onChange={event => {
            onInput(event.target.value);
            setShow(true);
            setInvalid(false);
          }}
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
        <InputGroupAddon align="inline-end">
          {props.opening ? <Spinner aria-label="Opening tab" /> : <Kbd>↵</Kbd>}
        </InputGroupAddon>
      </InputGroup>
      {invalid && (
        <p role="alert" id={errorId} className="mt-2 text-small-body text-destructive">
          Enter an HTTP or HTTPS address.
        </p>
      )}
      {suggest && (
        <CommandList
          className="absolute inset-x-0 top-full z-20 mt-1 rounded-lg border border-line bg-elevated p-1 shadow-pop"
          onMouseDown={event => event.preventDefault()}
        >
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
                  <Globe />
                  {tab.title}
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
                      {item.title}
                    </CommandItem>
                  ))}
                </CommandGroup>
              )
          )}
          <CommandItem value="address" onSelect={() => submit(input)}>
            <Globe />
            <span className="truncate">
              {/^(https?:|localhost)|^[^\s/]+\./i.test(text)
                ? "Open " + text
                : "Search for “" + text + "”"}
            </span>
          </CommandItem>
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
        <Button
          variant="secondary"
          size="sm"
          className="justify-self-start"
          onClick={props.onChoose ?? props.onSettings}
        >
          Choose profile
        </Button>
      </Alert>
    );
  if (props.limit)
    return (
      <Alert variant="warning">
        <AlertTitle>
          Tab limit reached ({props.tabs.length}). Close a tab to open another.
        </AlertTitle>
      </Alert>
    );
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
function QuickLinks({
  title,
  links,
  onOpen,
  onJournal,
}: {
  title: string;
  links: StartLink[];
  onOpen: (url: string) => void;
  onJournal?: () => void;
}) {
  if (!links.length) return null;
  return (
    <ListGroup label={title}>
      {links.map(link => (
        <ListingRow key={link.url} className="relative">
          <ListingRow.Icon>
            {onJournal ? <History className="size-4" /> : <ServerIcon className="size-4" />}
          </ListingRow.Icon>
          <ListingRow.Main>
            <ListingRow.Title className="block">
              <Button
                className="h-auto max-w-full p-0 after:absolute after:inset-0 hover:bg-transparent"
                variant="ghost"
                onClick={() => onOpen(link.url)}
              >
                <span className="truncate">{link.title}</span>
              </Button>
            </ListingRow.Title>
            <ListingRow.Description>{browserLocation(link.url).path}</ListingRow.Description>
          </ListingRow.Main>
          <ListingRow.Trail className="max-w-40 truncate text-meta text-muted-foreground">
            {link.detail}
          </ListingRow.Trail>
        </ListingRow>
      ))}
      {onJournal && (
        <Button variant="ghost" size="sm" className="mt-2 self-start" onClick={onJournal}>
          Show all in Journal
        </Button>
      )}
    </ListGroup>
  );
}

function StartResults({
  props,
  tabs,
  first,
}: {
  props: StartProps;
  tabs: StartTab[];
  first: boolean;
}) {
  return (
    <>
      {" "}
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
        <p className="px-4 text-small-body text-muted-foreground">No matching tabs</p>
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
