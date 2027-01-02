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
  Skeleton,
  Switch,
} from "@compozy/ui";
import { Ellipsis, Plus } from "@compozy/ui/icons";
import { useState } from "react";
import type { CompanionFollowUps } from "../../../lib/companion-follow-ups";
import { followUpSaveText } from "../../../lib/follow-up-save-text";
import { CompanionFollowUpDialog } from "./companion-follow-up-dialog";
import { FollowUpRow } from "./follow-up-row";

function FollowUpsMenu({ followUps }: { followUps: CompanionFollowUps }) {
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
        {!model.readOnly && <FollowUpsMenu key={model.scopeKey} followUps={model} />}
      </div>
      {!model.enabled && (
        <p className="text-small-body text-muted-foreground">
          {m.session_background_follow_off({}, { locale })}
        </p>
      )}
      {model.saveFailure && (
        <p role="alert" className="text-small-body text-destructive">
          {followUpSaveText(model.saveFailure, false, locale)}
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
