import { SettingsGroupSkeleton } from "./settings-page-skeleton";

const ROWS = [
  { id: "first", control: "button", description: 1 },
  { id: "second", control: "button", description: 1 },
  { id: "third", control: "button", description: 1 },
] as const;

/** The newest report while it loads. The page puts it inside its own `SkeletonRegion`. */
export function RestartReportSkeleton() {
  return <SettingsGroupSkeleton description={1} rows={ROWS} />;
}
