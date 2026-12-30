import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Label,
  DataSurface,
  resolveDataSurfaceState,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Eyebrow,
  HelpTip,
  MetaLine,
  Skeleton,
  Switch,
  localeFormatter,
} from "@compozy/ui";
import { Ellipsis, Plus } from "@compozy/ui/icons";
import { useState, type MouseEvent } from "react";
import {
  followUpDate,
  type FollowUpItem,
  type CompanionFollowUps,
} from "../../../lib/companion-follow-ups";
import { ProposalSnoozeMenu } from "../proposal-snooze-menu";
import { CompanionFollowUpDialog } from "./companion-follow-up-dialog";

export type { CompanionFollowUps, FollowUpItem } from "../../../lib/companion-follow-ups";

interface RowProps {
  item: FollowUpItem;
  followUps: CompanionFollowUps;
}

const clock = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

function FollowUpCheck({ item, followUps }: RowProps) {
  const locale = useLocale();
  if (!item.source_tool || !item.source_account || !(item.source_ref || item.subject)) {
    return (
      <p className="text-small-body text-muted-foreground">
        {m.session_background_follow_unbound({}, { locale })}
      </p>
    );
  }
  if (!item.last_check_error) return null;
  if (
    item.last_check_error === "unverified_read" ||
    item.last_check_error === "expected_args_mismatch"
  ) {
    return (
      <p className="text-small-body text-muted-foreground">
        {m.session_background_follow_unverified({}, { locale })}
      </p>
    );
  }
  const service = item.source_tool.match(/^mcp__(.+?)__/u)?.[1] ?? item.source_tool;
  const source = service.toLowerCase() === "gmail" ? "Gmail" : service;
  return (
    <p className="text-small-body text-warning">
      {followUps.nextCheckAt
        ? m.session_background_follow_retry_at(
            { source, time: clock(locale).format(new Date(followUps.nextCheckAt)) },
            { locale }
          )
        : m.session_background_follow_failed({ source }, { locale })}
    </p>
  );
}

function FollowUpActions({ item, followUps }: RowProps) {
  const locale = useLocale();
  const [changing, setChanging] = useState(false);
  const change = (state: string, snoozed_until?: string) =>
    void followUps.onAction({
      type: "update",
      id: item.id,
      body: snoozed_until ? { state, snoozed_until } : { state },
    });
  return (
    <div className="flex flex-wrap items-center gap-1">
      <Button
        disabled={followUps.busy}
        size="xs"
        variant="secondary"
        onClick={() => change("done")}
      >
        {m.session_background_follow_done({}, { locale })}
      </Button>
      <ProposalSnoozeMenu
        followUp
        proposalTitle={item.title}
        disabled={followUps.busy}
        onSnooze={until => change("snoozed", until)}
      />
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              size="xs"
              variant="quiet"
              disabled={followUps.busy}
              aria-label={m.session_background_follow_options({ title: item.title }, { locale })}
            />
          }
        >
          <Ellipsis className="size-4" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={() => setChanging(true)}>
            {m.session_background_follow_change({}, { locale })}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => change("dismissed")}>
            {m.session_background_dismiss({}, { locale })}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {changing && (
        <CompanionFollowUpDialog
          followUps={followUps}
          item={item}
          onClose={() => setChanging(false)}
        />
      )}
    </div>
  );
}

function FollowUpSource({ item, followUps }: RowProps) {
  const locale = useLocale();
  const id = item.source_session_id;
  if (!id) return null;
  const search = {
    ...(item.source_turn_id ? { turn: item.source_turn_id } : {}),
    ...(followUps.remoteComputer ? { computer: followUps.remoteComputer } : {}),
  };
  const query = new URLSearchParams(search).toString();
  const openSource = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!followUps.onOpenMessage || event.defaultPrevented || event.button !== 0) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    followUps.onOpenMessage(id, search);
  };
  return (
    <MetaLine.Item>
      <a
        className="underline"
        href={"/session/" + encodeURIComponent(id) + (query ? "?" + query : "")}
        onClick={openSource}
      >
        {m.session_background_follow_message({}, { locale })}
      </a>
    </MetaLine.Item>
  );
}

