import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { CatalogCard, Time, cn, useRelativeTick } from "@compozy/ui";

import {
  automationCardFootLead,
  automationTimeStat,
  type AutomationView,
} from "../lib/automation-view";
import { AutomationRowSwitch } from "./automation-enable-switch";
import type { AutomationItemControls } from "./automation-row";
import { AutomationDetailLink } from "./automation-row";
import { AutomationSentenceText, AutomationStartGlyph } from "./automation-row-parts";
import { ProfileOwnerTag } from "@/systems/profiles";
import { WorkspaceBadge } from "@/systems/workspace";

const startCaptionForLocale = (locale = getLocale()) =>
  ({
    schedule: m.automation_scheduled({}, { locale }),
    event: m.automation_on_an_event({}, { locale }),
    webhook: m.automation_webhook({}, { locale }),
  }) as const;

function cardCaption(view: AutomationView, locale = getLocale()): string {
  const parts: string[] = [startCaptionForLocale(locale)[view.start]];
  if (view.retiredNote) parts.push(m.automation_retired({}, { locale }));
  else if (!view.enabled) parts.push(m.automation_off({}, { locale }));
  if (view.source === "config") parts.push(m.automation_from_config({}, { locale }));
  if (view.source === "package") parts.push(m.automation_from_package({}, { locale }));
  return parts.join(" · ");
}

/** Card display: glyph, name, caption, 3-line sentence, foot with time truth and the switch. */
export function AutomationCard({
  view,
  controls,
}: {
  view: AutomationView;
  controls: AutomationItemControls;
}) {
  const locale = useLocale();

  const now = useRelativeTick(view.nextRunAt ?? "");
  const stat = automationTimeStat(view, now, locale);
  const footLead = automationCardFootLead(stat, locale);
  return (
    <CatalogCard
      actionable
      data-automation-id={view.id}
      data-automation-kind={view.kind}
      data-testid={`automation-card-${view.kind}-${view.id}`}
    >
      <AutomationDetailLink
        aria-label={m.automation_open_name({ name: view.name }, { locale })}
        className="flex min-w-0 flex-col gap-3"
        search={controls.detailSearch}
        view={view}
      >
        <div className="flex items-start gap-3">
          <CatalogCard.Logo>
            <AutomationStartGlyph start={view.start} />
          </CatalogCard.Logo>
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <CatalogCard.Title className={cn(!view.enabled && "text-muted-foreground")}>
              {view.name}
            </CatalogCard.Title>
            <CatalogCard.Meta data-testid={`automation-card-caption-${view.id}`}>
              {view.project ? (
                <WorkspaceBadge
                  data-testid={`automation-project-${view.id}`}
                  identity={view.project}
                />
              ) : null}
              <span>{cardCaption(view, locale)}</span>
              {view.owner ? (
                <ProfileOwnerTag data-testid={`automation-profile-${view.id}`} owner={view.owner} />
              ) : null}
            </CatalogCard.Meta>
          </div>
        </div>
        <CatalogCard.Description className="line-clamp-3">
          {view.retiredNote ?? <AutomationSentenceText sentence={view.sentence} />}
        </CatalogCard.Description>
      </AutomationDetailLink>
      <CatalogCard.Actions className="justify-between">
        <span
          className={cn(
            "text-form-label",
            stat.value === null ? "text-faint" : "text-muted-foreground"
          )}
          data-testid={`automation-card-foot-${view.id}`}
        >
          {footLead === null ? (
            "—"
          ) : stat.at ? (
            <>
              {footLead} <Time iso={stat.at} />
            </>
          ) : (
            footLead
          )}
        </span>
        {view.retiredNote ? null : (
          <AutomationRowSwitch
            data-testid={`automation-switch-${view.id}`}
            disabled={controls.unavailable}
            enabled={view.enabled}
            name={view.name}
            onEnabledChange={enabled => controls.onToggleEnabled(view, enabled)}
            pending={controls.isTogglePending(view)}
            size="sm"
          />
        )}
      </CatalogCard.Actions>
    </CatalogCard>
  );
}
