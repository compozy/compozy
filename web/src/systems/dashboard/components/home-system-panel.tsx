import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown } from "@compozy/ui/icons";

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  MetadataTile,
  Panel,
  Pill,
  SkeletonRegion,
} from "@compozy/ui";

import type { HomeSystemModel } from "../lib/home-system";
import { HOME_SYSTEM_ROW_CLASS } from "./home-zone-shape";
import { HomeSystemPanelSkeleton } from "./home-zone-skeletons";

export interface HomeSystemPanelProps {
  system: HomeSystemModel;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Daemon status has not answered yet: the row waits instead of reporting "Needs a look". */
  loading?: boolean;
}

/**
 * Zone 7 — the operator depth, folded by default. One truthful summary line;
 * the expanded tiles carry the full system state.
 */
export function HomeSystemPanel({
  system,
  open,
  onOpenChange,
  loading = false,
}: HomeSystemPanelProps) {
  const locale = useLocale();

  if (loading) {
    return (
      <SkeletonRegion label={m.dashboard_loading_system_status({}, { locale })}>
        <HomeSystemPanelSkeleton />
      </SkeletonRegion>
    );
  }
  if (system.tiles.length === 0) {
    return null;
  }

  return (
    <Panel bodyClassName="p-0" data-slot="home-system">
      <Collapsible onOpenChange={onOpenChange} open={open}>
        <CollapsibleTrigger
          className={`group ${HOME_SYSTEM_ROW_CLASS} text-start transition-colors duration-base hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none`}
        >
          <Pill.Dot tone={system.allNormal ? "success" : "warning"} />
          <span className="shrink-0 text-small-body font-medium text-fg-strong">
            {system.allNormal
              ? m.dashboard_all_systems_normal({}, { locale })
              : m.dashboard_needs_a_look({}, { locale })}
          </span>
          <span className="min-w-0 flex-1 wrap-anywhere text-small-body text-muted-foreground">
            {system.summary}
          </span>
          <ChevronDown
            aria-hidden="true"
            className="size-3.5 shrink-0 text-subtle app-motion-safe:transition-transform duration-base group-data-[panel-open]:rotate-180"
          />
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className="border-t border-line-soft p-4">
            <div className="grid grid-cols-1 gap-2.5 @xl/home:grid-cols-2 @5xl/home:grid-cols-3">
              {system.tiles.map(tile => (
                <MetadataTile
                  detail={
                    <span className="inline-flex items-center gap-1.5">
                      {tile.tone ? <Pill.Dot size="sm" tone={tile.tone} /> : null}
                      {tile.detail}
                    </span>
                  }
                  key={tile.key}
                  label={tile.label}
                  value={tile.value}
                />
              ))}
            </div>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </Panel>
  );
}