export function FollowUpRow({ item, followUps }: RowProps) {
  const locale = useLocale();
  return (
    <article
      aria-label={item.title}
      data-testid={`companion-follow-up-${item.id}`}
      className="flex min-w-0 flex-col gap-1.5 text-small-body wrap-anywhere"
    >
      <div className="flex items-start gap-1">
        <span className="font-medium text-fg">{item.title}</span>
        {item.quote && (
          <HelpTip label={m.session_background_follow_quote({ title: item.title }, { locale })}>
            {item.quote}
          </HelpTip>
        )}
      </div>
      <MetaLine className="text-muted-foreground">
        {item.due_at && (
          <MetaLine.Item>
            <time dateTime={item.due_at}>
              {followUpDate(item.due_at, locale, item.due_date_only, item.timezone)}
            </time>
          </MetaLine.Item>
        )}
        {item.person && <MetaLine.Item>{item.person}</MetaLine.Item>}
        {item.subject && item.title !== item.subject && (
          <MetaLine.Item>{item.subject}</MetaLine.Item>
        )}
        {item.source_session_id && <FollowUpSource item={item} followUps={followUps} />}
      </MetaLine>
      {item.state === "snoozed" && item.snoozed_until && (
        <p className="text-muted-foreground">
          {m.session_background_follow_snoozed(
            { date: followUpDate(item.snoozed_until, locale) },
            { locale }
          )}
        </p>
      )}
      <FollowUpCheck item={item} followUps={followUps} />
      {!followUps.readOnly && <FollowUpActions item={item} followUps={followUps} />}
    </article>
  );
}

function FollowUpMenu({ followUps }: { followUps: CompanionFollowUps }) {
  const locale = useLocale();
  const [adding, setAdding] = useState(false);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              size="xs"
              variant="quiet"
              aria-label={m.session_background_follow_menu({}, { locale })}
            />
          }
        >
          <Ellipsis aria-hidden="true" className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem disabled={followUps.busy} onClick={() => setAdding(true)}>
            <Plus className="size-4" aria-hidden="true" />
            {m.session_background_follow_add({}, { locale })}
          </DropdownMenuItem>
          <Label className="flex items-center justify-between gap-3 px-2 py-1.5 text-small-body">
            {m.session_background_follow_enabled({}, { locale })}
            <Switch
              aria-label={m.session_background_follow_enabled({}, { locale })}
              size="sm"
              disabled={followUps.busy}
              checked={followUps.enabled}
              onCheckedChange={enabled => void followUps.onAction({ type: "toggle", enabled })}
            />
          </Label>
        </DropdownMenuContent>
      </DropdownMenu>
      {adding && <CompanionFollowUpDialog followUps={followUps} onClose={() => setAdding(false)} />}
    </>
  );
}

export function CompanionFollowUpsSection({
  followUps,
  readOnly,
}: {
  followUps: CompanionFollowUps;
  readOnly: boolean;
}) {
  const locale = useLocale();
  const label = m.session_background_follow_heading({}, { locale });
  const model = readOnly ? { ...followUps, readOnly } : followUps;
  const loadError = model.loadFailed
    ? new Error(m.session_background_follow_load_error({}, { locale }))
    : null;
  const state = resolveDataSurfaceState({
    isLoading: model.loading,
    error: model.items.length === 0 ? loadError : null,
    isEmpty: model.items.length === 0,
  });
  return (
    <section
      aria-label={label}
      data-testid="companion-follow-ups"
      className="flex min-w-0 flex-col gap-3 p-4"
    >
      <div className="flex items-center justify-between gap-2">
        <Eyebrow className="text-fg">{label}</Eyebrow>
        {!model.readOnly && <FollowUpMenu key={model.scopeKey} followUps={model} />}
      </div>
      {!model.enabled && (
        <p className="text-small-body text-muted-foreground">
          {m.session_background_follow_off({}, { locale })}
        </p>
      )}
      {model.saveFailed && (
        <p role="alert" className="text-small-body text-destructive">
          {m.session_background_follow_save_error({}, { locale })}
        </p>
      )}
      {loadError && (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-small-body">
          {loadError.message}
          <Button size="xs" variant="secondary" onClick={model.onRetry}>
            {m.session_background_try_again_2({}, { locale })}
          </Button>
        </div>
      )}
      <DataSurface state={state}>
        <DataSurface.Loading>
          <Skeleton className="h-14 w-full" />
        </DataSurface.Loading>
        <p data-surface-state="empty" className="text-small-body text-muted-foreground">
          {model.enabled && model.pendingCount === 0
            ? m.session_background_follow_empty({}, { locale })
            : null}
        </p>
        <DataSurface.Content className="flex flex-col gap-4">
          {model.items.map(item => (
            <FollowUpRow key={item.id} item={item} followUps={model} />
          ))}
        </DataSurface.Content>
      </DataSurface>
    </section>
  );
}
