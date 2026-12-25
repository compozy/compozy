import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { Link } from "@tanstack/react-router";

import { ListingRow, Time, cn, useRelativeTick } from "@compozy/ui";

import {
  automationLocationLabel,
  automationTimeStat,
  type AutomationView,
} from "../lib/automation-view";
import type { AutomationDetailRouteSearch } from "../lib/automation-route-search";
import { AutomationRowSwitch } from "./automation-enable-switch";
import {
  AutomationBadges,
  AutomationLastRunText,
  AutomationOverflowMenu,
  AutomationPublicLinkText,
  AutomationSentenceText,
  AutomationStartGlyph,
  type AutomationOverflowHandlers,
} from "./automation-row-parts";
import { ComputerMetaLabel } from "@/systems/computers";
import { ProfileOwnerTag } from "@/systems/profiles";
import { WorkspaceBadge } from "@/systems/workspace";

export interface AutomationItemControls extends AutomationOverflowHandlers {
  /** Listing state carried into the detail route so Back restores it. */
  detailSearch: AutomationDetailRouteSearch;
  /** Runtime unavailable: the switch and Run now are disabled. */
  unavailable: boolean;
  isRunPending: (view: AutomationView) => boolean;
  isTogglePending: (view: AutomationView) => boolean;
  onToggleEnabled: (view: AutomationView, enabled: boolean) => void;
}

interface AutomationRowProps {
  view: AutomationView;
  controls: AutomationItemControls;
}

/** Detail link for a view; routes keep the daemon entity. */
export function AutomationDetailLink({
  view,
  search,
  ...props
}: { view: AutomationView; search: AutomationDetailRouteSearch } & Omit<
  ComponentProps<"a">,
  "href"
>) {
  return view.kind === "job" ? (
    <Link params={{ jobId: view.id }} search={search} to="/automations/jobs/$jobId" {...props} />
  ) : (
    <Link
      params={{ triggerId: view.id }}
      search={search}
      to="/automations/triggers/$triggerId"
      {...props}
    />
  );
}

/** One automation as a row: kind glyph, name, sentence, meta, time stat, switch, overflow. */
export function AutomationRow({ view, controls }: AutomationRowProps) {
  const locale = useLocale();

  const now = useRelativeTick(view.nextRunAt ?? "");
  const stat = automationTimeStat(view, now, locale);
  const failed = view.lastRun?.status === "failed";
  return (
    <ListingRow
      data-automation-id={view.id}
      data-automation-kind={view.kind}
      data-testid={`automation-row-${view.kind}-${view.id}`}
    >
      <ListingRow.Link
        render={
          <AutomationDetailLink
            aria-label={m.automation_open_name({ name: view.name }, { locale })}
            search={controls.detailSearch}
            view={view}
          />
        }
      >
        <ListingRow.Icon>
          <AutomationStartGlyph start={view.start} />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Name>
            <ListingRow.Title className={cn(!view.enabled && "text-muted-foreground")}>
              {view.name}
            </ListingRow.Title>
            <AutomationBadges view={view} />
          </ListingRow.Name>
          <ListingRow.Description data-testid={`automation-sentence-${view.id}`}>
            {view.retiredNote ?? <AutomationSentenceText sentence={view.sentence} />}
          </ListingRow.Description>
          <ListingRow.Meta>
            {view.project ? (
              <WorkspaceBadge
                data-testid={`automation-project-${view.id}`}
                identity={view.project}
              />
            ) : (
              <span>{automationLocationLabel(view, locale)}</span>
            )}
            {view.start === "webhook" && !failed ? (
              <>
                <ListingRow.MetaDot />
                <AutomationPublicLinkText view={view} />
              </>
            ) : view.lastRun ? (
              <>
                <ListingRow.MetaDot />
                <AutomationLastRunText view={view} />
              </>
            ) : null}
            {view.computer ? (
              <>
                <ListingRow.MetaDot />
                <ComputerMetaLabel name={view.computer.name} offline={view.computer.offline} />
              </>
            ) : null}
            {view.owner ? (
              <>
                <ListingRow.MetaDot />
                <ProfileOwnerTag data-testid={`automation-profile-${view.id}`} owner={view.owner} />
              </>
            ) : null}
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail>
        <ListingRow.Stat data-testid={`automation-stat-${view.id}`}>
          <ListingRow.Stat.Value className={cn(stat.value === null && "text-faint")}>
            {stat.at ? <Time iso={stat.at} /> : (stat.value ?? "—")}
          </ListingRow.Stat.Value>
          <ListingRow.Stat.Label>{stat.label}</ListingRow.Stat.Label>
        </ListingRow.Stat>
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
        <AutomationOverflowMenu
          onDelete={controls.onDelete}
          onEdit={controls.onEdit}
          onInspect={controls.onInspect}
          onRunNow={controls.onRunNow}
          runDisabled={controls.unavailable}
          runPending={controls.isRunPending(view)}
          view={view}
        />
      </ListingRow.Trail>
    </ListingRow>
  );
}
