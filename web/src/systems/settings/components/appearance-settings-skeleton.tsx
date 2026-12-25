import { Skeleton, SkeletonText } from "@compozy/ui";

import { SettingsGroup } from "./settings-group";
import {
  SettingRowSkeleton,
  SettingsGroupSkeleton,
  SettingsPageSkeleton,
} from "./settings-page-skeleton";

const TEXT_ROWS = [
  { id: "interface", control: "input" },
  { id: "code", control: "input" },
  { id: "size", control: "segmented" },
  { id: "spacing", control: "segmented" },
] as const;
const WALLPAPER_CARDS = ["flat", "ember", "mesh", "carbon"] as const;

export function AppearanceSettingsSkeleton() {
  return (
    <SettingsPageSkeleton testId="settings-page-appearance-skeleton">
      <div className="flex flex-col gap-6">
        {/* The language row has a panel of its own and no group title. */}
        <SettingsGroup>
          <SettingRowSkeleton control="input" labelClassName="w-32" />
        </SettingsGroup>
        <SettingsGroupSkeleton
          rows={[
            { id: "theme", control: "segmented" },
            { id: "motion", control: "switch" },
          ]}
        />
        <SettingsGroupSkeleton description={1} rows={TEXT_ROWS} />
        <SettingsGroup bare title={<SkeletonText className="w-24" />}>
          <div className="grid w-full grid-cols-[repeat(auto-fit,minmax(min(100%,180px),1fr))] gap-3">
            {WALLPAPER_CARDS.map(card => (
              <div className="overflow-hidden rounded-lg border border-line bg-card" key={card}>
                <Skeleton className="aspect-video w-full rounded-none" />
                <div className="px-3 py-2 text-small-body">
                  <SkeletonText className="w-16" />
                </div>
              </div>
            ))}
          </div>
        </SettingsGroup>
      </div>
    </SettingsPageSkeleton>
  );
}
