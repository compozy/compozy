import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import {
  Button,
  Empty,
  NativeSelect,
  ResizableDrawer,
  Spinner,
  Switch,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@compozy/ui";
import { ArrowRight, Lock, SearchX } from "@compozy/ui/icons";
import { useBrowserLogs } from "../hooks/use-browser-journal";
import type { BrowserScope, BrowserTab } from "../types";
import { BrowserJournalResults } from "./browser-workspace-journal";

interface BrowserTabDrawerProps {
  open: boolean;
  onClose: () => void;
  onOpenJournal: () => void;
  scope: BrowserScope;
  tab: BrowserTab;
  readOnly?: boolean;
  children: ReactNode;
}
export function BrowserTabDrawer({
  scope,
  tab,
  open,
  onClose,
  onOpenJournal,
  readOnly,
  children,
}: BrowserTabDrawerProps) {
  const locale = useLocale();

  const [width, setWidth] = useState(420);
  return (
    <ResizableDrawer
      open={open}
      width={width}
      onWidthChange={setWidth}
      onOpenChange={next => {
        if (!next) onClose();
      }}
      title={m.browser_tab_activity({}, { locale })}
      inlineBreakpoint={840}
      breakpointBasis="container"
      modal={false}
      content={
        open && (
          <Tabs
            defaultValue="journal"
            className="flex min-h-0 flex-1 flex-col overflow-auto px-4 pb-5"
          >
            <TabsList>
              <TabsTrigger value="journal">{m.browser_journal({}, { locale })}</TabsTrigger>
              <TabsTrigger value="console">{m.browser_console({}, { locale })}</TabsTrigger>
              <TabsTrigger value="network">{m.browser_network({}, { locale })}</TabsTrigger>
            </TabsList>
            <TabsContent value="journal" className="flex min-h-0 flex-1 flex-col gap-3">
              {tab.browser_profile === "incognito" ? (
                <Empty
                  icon={Lock}
                  title={m.browser_incognito_tabs_are_not_recorded_in_the_journal({}, { locale })}
                />
              ) : (
                <BrowserJournalResults
                  scope={scope}
                  filters={{ tab_id: tab.tab_id }}
                  readOnly={readOnly}
                />
              )}
              <Button variant="ghost" size="sm" onClick={onOpenJournal}>
                {m.browser_workspace_journal({}, { locale })}
                <ArrowRight />
              </Button>
            </TabsContent>
            {(["console", "network"] as const).map(kind => (
              <TabsContent key={kind} value={kind} className="min-h-0 overflow-auto">
                <BrowserLogs scope={scope} tabId={tab.tab_id} kind={kind} />
              </TabsContent>
            ))}
          </Tabs>
        )
      }
    >
      {children}
    </ResizableDrawer>
  );
}

function BrowserLogs({
  scope,
  tabId,
  kind,
}: {
  scope: BrowserScope;
  tabId: string;
  kind: "console" | "network";
}) {
  const locale = useLocale();

  const [level, setLevel] = useState("");
  const [failed, setFailed] = useState(false);
  const [after, setAfter] = useState("");
  const logs = useBrowserLogs(scope, tabId, {
    kind,
    level,
    failed_only: failed,
    after_seq: after,
    limit: 100,
  });
  const entries = logs.data?.entries ?? [];
  return (
    <div className="space-y-3">
      {kind === "console" ? (
        <NativeSelect
          size="sm"
          aria-label={m.browser_level({}, { locale })}
          value={level}
          onChange={e => {
            setLevel(e.target.value);
            setAfter("");
          }}
        >
          <option value="">{m.browser_all_levels({}, { locale })}</option>
          {["debug", "info", "warn", "error"].map(name => (
            <option key={name}>{name}</option>
          ))}
        </NativeSelect>
      ) : (
        <label className="flex items-center gap-2 text-meta">
          <Switch
            checked={failed}
            onCheckedChange={next => {
              setFailed(next);
              setAfter("");
            }}
          />
          {m.browser_failed_only({}, { locale })}
        </label>
      )}
      {Boolean(logs.data?.dropped_before_seq) && (
        <p className="text-meta text-muted-foreground">
          {m.browser_earlier_entries_have_expired({}, { locale })}
        </p>
      )}
      {logs.error ? (
        <p role="alert">{logs.error.message}</p>
      ) : logs.isPending ? (
        <Spinner />
      ) : (
        !entries.length && (
          <Empty icon={SearchX} title={m.browser_no_matching_logs({}, { locale })} />
        )
      )}
      <ol className="divide-y divide-line font-mono text-meta">
        {entries.map(item => (
          <li key={item.seq} className="space-y-1 break-all py-2">
            <time className="text-muted-foreground">
              {new Date(item.timestamp).toLocaleTimeString(locale)}
            </time>{" "}
            <span
              className={item.failed || item.level === "error" ? "text-destructive" : undefined}
            >
              {item.level || item.method} {item.status} {item.url} {item.text} {item.error_text}
            </span>
            {item.duration_ms !== undefined && (
              <span> · {item.duration_ms.toLocaleString(locale)} ms</span>
            )}
          </li>
        ))}
      </ol>
      {after && (
        <Button size="sm" variant="ghost" onClick={() => setAfter("")}>
          {m.browser_first_page({}, { locale })}
        </Button>
      )}
      {entries.length === 100 && logs.data?.next_after_seq && (
        <Button
          variant="ghost"
          size="sm"
          onClick={() => setAfter(String(logs.data?.next_after_seq))}
        >
          {m.browser_next_page({}, { locale })}
        </Button>
      )}
    </div>
  );
}
