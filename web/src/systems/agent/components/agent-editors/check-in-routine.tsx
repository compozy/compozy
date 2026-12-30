import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Button, FieldHeader, SkeletonText, Time, localeFormatter } from "@compozy/ui";
import type { ProposalKinds } from "../../adapters/agent-check-in-controls";
import { proposalKindLabel } from "../../lib/agent-check-in-activity";
import { EditorCard } from "./rich-controls";

export function CheckInRoutine({
  data,
  failed,
  onRetry,
  onChange,
  onRelease,
  releasing,
  readOnly,
}: {
  data?: ProposalKinds;
  failed: boolean;
  onRetry: () => void;
  onChange: () => void;
  onRelease: (kind: string) => void;
  releasing: boolean;
  readOnly: boolean;
}) {
  const locale = useLocale();
  return (
    <EditorCard className="gap-4">
      <FieldHeader>
        <h3 className="text-item-title font-medium text-fg-strong">
          {m.agent_editors_routine_title({}, { locale })}
        </h3>
      </FieldHeader>
      {failed ? (
        <div className="flex items-center justify-between gap-2 text-small-body text-subtle">
          {m.agent_editors_routine_failed({}, { locale })}
          <Button type="button" size="sm" variant="secondary" onClick={onRetry}>
            {m.agent_editors_retry({}, { locale })}
          </Button>
        </div>
      ) : !data ? (
        <SkeletonText className="w-48 text-body" />
      ) : (
        <>
          <RoutineModel route={data.routine_model} readOnly={readOnly} onChange={onChange} />
          <ProposalKindList
            data={data}
            readOnly={readOnly}
            releasing={releasing}
            onRelease={onRelease}
          />
        </>
      )}
    </EditorCard>
  );
}

const percent = localeFormatter(Intl.NumberFormat, { style: "percent" });

function RoutineModel({
  route,
  readOnly,
  onChange,
}: {
  route: ProposalKinds["routine_model"];
  readOnly: boolean;
  onChange: () => void;
}) {
  const locale = useLocale();
  const saving = route?.saving_percent;
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p className="min-w-0 flex-1 text-body text-fg">
        {!route
          ? m.agent_editors_routine_unavailable({}, { locale })
          : route.uses_agent_model
            ? m.agent_editors_routine_fallback({ model: route.model }, { locale })
            : m.agent_editors_routine_uses({ model: route.model }, { locale })}
        {route?.agent_model && typeof saving === "number" && saving > 0 ? (
          <span className="text-subtle">
            {" "}
            {m.agent_editors_routine_saving(
              { amount: percent(locale).format(saving / 100), model: route.agent_model },
              { locale }
            )}
          </span>
        ) : null}
      </p>
      <Button disabled={readOnly} type="button" size="sm" variant="secondary" onClick={onChange}>
        {m.agent_editors_change({}, { locale })}
      </Button>
    </div>
  );
}

function ProposalKindList({
  data,
  readOnly,
  releasing,
  onRelease,
}: {
  data: ProposalKinds;
  readOnly: boolean;
  releasing: boolean;
  onRelease: (kind: string) => void;
}) {
  const locale = useLocale();
  return data.kinds?.length ? (
    <div className="border-t border-line-soft pt-3">
      <h4 className="text-small-body font-medium text-fg">
        {m.agent_editors_routine_proposals({}, { locale })}
      </h4>
      <ul className="divide-y divide-line-soft">
        {data.kinds.map(row => (
          <li
            key={row.kind}
            className="flex flex-wrap items-center justify-between gap-3 py-2 last:pb-0"
          >
            <div className="min-w-0 flex-1">
              <div className="break-words text-body text-fg">
                {proposalKindLabel(row.kind, locale)}
              </div>
              <div className="text-small-body text-subtle">
                {row.seen > 0
                  ? m.agent_editors_routine_rate(
                      {
                        percent: percent(locale).format(row.pick_rate),
                        picked: row.picked.toLocaleString(locale),
                        seen: row.seen.toLocaleString(locale),
                      },
                      { locale }
                    )
                  : m.agent_editors_routine_unseen({}, { locale })}
              </div>
              {row.held_until ? (
                <div className="text-small-body text-subtle">
                  {m.agent_editors_routine_until({}, { locale })}{" "}
                  <Time mode="absolute" iso={row.held_until} />
                </div>
              ) : null}
            </div>
            {row.held_until ? (
              <Button
                disabled={readOnly || releasing}
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => onRelease(row.kind)}
              >
                {m.agent_editors_routine_release({}, { locale })}
              </Button>
            ) : null}
          </li>
        ))}
      </ul>
    </div>
  ) : null;
}
