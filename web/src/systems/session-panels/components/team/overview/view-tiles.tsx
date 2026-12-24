import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/swarm_overview";
import { cn } from "@compozy/ui";
import { ArrowRight, Clock, Coins, Hourglass, ImageIcon } from "@compozy/ui/icons";
import { useState } from "react";

import { useTeamImages } from "../../../hooks/use-team-images";
import { formatTeamHours, formatTeamTokens, memberCount } from "../../../lib/team-run/format";
import { withPartial } from "../../../lib/team-run/hints";
import { groupColor, LEAD_GROUP_ID } from "../../../lib/team-run/identity";
import type { TeamNav, TeamRun } from "../../../lib/team-run/types";
import { longestWait } from "../../../lib/team-run/waits";
import { PanelMediaViewer } from "../../panel-media-viewer";
import { MemberMark } from "../parts/member-mark";
import { ShareBar, Tile, type SharePart } from "./tile";

interface TileInput {
  run: TeamRun;
  nav: TeamNav;
}

function WaitsTile({ run, nav }: TileInput) {
  const locale = useLocale();
  const count = run.overview?.tiles.waiting ?? 0;
  if (count === 0) return null;
  const chain = longestWait(run.overview?.waits ?? []);
  const last = chain.at(-1);
  return (
    <Tile
      hint={last ? m.swarm_overview_goes_first({ member: last }, { locale }) : undefined}
      icon={Hourglass}
      onOpen={() => nav.openTab("members")}
      testId="team-tile-waiting"
      title={m.swarm_overview_tile_waiting({}, { locale })}
      value={memberCount(count, locale)}
    >
      <span aria-hidden="true" className="flex min-w-0 items-center gap-1.5 overflow-hidden">
        {chain.map((name, index) => (
          <span className="flex shrink-0 items-center gap-1.5" key={name}>
            {index > 0 ? <ArrowRight className="size-3.5 text-subtle" /> : null}
            <MemberMark className={cn(name !== last && "opacity-60")} name={name} size={24} />
          </span>
        ))}
      </span>
    </Tile>
  );
}

function WorkTimeTile({ run, nav }: TileInput) {
  const locale = useLocale();
  const work = run.overview?.tiles.workTime ?? 0;
  if (work === 0) return null;
  const split = run.overview?.timeSplit;
  return (
    <Tile
      hint={
        split && split.waiting > 0
          ? m.swarm_overview_time_waiting(
              { time: formatTeamHours(split.waiting, locale) },
              { locale }
            )
          : undefined
      }
      icon={Clock}
      onOpen={() => nav.openActivity({ view: "timeline" })}
      testId="team-tile-work-time"
      title={m.swarm_overview_tile_work_time({}, { locale })}
      value={formatTeamHours(work, locale)}
    >
      {split ? (
        <ShareBar
          parts={[
            { id: "work", value: split.work, className: "bg-brand" },
            { id: "waiting", value: split.waiting, className: "bg-indicator" },
          ]}
          whole={split.work + split.waiting + split.idle}
        />
      ) : null}
    </Tile>
  );
}

/** The use of each group. The rest is the use that no member row explains. */
function tokenParts(run: TeamRun, tokens: number): readonly SharePart[] {
  const ids = [LEAD_GROUP_ID, ...run.groups.map(group => group.id)];
  const parts = ids.map(id => ({
    id,
    color: groupColor(run, id),
    value: run.members
      .filter(member => (member.role === "lead" ? LEAD_GROUP_ID : member.groupId) === id)
      .reduce((sum, member) => sum + (member.tokens ?? 0), 0),
  }));
  const known = parts.reduce((sum, part) => sum + part.value, 0);
  return [...parts, { id: "rest", value: Math.max(0, tokens - known), className: "bg-indicator" }];
}

function tokensValue(tokens: number, limit: number | null, locale: Locale): string {
  const used = formatTeamTokens(tokens, locale);
  return limit === null
    ? used
    : m.swarm_overview_used_of_limit({ used, limit: formatTeamTokens(limit, locale) }, { locale });
}

