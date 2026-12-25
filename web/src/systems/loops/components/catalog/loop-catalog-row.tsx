import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Repeat2 } from "@compozy/ui/icons";

import { ListingRow } from "@compozy/ui";

import { WorkspaceBadge, type WorkspaceBadgeIdentity } from "@/systems/workspace";

import { loopMonthActivity } from "../../lib/loop-catalog";
import { loopFactsPresent } from "../../lib/loop-catalog-presentation";
import type { LoopCatalogEntry } from "../../types";
import { LoopStatusMark } from "../loop-status-mark";
import { LoopCatalogFacts } from "./loop-catalog-facts";
import { LoopRunButton } from "./loop-run-button";

const UNBOUND_SEARCH: { workspace?: string } = {};

interface LoopCatalogRowProps {
  entry: LoopCatalogEntry;
  onRun: (entry: LoopCatalogEntry) => void;
  /** Keeps the row's link on its owner's binding. */
  linkSearch?: { workspace?: string };
  /** Under All projects: the row's project, leading the meta line. */
  project?: WorkspaceBadgeIdentity;
}

export function LoopCatalogRow({
  entry,
  onRun,
  linkSearch = UNBOUND_SEARCH,
  project,
}: LoopCatalogRowProps) {
  const locale = useLocale();

  const activity = loopMonthActivity(entry.aggregate_30d.runs, entry.success_rate_30d, locale);
  return (
    <ListingRow data-testid="loop-catalog-row" data-loop={entry.name}>
      <ListingRow.Link
        render={
          <Link
            aria-label={m.loops_open_name({ name: entry.name }, { locale })}
            params={{ name: entry.name }}
            search={linkSearch}
            to="/loops/$name"
          />
        }
      >
        <ListingRow.Icon>
          <Repeat2 aria-hidden="true" className="size-4" />
        </ListingRow.Icon>
        <ListingRow.Main>
          <ListingRow.Name>
            <ListingRow.Title>{entry.name}</ListingRow.Title>
            <ListingRow.Slug>v{entry.version}</ListingRow.Slug>
          </ListingRow.Name>
          {entry.contract.goal ? (
            <ListingRow.Description>{entry.contract.goal}</ListingRow.Description>
          ) : null}
          <ListingRow.Meta>
            {project ? (
              <>
                <WorkspaceBadge data-testid="loop-catalog-row-project" identity={project} />
                {loopFactsPresent(entry, locale) ? <ListingRow.MetaDot /> : null}
              </>
            ) : null}
            <LoopCatalogFacts entry={entry} separator="dot" />
          </ListingRow.Meta>
        </ListingRow.Main>
      </ListingRow.Link>
      <ListingRow.Trail className="flex-wrap justify-end @max-2xl/catalog:col-span-full">
        {entry.last_run ? (
          <LoopStatusMark
            className="min-w-28 @4xl/catalog:min-w-36 @max-2xl/catalog:me-auto @max-2xl/catalog:min-w-0"
            status={entry.last_run.status}
          />
        ) : null}
        {/* One width per slot, so statuses and rates share a left and a right edge down the list.
            On a narrow window the activity takes its own line and status and Run stay together. */}
        <ListingRow.Stat
          className="min-w-36 @max-sm/catalog:order-last @max-sm/catalog:min-w-0 @max-sm/catalog:basis-full @max-sm/catalog:flex-row @max-sm/catalog:items-baseline @max-sm/catalog:gap-2"
          data-testid="loop-catalog-row-activity"
        >
          <ListingRow.Stat.Value>
            {activity.hasRuns
              ? m.loops_rate_success({ rate: activity.rate }, { locale })
              : activity.rate}
          </ListingRow.Stat.Value>
          <ListingRow.Stat.Label>{activity.runs}</ListingRow.Stat.Label>
        </ListingRow.Stat>
        <LoopRunButton loopName={entry.name} onRun={() => onRun(entry)} />
      </ListingRow.Trail>
    </ListingRow>
  );
}
