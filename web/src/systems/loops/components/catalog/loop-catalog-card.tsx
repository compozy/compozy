import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Repeat2 } from "@compozy/ui/icons";

import { CatalogCard } from "@compozy/ui";

import { WorkspaceBadge, type WorkspaceBadgeIdentity } from "@/systems/workspace";

import type { LoopCatalogEntry } from "../../types";
import { LoopStatusMark } from "../loop-status-mark";
import { LoopCatalogFacts } from "./loop-catalog-facts";
import { LoopRunButton } from "./loop-run-button";

const UNBOUND_SEARCH: { workspace?: string } = {};

interface LoopCatalogCardProps {
  entry: LoopCatalogEntry;
  onRun: (entry: LoopCatalogEntry) => void;
  /** Keeps the card's link on its owner's binding. */
  linkSearch?: { workspace?: string };
  /** Under All projects: the card's project, beside its version. */
  project?: WorkspaceBadgeIdentity;
}

export function LoopCatalogCard({
  entry,
  onRun,
  linkSearch = UNBOUND_SEARCH,
  project,
}: LoopCatalogCardProps) {
  const locale = useLocale();

  return (
    <CatalogCard actionable data-loop={entry.name} data-testid={`loop-catalog-card-${entry.name}`}>
      <Link
        aria-label={m.loops_open_name({ name: entry.name }, { locale })}
        className="flex min-w-0 flex-1 flex-col gap-2 rounded-sm outline-none focus-visible:shadow-focus-inset"
        params={{ name: entry.name }}
        search={linkSearch}
        to="/loops/$name"
      >
        <div className="flex items-start gap-3">
          <CatalogCard.Logo>
            <Repeat2 aria-hidden="true" className="size-4" />
          </CatalogCard.Logo>
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <CatalogCard.Title>{entry.name}</CatalogCard.Title>
            <CatalogCard.Meta>
              {project ? (
                <WorkspaceBadge data-testid="loop-catalog-card-project" identity={project} />
              ) : null}
              <span className="tabular-nums">{`v${entry.version}`}</span>
            </CatalogCard.Meta>
          </div>
        </div>
        {entry.contract.goal ? (
          <CatalogCard.Description className="line-clamp-2">
            {entry.contract.goal}
          </CatalogCard.Description>
        ) : null}
        <p className="mt-auto flex flex-wrap items-center gap-x-1.5 gap-y-1 text-meta wrap-anywhere text-subtle">
          <LoopCatalogFacts entry={entry} separator="middot" />
        </p>
      </Link>
      <CatalogCard.Actions className={entry.last_run ? "justify-between gap-3" : "justify-end"}>
        {entry.last_run ? <LoopStatusMark status={entry.last_run.status} /> : null}
        <LoopRunButton loopName={entry.name} onRun={() => onRun(entry)} />
      </CatalogCard.Actions>
    </CatalogCard>
  );
}
