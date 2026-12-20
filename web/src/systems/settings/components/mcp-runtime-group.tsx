import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, ChevronRight } from "@compozy/ui/icons";
import { useId, useState, type ReactNode } from "react";

import { Button, cn, Collapsible, CollapsibleContent, CollapsibleTrigger, Pill } from "@compozy/ui";

import {
  isRuntimeUnreadable,
  MCP_GROUP_FOLD_AT,
  runtimeHeaderPhrase,
  runtimeLoadsInSessions,
  runtimeServerKey,
  runtimeSwitchAvailable,
  unreadableFileLabel,
} from "../lib/mcp-runtime-view-model";
import type { RuntimeMCPServer, RuntimeMCPSnapshot } from "../types";
import { MCPRuntimeServerRow } from "./mcp-runtime-server-row";
import { ProviderLogo } from "./provider-logo";

export interface MCPRuntimeGroupProps {
  snapshot: RuntimeMCPSnapshot;
  onCopy: (snapshot: RuntimeMCPSnapshot, server: RuntimeMCPServer, trigger: HTMLElement) => void;
  onShowFile?: (path: string) => void;
  /**
   * Renders the "Use in CompozyOS sessions" switch. Called only when the runtime can turn its
   * servers off and is installed; otherwise the header states the fact and has no switch.
   */
  renderModeSwitch?: (snapshot: RuntimeMCPSnapshot) => ReactNode;
  /** Start unfolded (proto states and the 100-server review). */
  defaultExpanded?: boolean;
  /**
   * The header folds the whole group away (the All filter, where every runtime is listed). Groups
   * start open; a single-runtime filter shows the group without the fold.
   */
  collapsible?: boolean;
}

function RuntimeGroupIdentity({
  snapshot,
  headingId,
  testId,
}: {
  snapshot: RuntimeMCPSnapshot;
  headingId: string;
  testId: string;
}) {
  const locale = useLocale();

  return (
    <>
      <ProviderLogo provider={snapshot.runtime} />
      <div className="flex min-w-0 grow basis-40 flex-col wrap-anywhere">
        <span className="flex flex-wrap items-center gap-2">
          <span className="text-small-body font-medium text-fg" id={headingId}>
            {snapshot.display_name}
          </span>
          {isRuntimeUnreadable(snapshot) ? null : <Pill mono>{snapshot.servers.length}</Pill>}
        </span>
        <span className="text-form-hint wrap-anywhere text-subtle" data-testid={`${testId}-phrase`}>
          {runtimeHeaderPhrase(snapshot, locale)}
          {snapshot.config_files.length > 0 ? ` · ${snapshot.config_files.join(", ")}` : ""}
        </span>
      </div>
    </>
  );
}

function RuntimeGroupUnreadable({ snapshot }: { snapshot: RuntimeMCPSnapshot }) {
  const locale = useLocale();

  return (
    <div className="flex items-start gap-2.5 px-4 py-3.5 text-small-body" role="alert">
      <AlertCircle aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warning" />
      <div className="flex min-w-0 flex-col">
        <span className="text-fg">
          {m.settings_mcp_couldnt_read({}, { locale })}
          {unreadableFileLabel(snapshot, locale)}
        </span>
        <span className="text-form-hint wrap-anywhere text-subtle">
          {snapshot.read_error ? `${snapshot.read_error}. ` : ""}
          {snapshot.display_name}
          {m.settings_mcp_may_not_load_these_servers_either_fix_the({}, { locale })}
        </span>
      </div>
    </div>
  );
}

function RuntimeGroupFooter({
  hidden,
  notes,
  total,
  onShowAll,
}: {
  hidden: number;
  notes: string[];
  total: number;
  onShowAll: () => void;
}) {
  const locale = useLocale();

  if (hidden <= 0 && notes.length === 0) return null;
  return (
    <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-line-soft px-4 py-2">
      <span className="text-form-hint wrap-anywhere text-subtle">{notes.join(" ")}</span>
      {hidden > 0 ? (
        <Button onClick={onShowAll} size="sm" type="button" variant="quiet">
          {m.settings_mcp_show_all({}, { locale })}
          {total}
        </Button>
      ) : null}
    </footer>
  );
}

