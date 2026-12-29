import { isRecord } from "../internal/records";
import type { components } from "@compozy/client";
import type { ToolFileDiffStat } from "../timeline/line-diff";
import { toolImageRefs } from "./tool-images";

/** Facts the daemon keeps when the transcript omits a settled tool's content. */
export type ToolCardDetails = {
  [K in keyof components["schemas"]["ToolCardDetails"]]: NonNullable<
    components["schemas"]["ToolCardDetails"][K]
  >;
} & {
  omitted: true;
  outcome: "failed" | "content" | "empty";
};

export interface ToolEntryRevision {
  entryId: string;
  epoch: number;
  generation: number;
  /** Revision of this tool part, independent of subsequent events in its turn. */
  sequence: number;
}

const parsed = new WeakMap<object, ToolCardDetails>();

function count(value: unknown): number | undefined {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

function changedFiles(value: unknown): ToolFileDiffStat[] | undefined {
  if (!Array.isArray(value)) return;
  return value.flatMap(file => {
    if (!isRecord(file) || typeof file.path !== "string" || !file.path) return [];
    const additions = count(file.additions);
    const deletions = count(file.deletions);
    return additions === undefined || deletions === undefined
      ? []
      : [{ path: file.path, additions, deletions }];
  });
}

/** Read the open JSON part at the boundary. Never infer counts from shortened inputs. */
export function toolCardDetails(value: unknown): ToolCardDetails | undefined {
  if (!isRecord(value) || value.omitted !== true) return;
  const known = parsed.get(value);
  if (known) return known;
  const { outcome, expandable } = value;
  const bytes = count(value.bytes);
  if (
    bytes === undefined ||
    typeof expandable !== "boolean" ||
    (outcome !== "content" && outcome !== "failed" && outcome !== "empty")
  )
    return;
  const page = value.page;
  const details: ToolCardDetails = {
    omitted: true,
    bytes,
    outcome,
    expandable,
    updated_sequence: count(value.updated_sequence) || undefined,
    additions: count(value.additions),
    deletions: count(value.deletions),
    input_shortened: Array.isArray(value.input_shortened)
      ? value.input_shortened.filter((key): key is string => typeof key === "string")
      : undefined,
    files: changedFiles(value.files),
    images: toolImageRefs(value.images),
    page:
      isRecord(page) && typeof page.tab_id === "string"
        ? {
            tab_id: page.tab_id,
            title: typeof page.title === "string" ? page.title : undefined,
            url: typeof page.url === "string" ? page.url : undefined,
            artifact_id: typeof page.artifact_id === "string" ? page.artifact_id : undefined,
            ephemeral: page.ephemeral === true,
            browser_profile:
              typeof page.browser_profile === "string" ? page.browser_profile : undefined,
          }
        : undefined,
    error: typeof value.error === "string" ? value.error : undefined,
    exit_code:
      typeof value.exit_code === "number" && Number.isSafeInteger(value.exit_code)
        ? value.exit_code
        : undefined,
    terminal_id: typeof value.terminal_id === "string" ? value.terminal_id : undefined,
    duration_ms:
      typeof value.duration_ms === "number" && Number.isFinite(value.duration_ms)
        ? value.duration_ms
        : undefined,
    signal: typeof value.signal === "string" ? value.signal : undefined,
    still_running: typeof value.still_running === "boolean" ? value.still_running : undefined,
  };
  parsed.set(value, details);
  parsed.set(details, details);
  return details;
}