function TokensTile({ run, nav }: TileInput) {
  const locale = useLocale();
  const tokens = run.usage?.tokens ?? run.overview?.tiles.tokens ?? 0;
  const limit = run.usage?.limit ?? null;
  if (tokens === 0 && limit === null) return null;
  return (
    <Tile
      hint={
        limit === null
          ? m.swarm_overview_no_token_limit({}, { locale })
          : m.swarm_overview_share_of_limit(
              { percent: (tokens / limit).toLocaleString(locale, { style: "percent" }) },
              { locale }
            )
      }
      icon={Coins}
      onOpen={() => nav.openActivity({ view: "tokens" })}
      testId="team-tile-tokens"
      title={m.swarm_overview_tile_tokens({}, { locale })}
      value={withPartial(tokensValue(tokens, limit, locale), run.usage?.partial, locale)}
    >
      <ShareBar parts={tokenParts(run, tokens)} whole={Math.max(tokens, limit ?? 0)} />
    </Tile>
  );
}

/** A long run sends only its newest images, so the program gives the count. */
function ImagesTile({ run }: { run: TeamRun }) {
  const locale = useLocale();
  const [index, setIndex] = useState<number | null>(null);
  const { images, retry } = useTeamImages(run.overview?.images ?? []);
  if (images.length === 0) return null;
  const title = m.swarm_overview_tile_images({}, { locale });
  return (
    <>
      <Tile
        icon={ImageIcon}
        onOpen={() => setIndex(0)}
        testId="team-tile-images"
        title={title}
        value={(run.overview?.tiles.images ?? images.length).toLocaleString(locale)}
      >
        <span className="flex w-full gap-1.5">
          {images
            .slice(0, 4)
            .map(image =>
              image.src ? (
                <img
                  alt=""
                  className="h-7 min-w-0 flex-1 rounded-xs object-cover object-left-top ring-1 ring-line"
                  decoding="async"
                  key={image.id}
                  loading="lazy"
                  src={image.src}
                />
              ) : null
            )}
        </span>
      </Tile>
      {index === null ? null : (
        <PanelMediaViewer
          index={index}
          items={images.map(image => ({
            id: image.id,
            src: image.originalSrc,
            caption: image.title,
          }))}
          onIndexChange={setIndex}
          onOpenChange={open => {
            if (!open) setIndex(null);
          }}
          onRetry={item => retry(item.id)}
          open
          title={title}
        />
      )}
    </>
  );
}

export interface ViewTilesProps extends TileInput {
  /** The page already shows the waits as a map. */
  hideWaits?: boolean;
}

/** Four short looks beside the progress. A tile without a value does not show. */
export function ViewTiles({ run, nav, hideWaits = false }: ViewTilesProps) {
  const locale = useLocale();
  return (
    <section
      aria-label={m.swarm_overview_run_in_short({}, { locale })}
      className={cn(
        "grid grid-cols-1 gap-px overflow-hidden rounded-lg bg-line-soft shadow-card empty:hidden",
        "@min-[26rem]/team-panel:grid-cols-2 @min-[26rem]/team-panel:[&>button:last-of-type:nth-of-type(odd)]:col-span-2",
        "@min-[56rem]/team-panel:grid-cols-1 @min-[56rem]/team-panel:gap-3 @min-[56rem]/team-panel:overflow-visible @min-[56rem]/team-panel:rounded-none @min-[56rem]/team-panel:bg-transparent @min-[56rem]/team-panel:shadow-none",
        "@min-[56rem]/team-panel:[&>button:last-of-type:nth-of-type(odd)]:col-span-1",
        "@min-[84rem]/team-panel:grid-cols-2 @min-[84rem]/team-panel:[&>button:last-of-type:nth-of-type(odd)]:col-span-2"
      )}
      data-testid="team-tiles"
    >
      {hideWaits ? null : <WaitsTile nav={nav} run={run} />}
      <WorkTimeTile nav={nav} run={run} />
      <TokensTile nav={nav} run={run} />
      <ImagesTile run={run} />
    </section>
  );
}
