import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  SkeletonRegion,
  SkeletonText,
} from "@compozy/ui";

import { useSessionTitleOf } from "@/systems/session";

import { useLoopSessionCatalog } from "../../hooks/use-loop-session-catalog";
import { placeholderSlots } from "../../lib/placeholder-slots";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

interface LoopSessionValueSelectProps {
  workspaceId: string;
  value: string;
  controlId: string;
  testId: string;
  disabled?: boolean;
  invalid?: boolean;
  describedBy?: string;
  onChange: (value: string) => void;
}

/** Session rows before the first page has answered, in a `CommandItem`'s own frame. */
function SessionRowsSkeleton() {
  const locale = useLocale();

  return (
    <SkeletonRegion label={m.loops_loading_sessions_2({}, { locale })}>
      {placeholderSlots("session", 4).map(slot => (
        <div
          aria-hidden="true"
          className="flex min-h-8 w-full min-w-0 items-center gap-2 px-2.5 py-1.5 text-small-body"
          key={slot.id}
        >
          <SkeletonText className="min-w-0 flex-1" />
          <SkeletonText className="w-20 font-mono text-mono-id" />
        </div>
      ))}
    </SkeletonRegion>
  );
}

export function LoopSessionValueSelect({
  workspaceId,
  value,
  controlId,
  testId,
  disabled,
  invalid,
  describedBy,
  onChange,
}: LoopSessionValueSelectProps) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  const titleOf = useSessionTitleOf();
  const catalog = useLoopSessionCatalog(workspaceId, value);
  return (
    <CommandSelect open={open} onOpenChange={setOpen}>
      <CommandSelectTrigger
        id={controlId}
        data-testid={testId}
        aria-describedby={describedBy}
        aria-invalid={invalid || undefined}
        aria-busy={catalog.loading || catalog.paging || catalog.selectedLoading || undefined}
        disabled={disabled}
        selected={value !== ""}
      >
        <span className="min-w-0 flex-1 truncate text-left text-small-body">
          {catalog.selected
            ? titleOf(catalog.selected)
            : value || m.loops_select_session({}, { locale })}
        </span>
      </CommandSelectTrigger>
      <CommandSelectShell
        commandProps={{ shouldFilter: false, label: m.loops_search_sessions({}, { locale }) }}
        inputPlaceholder={m.loops_search_session_titles_or_agents({}, { locale })}
        inputProps={{
          value: catalog.search,
          onValueChange: catalog.setSearch,
          "aria-label": m.loops_search_sessions({}, { locale }),
        }}
      >
        {catalog.paging ? (
          <span role="status">{m.loops_loading_sessions({}, { locale })}</span>
        ) : null}
        <CommandList>
          {catalog.loading ? (
            <SessionRowsSkeleton />
          ) : (
            <CommandEmpty>
              {catalog.failed
                ? m.loops_sessions_could_not_be_loaded({}, { locale })
                : m.loops_no_sessions_match_your_search({}, { locale })}
            </CommandEmpty>
          )}
          <CommandSelectGroup>
            {catalog.sessions.map(session => (
              <CommandItem
                key={session.id}
                value={session.id}
                data-checked={session.id === value ? "true" : "false"}
                disabled={catalog.stale}
                onSelect={() => {
                  if (catalog.stale) return;
                  onChange(session.id);
                  setOpen(false);
                }}
              >
                <span className="min-w-0 flex-1 truncate text-small-body">{titleOf(session)}</span>
                <AgentIdentityChip
                  agentScope={{ workspace: session.workspace_id }}
                  className="text-mono-id text-subtle"
                  name={session.agent_name}
                  size={14}
                />
              </CommandItem>
            ))}
          </CommandSelectGroup>
        </CommandList>
        {catalog.failed ? (
          <div role="status" className="px-2 py-1 text-form-hint text-warning">
            {m.loops_unable_to_load_sessions({}, { locale })}{" "}
            <Button type="button" size="sm" variant="ghost" onClick={catalog.retry}>
              {m.loops_retry_3({}, { locale })}
            </Button>
          </div>
        ) : null}
        {catalog.hasMore ? (
          <div className="flex justify-end border-t border-line p-2">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="aria-disabled:cursor-not-allowed aria-disabled:opacity-50"
              aria-disabled={catalog.paging || catalog.loading || undefined}
              onClick={() => {
                if (catalog.paging || catalog.loading) return;
                catalog.loadMore();
              }}
              onKeyDown={event => {
                if (event.key === "Enter") event.stopPropagation();
              }}
            >
              {catalog.paging ? m.loops_loading({}, { locale }) : m.loops_load_more({}, { locale })}
            </Button>
          </div>
        ) : null}
      </CommandSelectShell>
    </CommandSelect>
  );
}
