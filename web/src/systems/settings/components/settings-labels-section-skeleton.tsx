import { SettingsGroupSkeleton, SettingsPageSkeleton } from "./settings-page-skeleton";

/** Loading shape for the Settings -> Labels section. */
export function SettingsLabelsSectionSkeleton() {
  return (
    <SettingsPageSkeleton testId="settings-page-labels-skeleton">
      <SettingsGroupSkeleton
        action
        rows={[
          { id: "a", control: "button" },
          { id: "b", control: "button" },
          { id: "c", control: "button" },
        ]}
      />
      <SettingsGroupSkeleton
        action
        rows={[
          { id: "d", control: "button" },
          { id: "e", control: "button" },
        ]}
      />
    </SettingsPageSkeleton>
  );
}
