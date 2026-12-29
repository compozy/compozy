import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Button, Time } from "@compozy/ui";
import { useState, type ReactNode } from "react";
import type { CompanionNeeds } from "../../../hooks/use-companion-needs";
import type { useCompanionFollowUps } from "../../../hooks/use-companion-follow-ups";
import type { useCompanionUncertain } from "../../../hooks/use-companion-uncertain";
import { UncertainActionRow } from "../../uncertain-action-row";
import { FollowUpRow } from "./always-on-companion-follow-ups";
import { CompanionSuspiciousItem } from "./companion-suspicious-item";

export interface NeedsSources {
  needs?: CompanionNeeds;
  followUps?: ReturnType<typeof useCompanionFollowUps>;
  uncertain?: ReturnType<typeof useCompanionUncertain>;
  reportsState?: "ready" | "loading" | "error";
}

export function CompanionRows({ rows }: { rows: readonly ReactNode[] }) {
  const locale = useLocale();
  const [all, setAll] = useState(false);
  return (
    <>
      {all ? rows : rows.slice(0, 3)}
      {rows.length > 3 && !all ? (
        <Button
          className="self-start"
          variant="link"
          size="xs"
          type="button"
          onClick={() => setAll(true)}
        >
          {m.session_background_needs_all({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}

export function CompanionPriorityRows({
  needs,
  followUps,
  uncertain,
  readOnly,
}: NeedsSources & { readOnly: boolean }) {
  return (
    <>
      {uncertain?.items.length ? (
        <div className="flex flex-col gap-2" data-testid="companion-uncertain">
          <CompanionRows
            rows={uncertain.items.map(item => (
              <UncertainActionRow
                key={item.id}
                item={item}
                model={readOnly ? { ...uncertain, onResolve: undefined } : uncertain}
              />
            ))}
          />
        </div>
      ) : null}
      {needs?.held.length ? (
        <div className="flex flex-col gap-2" data-testid="companion-held-actions">
          <CompanionRows
            rows={needs.held.map(row => (
              <div key={row.approval_id} className="min-w-0">
                {!readOnly && needs.renderHeld ? (
                  needs.renderHeld(row)
                ) : (
                  <div className="rounded-md bg-card p-3 text-small-body shadow-card">
                    <h4 className="font-medium text-fg-strong">{row.title || row.tool_id}</h4>
                    <p className="text-muted-foreground">{row.reason}</p>
                  </div>
                )}
              </div>
            ))}
          />
        </div>
      ) : null}
      {followUps?.due.length ? (
        <div className="flex flex-col gap-2" data-testid="companion-due">
          <CompanionRows
            rows={followUps.due.map(item => (
              <FollowUpRow
                key={item.id}
                item={item}
                followUps={readOnly ? { ...followUps, readOnly: true } : followUps}
              />
            ))}
          />
        </div>
      ) : null}
    </>
  );
}

export function SuspiciousRows({ needs, readOnly }: { needs?: CompanionNeeds; readOnly: boolean }) {
  if (!needs?.suspicious.length) return null;
  return (
    <div className="flex flex-col gap-2" data-testid="companion-suspicious">
      <CompanionRows
        rows={needs.suspicious.map(item => (
          <CompanionSuspiciousItem key={item.id} item={item} needs={needs} readOnly={readOnly} />
        ))}
      />
    </div>
  );
}

export function HeldKinds({ needs, readOnly }: { needs?: CompanionNeeds; readOnly: boolean }) {
  const locale = useLocale();
  if (!needs?.heldKinds.length) return null;
  return (
    <div className="flex flex-col gap-2" data-testid="companion-held-kinds">
      <CompanionRows
        rows={needs.heldKinds.map(({ kind, held_until }) => (
          <div
            key={kind}
            className="flex flex-wrap items-center justify-between gap-1 text-small-body text-muted-foreground"
          >
            <span>
              {m.session_background_needs_paused(
                {
                  kind:
                    kind === "stale_sessions"
                      ? m.session_background_needs_stale({}, { locale })
                      : kind.replaceAll(/[_-]/g, " "),
                },
                { locale }
              )}{" "}
              {held_until && <Time mode="absolute" iso={held_until} />}
            </span>
            {!readOnly && needs.onReleaseKind ? (
              <Button
                type="button"
                variant="link"
                size="xs"
                disabled={needs.busy}
                onClick={() => needs.onReleaseKind?.(kind)}
              >
                {m.session_background_needs_again({}, { locale })}
              </Button>
            ) : null}
          </div>
        ))}
      />
    </div>
  );
}

export function NeedsStatus({
  loading,
  error,
  retry,
}: {
  loading: boolean;
  error?: string;
  retry?: () => void;
}) {
  const locale = useLocale();
  return (
    <>
      {loading ? (
        <p
          className="text-small-body text-subtle"
          role="status"
          data-testid="companion-needs-loading"
        >
          {m.session_background_needs_loading({}, { locale })}
        </p>
      ) : null}
      {error ? (
        <div
          className="text-small-body text-destructive"
          role="alert"
          data-testid="companion-needs-error"
        >
          {error}
          {retry ? (
            <Button type="button" variant="link" size="xs" onClick={retry}>
              {m.session_background_needs_retry({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </>
  );
}