/**
 * One read-only group per runtime: logo, name, count and status phrase in the header, then the
 * runtime's own servers. More than eight rows fold behind "Show all N" in the footer, beside the
 * runtime's notes (for example where claude.ai connectors appear). Under the All filter the header
 * also folds the group down to that one line.
 */
export function MCPRuntimeGroup({
  snapshot,
  onCopy,
  onShowFile,
  renderModeSwitch,
  defaultExpanded = false,
  collapsible = false,
}: MCPRuntimeGroupProps) {
  const locale = useLocale();

  const [expanded, setExpanded] = useState(defaultExpanded);
  const [open, setOpen] = useState(true);
  const unreadable = isRuntimeUnreadable(snapshot);
  const muted = !runtimeLoadsInSessions(snapshot);
  const visible = expanded ? snapshot.servers : snapshot.servers.slice(0, MCP_GROUP_FOLD_AT);
  const hidden = snapshot.servers.length - visible.length;
  const notes = snapshot.notes ?? [];
  const testId = `settings-mcp-runtime-group-${snapshot.runtime}`;
  // The group heading names the fold trigger, so the name is written once.
  const headingId = useId();
  const identity = (
    <RuntimeGroupIdentity headingId={headingId} snapshot={snapshot} testId={testId} />
  );
  const body = (
    <>
      {unreadable ? (
        <RuntimeGroupUnreadable snapshot={snapshot} />
      ) : (
        <div>
          {visible.map(server => (
            <MCPRuntimeServerRow
              key={runtimeServerKey(server)}
              muted={muted}
              onCopy={(next, trigger) => onCopy(snapshot, next, trigger)}
              onShowFile={onShowFile}
              runtimeName={snapshot.display_name}
              server={server}
            />
          ))}
        </div>
      )}
      <RuntimeGroupFooter
        hidden={hidden}
        notes={notes}
        onShowAll={() => setExpanded(true)}
        total={snapshot.servers.length}
      />
    </>
  );
  const modeSwitch =
    renderModeSwitch && runtimeSwitchAvailable(snapshot) ? renderModeSwitch(snapshot) : null;
  const sectionProps = {
    "aria-label": m.settings_mcp_display_name_mcp_servers(
      { display_name: snapshot.display_name },
      { locale }
    ),
    className: "overflow-hidden rounded-lg bg-card shadow-card",
    "data-runtime": snapshot.runtime,
    "data-testid": testId,
  };
  if (!collapsible) {
    return (
      <section {...sectionProps}>
        <header className="flex min-h-12 flex-wrap items-center gap-3 border-b border-line px-4 py-2.5">
          {identity}
          {modeSwitch}
        </header>
        {body}
      </section>
    );
  }
  return (
    <Collapsible open={open} onOpenChange={setOpen} render={<section {...sectionProps} />}>
      <header
        className={cn(
          "flex min-h-12 flex-wrap items-center gap-x-3 pe-4 [&>span]:py-2.5",
          open && "border-b border-line"
        )}
      >
        <CollapsibleTrigger
          aria-labelledby={headingId}
          className="flex min-w-[min(100%,--spacing(52))] flex-1 items-center gap-3 self-stretch py-2.5 ps-3 text-start outline-none hover:bg-surface-2/40 focus-visible:bg-surface-2"
          data-testid={`${testId}-fold`}
        >
          <ChevronRight
            aria-hidden="true"
            className={cn(
              "size-3.5 shrink-0 text-faint transition-transform motion-reduce:transition-none in-[html[data-reduce-motion=true]]:transition-none",
              open && "rotate-90"
            )}
          />
          {identity}
        </CollapsibleTrigger>
        {modeSwitch}
      </header>
      <CollapsibleContent>{body}</CollapsibleContent>
    </Collapsible>
  );
}
