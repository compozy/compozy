import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";

/** Together's footer notes: computers that failed, still connect, or were not counted. */
export function collectTogetherFooterExclusions(
  together: boolean,
  sources: readonly ComputerSessionsSource[]
) {
  const footerFailedIds = new Set<string>();
  const footerLoadingIds = new Set<string>();
  const footerUncountedNames = new Set<string>();
  if (together) {
    for (const source of sources) {
      if (source.read === "failed" || source.read === "denied") footerFailedIds.add(source.key);
      if (source.read === "connecting") footerLoadingIds.add(source.key);
      if (source.read !== "ok") footerUncountedNames.add(source.name);
    }
  }
  return { footerFailedIds, footerLoadingIds, footerUncountedNames };
}
