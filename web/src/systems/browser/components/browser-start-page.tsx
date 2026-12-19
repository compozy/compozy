import { QuickLinks } from "./browser-start-links";
import { useState } from "react";
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  ListGroup,
  ListingRow,
  ListingRowSkeleton,
  formatRelativeTime,
} from "@compozy/ui";
import { AlertCircle, Globe, History, KeyRound, ServerIcon } from "@compozy/ui/icons";
import { AddressField } from "./browser-start-address";
import { browserLocation } from "../lib/browser-address";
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
