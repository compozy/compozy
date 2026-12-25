import { SettingsGroupSkeleton, SettingsPageSkeleton } from "./settings-page-skeleton";

export function BrowserSettingsSkeleton() {
  return (
    <SettingsPageSkeleton subhead={1} testId="settings-page-browser-skeleton">
      <SettingsGroupSkeleton
        rows={[
          { id: "engine", control: "button" },
          { id: "path", control: "value" },
        ]}
      />
      <SettingsGroupSkeleton
        description={1}
        rows={[
          { id: "import", control: "button" },
          { id: "default", control: "button" },
          { id: "incognito", control: "value" },
        ]}
      />
      <SettingsGroupSkeleton
        rows={[
          { id: "secret", control: "select" },
          { id: "origin", control: "input" },
        ]}
      />
      <SettingsGroupSkeleton
        rows={[
          { id: "runtime", control: "select" },
          { id: "target", control: "select" },
        ]}
      />
    </SettingsPageSkeleton>
  );
}
