import type { ShellSnapshot } from "../../state/app-state";
import { publicSafeText } from "../../state/public-safe-text";
import { formatUpgradeStep } from "./copy";

export interface DiagnosticReportView {
  readonly schema_version?: unknown;
  readonly boot_id?: unknown;
  readonly boot_phase?: unknown;
  readonly app_version?: unknown;
  readonly runtime_version?: unknown;
  readonly runtime_owned?: unknown;
  readonly current_error?: {
    readonly code?: unknown;
    readonly safe_message?: unknown;
    readonly step?: unknown;
  } | null;
  readonly previous_crash?: {
    readonly boot_phase?: unknown;
    readonly boot_id?: unknown;
    readonly started_at?: unknown;
  } | null;
}

export function appendDiagnosticRow(container: HTMLElement, label: string, value: unknown): void {
  const text = publicSafeText(value, "");
  if (!text) return;
  const row = document.createElement("div");
  const term = document.createElement("dt");
  const description = document.createElement("dd");
  term.textContent = label;
  description.textContent = text;
  row.append(term, description);
  container.append(row);
}

/** Populates technical details from the snapshot before full diagnostics load. */
export function renderSnapshotDiagnosticRows(
  container: HTMLElement,
  snapshot: ShellSnapshot
): void {
  container.replaceChildren();
  appendDiagnosticRow(container, "Stopped at", formatUpgradeStep(snapshot.error?.step));
  appendDiagnosticRow(container, "Error code", snapshot.error?.code);
}

/** Validates and renders a loaded diagnostic report into the technical details list. */
export function renderLoadedDiagnosticRows(
  container: HTMLElement,
  snapshot: ShellSnapshot,
  report: unknown
): void {
  const value = report as DiagnosticReportView | null;
  if (!value || typeof value !== "object" || value.schema_version !== 1) {
    throw new Error("Diagnostics could not be loaded.");
  }
  container.replaceChildren();
  const isUpgradeFailed = snapshot.error?.code === "database_upgrade_failed";
  appendDiagnosticRow(
    container,
    "Stopped at",
    formatUpgradeStep(value.current_error?.step ?? snapshot.error?.step)
  );
  if (isUpgradeFailed) {
    appendDiagnosticRow(container, "App version", value.app_version);
    appendDiagnosticRow(container, "Boot ID", value.boot_id);
    return;
  }
  appendDiagnosticRow(container, "Error code", value.current_error?.code);
  appendDiagnosticRow(container, "Current error", value.current_error?.safe_message);
  appendDiagnosticRow(container, "Boot phase", value.boot_phase);
  appendDiagnosticRow(container, "Boot ID", value.boot_id);
  appendDiagnosticRow(container, "App version", value.app_version);
  appendDiagnosticRow(container, "Runtime version", value.runtime_version);
  appendDiagnosticRow(
    container,
    "Runtime owner",
    value.runtime_owned === true
      ? "Managed by CompozyOS"
      : value.runtime_owned === false
        ? "External"
        : ""
  );
  appendDiagnosticRow(container, "Previous crash phase", value.previous_crash?.boot_phase);
  appendDiagnosticRow(container, "Previous crash boot ID", value.previous_crash?.boot_id);
  appendDiagnosticRow(container, "Previous crash started", value.previous_crash?.started_at);
}
