import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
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
  appendDiagnosticRow(
    container,
    m.desktop_boot_stopped({}, { locale: getLocale() }),
    formatUpgradeStep(snapshot.error?.step)
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_error_code({}, { locale: getLocale() }),
    snapshot.error?.code
  );
}

/** Validates and renders a loaded diagnostic report into the technical details list. */
export function renderLoadedDiagnosticRows(
  container: HTMLElement,
  snapshot: ShellSnapshot,
  report: unknown
): void {
  const value = report as DiagnosticReportView | null;
  if (!value || typeof value !== "object" || value.schema_version !== 1) {
    throw new Error(m.desktop_boot_diagnostics_failed({}, { locale: getLocale() }));
  }
  container.replaceChildren();
  const isUpgradeFailed = snapshot.error?.code === "database_upgrade_failed";
  appendDiagnosticRow(
    container,
    m.desktop_boot_stopped({}, { locale: getLocale() }),
    formatUpgradeStep(value.current_error?.step ?? snapshot.error?.step)
  );
  if (isUpgradeFailed) {
    appendDiagnosticRow(
      container,
      m.desktop_boot_version({}, { locale: getLocale() }),
      value.app_version
    );
    appendDiagnosticRow(
      container,
      m.desktop_boot_boot_id({}, { locale: getLocale() }),
      value.boot_id
    );
    return;
  }
  appendDiagnosticRow(
    container,
    m.desktop_boot_error_code({}, { locale: getLocale() }),
    value.current_error?.code
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_current_error({}, { locale: getLocale() }),
    snapshot.boot?.failure || value.current_error?.safe_message
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_phase({}, { locale: getLocale() }),
    value.boot_phase
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_boot_id({}, { locale: getLocale() }),
    value.boot_id
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_version({}, { locale: getLocale() }),
    value.app_version
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_runtime({}, { locale: getLocale() }),
    value.runtime_version
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_owner({}, { locale: getLocale() }),
    value.runtime_owned === true
      ? m.desktop_boot_managed({}, { locale: getLocale() })
      : value.runtime_owned === false
        ? m.desktop_boot_external({}, { locale: getLocale() })
        : ""
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_previous_phase({}, { locale: getLocale() }),
    value.previous_crash?.boot_phase
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_previous_id({}, { locale: getLocale() }),
    value.previous_crash?.boot_id
  );
  appendDiagnosticRow(
    container,
    m.desktop_boot_previous_start({}, { locale: getLocale() }),
    value.previous_crash?.started_at
  );
}
