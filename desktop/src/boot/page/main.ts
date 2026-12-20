import { getLocale } from "@compozy/i18n";
import "./language";
import * as m from "@compozy/i18n/messages/desktop_boot";
// The boot window's page script, bundled by scripts/build-main.ts into pages/boot.js. It renders the
// shell snapshots main publishes over the preload bridge; it has no other data source.
import type { BootMethod } from "../boot-contract";
import type { ShellSnapshot, ShellStateName } from "../../state/app-state";
import { publicSafeText } from "../../state/public-safe-text";
import { clock, detailFor, estimateFor, statusWordFor, titleFor, workNameFor } from "./copy";
import { renderLoadedDiagnosticRows, renderSnapshotDiagnosticRows } from "./diagnostics";
import { BootJourney, type JourneyView } from "./journey";
import { PointField } from "./points";
import { BootRunner } from "./runner";

interface BootBridge {
  onState(listener: (value: unknown) => void): void;
  invoke(method: BootMethod, params?: Record<string, unknown>): Promise<unknown>;
}

declare global {
  interface Window {
    readonly compozyBoot: BootBridge;
  }
}

const NUMBER = new Intl.NumberFormat(getLocale());
const STATES = new Set<ShellStateName>([
  "resolving",
  "provisioning",
  "starting",
  "attaching",
  "product",
  "updating",
  "disconnected",
  "skew",
  "error",
]);
/** States whose window is waiting on work: the mark pulses and the clock counts. */
const ALIVE = new Set<ShellStateName>([
  "resolving",
  "provisioning",
  "starting",
  "attaching",
  "updating",
  "disconnected",
]);

function byId<T extends HTMLElement = HTMLElement>(id: string): T {
  const value = document.getElementById(id);
  if (!value) throw new Error(`Missing boot element ${id}.`);
  return value as T;
}

const root = byId("boot");
const title = byId("boot-title");
const versions = byId("boot-versions");
const versionFrom = byId("boot-version-from");
const versionArrow = byId("boot-version-arrow");
const versionTo = byId("boot-version-to");
const releaseNotes = byId<HTMLButtonElement>("boot-release-notes");
const detail = byId("boot-detail");
const lead = byId("boot-lead");
const errorCode = byId("boot-error-code");
const controls = byId("boot-controls");
const retry = byId<HTMLButtonElement>("boot-retry");
const saveReport = byId<HTMLButtonElement>("boot-save-report");
const openIssues = byId<HTMLButtonElement>("boot-open-issues");
const openConfig = byId<HTMLButtonElement>("boot-open-config");
const openLogs = byId<HTMLButtonElement>("boot-open-logs");
const quit = byId<HTMLButtonElement>("boot-quit");
const runnerHost = byId("boot-runner");
const statusWord = byId("boot-status-word");
const elapsed = byId("boot-elapsed");
const activity = byId("boot-activity");
const panel = byId("boot-panel");
const steps = byId("boot-steps");
const work = byId("boot-work");
const workName = byId("boot-work-name");
const workCount = byId("boot-work-count");
const progress = byId("boot-progress");
const workHint = byId("boot-work-hint");
const workPercent = byId("boot-work-percent");
const notice = byId("boot-notice");
const noticeTitle = byId("boot-notice-title");
const noticeText = byId("boot-notice-text");
const noticeLogs = byId<HTMLButtonElement>("boot-notice-logs");
const noticeDiagnose = byId<HTMLButtonElement>("boot-notice-diagnose");
const technical = byId("boot-technical");
const diagnostics = byId("boot-diagnostics");
const diagnose = byId<HTMLButtonElement>("boot-diagnose");
const copy = byId<HTMLButtonElement>("boot-copy");
const exportButton = byId<HTMLButtonElement>("boot-export");
const backToProgress = byId<HTMLButtonElement>("boot-back");
const result = byId("boot-result");
controls.setAttribute("aria-label", m.desktop_boot_actions());
panel.setAttribute("aria-label", m.desktop_boot_progress());
byId("boot-diagnostic-actions").setAttribute("aria-label", m.desktop_boot_diagnostic_actions());
byId("boot-details-title").textContent = m.desktop_boot_details();
releaseNotes.textContent = m.desktop_boot_whats_new();
retry.textContent = m.desktop_boot_retry();
saveReport.textContent = m.desktop_boot_save_report();
openIssues.textContent = m.desktop_boot_open_issues();
openConfig.textContent = m.desktop_boot_open_config();
openLogs.textContent = noticeLogs.textContent = m.desktop_boot_logs();
quit.textContent = m.desktop_boot_quit();
noticeDiagnose.textContent = m.desktop_boot_diagnostics();
backToProgress.textContent = m.desktop_boot_back();
diagnose.textContent = m.desktop_boot_load();
copy.textContent = m.desktop_boot_copy();
exportButton.textContent = m.desktop_boot_export();

// The center pulse never knows a total: its band of light keeps crossing.
new PointField(byId("boot-pulse"), 24, 1).paint(null);
const field = new PointField(byId("boot-field"), 52, 18);
const journey = new BootJourney(performance.now());
let snapshot: ShellSnapshot = { state: "resolving" };
let runner: BootRunner | null = null;
let runnerAutoplay = false;
let diagnosticsLoaded = false;
/** A slow step's Diagnostics button keeps the report open across later snapshots. */
let diagnosticsRequested = false;
let upgradeReportSaved = false;

function setResult(message: string, level: "status" | "success" | "error" = "status"): void {
  const text = publicSafeText(message, "");
  result.textContent = text;
  result.hidden = text.length === 0;
  result.dataset.level = text ? level : "";
  result.setAttribute("role", level === "error" ? "alert" : "status");
  result.setAttribute("aria-live", level === "error" ? "assertive" : "polite");
}

function show(node: HTMLElement, visible: boolean): void {
  node.hidden = !visible;
}

/** A report belongs to one outcome: entering or leaving a failure drops it and its open panel. */
function resetDiagnostics(): void {
  diagnosticsLoaded = false;
  diagnosticsRequested = false;
  upgradeReportSaved = false;
  diagnostics.replaceChildren();
}

/** Before diagnostics load, technical details show what the snapshot already knows. */
function renderSnapshotDiagnostics(): void {
  if (diagnosticsLoaded) return;
  renderSnapshotDiagnosticRows(diagnostics, snapshot);
}

function showDiagnostics(report: unknown): void {
  renderLoadedDiagnosticRows(diagnostics, snapshot, report);
  diagnosticsLoaded = true;
  show(technical, true);
  show(diagnose, false);
  show(copy, true);
  show(exportButton, true);
}

async function invoke(
  button: HTMLButtonElement,
  method: BootMethod,
  params: Record<string, unknown>,
  pending: string,
  onSuccess: (response: unknown) => void,
  preserveResult = false
): Promise<void> {
  const label = button.textContent;
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.textContent = pending;
  if (!preserveResult) setResult("");
  try {
    onSuccess(await window.compozyBoot.invoke(method, params));
  } catch (error) {
    setResult(
      error instanceof Error
        ? error.message
        : m.desktop_boot_request_failed({}, { locale: getLocale() }),
      "error"
    );
  } finally {
    button.disabled = false;
    button.removeAttribute("aria-busy");
    button.textContent = label;
  }
}

const onLogs = (button: HTMLButtonElement) => () =>
  void invoke(button, "open_logs", {}, m.desktop_boot_opening({}, { locale: getLocale() }), () =>
    setResult(m.desktop_boot_logs_opened({}, { locale: getLocale() }), "success")
  );
const onDiagnose = (button: HTMLButtonElement) => () =>
  void invoke(
    button,
    "diagnose",
    {},
    m.desktop_boot_loading({}, { locale: getLocale() }),
    response => {
      showDiagnostics(response);
      if (snapshot.state !== "error") {
        diagnosticsRequested = true;
        showDiagnosticsPanel();
      }
    }
  );

retry.addEventListener(
  "click",
  () =>
    void invoke(retry, "retry", {}, m.desktop_boot_retrying({}, { locale: getLocale() }), () =>
      setResult(m.desktop_boot_retried({}, { locale: getLocale() }), "success")
    )
);
saveReport.addEventListener(
  "click",
  () =>
    void invoke(
      saveReport,
      "export_diagnostics",
      { consent: true },
      m.desktop_boot_saving({}, { locale: getLocale() }),
      response => {
        const value = response as { bundle_path?: unknown } | null;
        if (!value || typeof value.bundle_path !== "string") {
          throw new Error(m.desktop_boot_report_failed({}, { locale: getLocale() }));
        }
        upgradeReportSaved = true;
        show(saveReport, false);
        show(openIssues, true);
        detail.textContent = m.desktop_boot_report_detail({}, { locale: getLocale() });
        setResult(
          m.desktop_boot_report_saved({ path: value.bundle_path }, { locale: getLocale() }),
          "success"
        );
      }
    )
);
openIssues.addEventListener(
  "click",
  () =>
    void invoke(
      openIssues,
      "open_issues",
      {},
      m.desktop_boot_opening({}, { locale: getLocale() }),
      () => {},
      true
    )
);
openConfig.addEventListener(
  "click",
  () =>
    void invoke(
      openConfig,
      "open_config",
      {},
      m.desktop_boot_opening({}, { locale: getLocale() }),
      () => setResult(m.desktop_boot_config_opened({}, { locale: getLocale() }), "success")
    )
);
openLogs.addEventListener("click", onLogs(openLogs));
noticeLogs.addEventListener("click", onLogs(noticeLogs));
noticeDiagnose.addEventListener("click", onDiagnose(noticeDiagnose));
diagnose.addEventListener("click", onDiagnose(diagnose));
quit.addEventListener("click", () => void window.compozyBoot.invoke("quit", {}));
releaseNotes.addEventListener(
  "click",
  () =>
    void invoke(
      releaseNotes,
      "open_release_notes",
      {},
      m.desktop_boot_opening({}, { locale: getLocale() }),
      () => setResult("")
    )
);
copy.addEventListener(
  "click",
  () =>
    void invoke(
      copy,
      "copy_diagnostics",
      {},
      m.desktop_boot_copying({}, { locale: getLocale() }),
      () => setResult(m.desktop_boot_copied({}, { locale: getLocale() }), "success")
    )
);
exportButton.addEventListener(
  "click",
  () =>
    void invoke(
      exportButton,
      "export_diagnostics",
      { consent: true },
      m.desktop_boot_exporting({}, { locale: getLocale() }),
      response => {
        const value = response as { bundle_path?: unknown } | null;
        if (!value || typeof value.bundle_path !== "string") {
          throw new Error(m.desktop_boot_export_failed({}, { locale: getLocale() }));
        }
        setResult(m.desktop_boot_exported({}, { locale: getLocale() }), "success");
      }
    )
);

/** A slow step's Diagnostics button reveals the loaded report in place of the work. */
function showDiagnosticsPanel(): void {
  show(work, false);
  show(technical, true);
  show(backToProgress, true);
}

backToProgress.addEventListener("click", () => {
  diagnosticsRequested = false;
  show(technical, false);
  show(backToProgress, false);
  paint(journey.view(performance.now()));
});

function renderVersions(): void {
  const to = publicSafeText(snapshot.to_version, "");
  show(versions, to !== "" && snapshot.state !== "error");
  const from = publicSafeText(snapshot.from_version, "");
  versionFrom.textContent = from;
  show(versionFrom, from !== "");
  show(versionArrow, from !== "");
  versionTo.textContent = to;
}

function renderSteps(view: JourneyView): void {
  show(steps, view.steps.length > 0);
  steps.replaceChildren(
    ...view.steps.map(step => {
      const item = document.createElement("li");
      item.className = "boot__step";
      item.dataset.status = step.status;
      if (step.status === "current") item.setAttribute("aria-current", "step");
      const label = document.createElement("span");
      label.textContent = step.label;
      const meta = document.createElement("span");
      meta.className = "boot__step-meta";
      meta.textContent = step.meta ?? "";
      label.append(meta);
      item.append(label);
      return item;
    })
  );
}

function renderWork(view: JourneyView): void {
  const running = view.layout === "journey" && snapshot.state !== "error" && view.current;
  show(work, Boolean(running) && technical.hidden === true);
  if (!running || !view.current) return;
  const counted = view.work;
  const unit =
    counted?.unit === "sessions"
      ? counted.total === 1
        ? m.desktop_boot_session({}, { locale: getLocale() })
        : m.desktop_boot_sessions({}, { locale: getLocale() })
      : counted?.total === 1
        ? m.desktop_boot_record({}, { locale: getLocale() })
        : m.desktop_boot_records({}, { locale: getLocale() });
  workName.textContent = workNameFor(view.current, snapshot.work);
  show(workCount, counted !== null && counted.total > 0);
  if (counted && counted.total > 0) {
    const done = document.createElement("b");
    done.textContent = NUMBER.format(counted.completed);
    workCount.replaceChildren(
      done,
      m.desktop_boot_of_total(
        { total: NUMBER.format(counted.total), unit },
        { locale: getLocale() }
      )
    );
  }
  // Counts are exact; a stage that reports only a percentage still fills the field by it.
  const percentOnly = counted !== null && counted.total <= 0 && counted.percent !== null;
  const fraction =
    counted && counted.total > 0
      ? counted.completed / counted.total
      : percentOnly && counted.percent !== null
        ? counted.percent / 100
        : null;
  field.paint(fraction);
  if (counted?.percent === null || counted === null) {
    progress.removeAttribute("aria-valuenow");
    progress.setAttribute("aria-valuetext", workName.textContent);
  } else {
    progress.setAttribute("aria-valuenow", String(counted.percent));
    progress.setAttribute(
      "aria-valuetext",
      percentOnly
        ? `${counted.percent}%`
        : NUMBER.format(counted.completed) +
            m.desktop_boot_of_total(
              { total: NUMBER.format(counted.total), unit },
              { locale: getLocale() }
            )
    );
  }
  workHint.textContent = view.stalled
    ? m.desktop_boot_waiting_runtime({}, { locale: getLocale() })
    : percentOnly
      ? m.desktop_boot_estimating({}, { locale: getLocale() })
      : counted
        ? estimateFor(counted.minutesLeft, counted.total, view.stalled)
        : "";
  show(workPercent, counted?.percent !== null && counted !== null);
  workPercent.textContent = counted?.percent === null || !counted ? "" : `${counted.percent}%`;
  show(notice, view.notice !== null);
  if (view.notice) {
    notice.dataset.tone = view.notice.tone;
    noticeTitle.textContent = view.notice.title;
    noticeText.textContent = view.notice.text;
    show(noticeDiagnose, view.notice.diagnostics);
  }
}

/** The game plays itself while work runs; after a failure it waits at rest for Space. */
function renderRunner(view: JourneyView): void {
  let wanted = view.layout === "journey";
  const autoplay = snapshot.state !== "error";
  show(runnerHost, wanted);
  // The reason and the actions outrank the game: it yields when the column cannot hold all three.
  if (wanted && lead.scrollHeight > lead.clientHeight) {
    wanted = false;
    show(runnerHost, false);
  }
  if (runner && (!wanted || runnerAutoplay !== autoplay)) {
    runner.stop();
    runner = null;
  }
  if (wanted && !runner) {
    runner = new BootRunner(runnerHost, { autoplay });
    runnerAutoplay = autoplay;
    runner.start();
  }
}

/** Repaints everything the clock can change; snapshots and the one-second tick both call it. */
function paint(view: JourneyView): void {
  const state = snapshot.state;
  const failed = state === "error";
  const alive = ALIVE.has(state);
  root.dataset.layout = view.layout;
  root.dataset.state = state;
  root.dataset.alive = String(alive);
  root.dataset.tone = failed
    ? "danger"
    : state === "product"
      ? "success"
      : state === "skew" || state === "disconnected" || view.stalled
        ? "warning"
        : "progress";
  const heading = titleFor(snapshot, view);
  if (title.textContent !== heading) title.textContent = heading;
  title.setAttribute("aria-live", failed ? "assertive" : "polite");
  const reason =
    failed && snapshot.error?.code === "database_upgrade_failed" && upgradeReportSaved
      ? m.desktop_boot_report_detail({}, { locale: getLocale() })
      : detailFor(snapshot, view);
  detail.textContent = reason ?? "";
  show(detail, reason !== null);
  detail.setAttribute("role", failed ? "alert" : "status");
  const attempt = snapshot.attempt;
  errorCode.textContent = failed
    ? [
        snapshot.error?.code,
        attempt ? m.desktop_boot_attempt({ attempt }, { locale: getLocale() }) : "",
      ]
        .filter(Boolean)
        .join(" · ")
    : "";
  show(errorCode, failed && errorCode.textContent !== "");
  show(byId("boot-pulse"), view.layout === "center" && alive);
  statusWord.textContent = statusWordFor(snapshot, view);
  show(elapsed, alive);
  elapsed.textContent = clock(view.elapsed);
  elapsed.setAttribute(
    "aria-label",
    m.desktop_boot_elapsed({ time: clock(view.elapsed) }, { locale: getLocale() })
  );
  const retrying = state === "starting" && attempt !== undefined && attempt > 1;
  activity.textContent = retrying
    ? m.desktop_boot_attempt({ attempt }, { locale: getLocale() })
    : "";
  show(activity, retrying);
  show(panel, view.layout === "journey");
  renderSteps(view);
  renderWork(view);
  renderRunner(view);
}

function render(payload: unknown): void {
  const input = payload && typeof payload === "object" ? (payload as ShellSnapshot) : null;
  const wasFailed = snapshot.state === "error";
  const previousCode = snapshot.error?.code;
  snapshot = input && STATES.has(input.state) ? input : { ...input, state: "error" };
  const failed = snapshot.state === "error";
  const code = snapshot.error?.code;
  // A retry or a different failure must not show the previous outcome's report.
  if (failed !== wasFailed || code !== previousCode) resetDiagnostics();
  const upgradeFailed = failed && code === "database_upgrade_failed";
  const upgradeRecoverable =
    failed && (code === "database_upgrade_disk_space" || code === "database_in_use");
  show(retry, failed && !upgradeFailed);
  show(saveReport, upgradeFailed && !upgradeReportSaved);
  show(openIssues, upgradeFailed && upgradeReportSaved);
  // Only a config failure is fixed by editing the file, so only it offers to open it.
  show(openConfig, failed && code === "config_invalid");
  show(
    openLogs,
    (failed && !upgradeFailed && !upgradeRecoverable) ||
      snapshot.state === "skew" ||
      snapshot.state === "disconnected"
  );
  show(
    quit,
    (failed && !upgradeFailed && !upgradeRecoverable) ||
      snapshot.state === "skew" ||
      snapshot.state === "disconnected"
  );
  show(
    controls,
    retry.hidden !== true ||
      saveReport.hidden !== true ||
      openIssues.hidden !== true ||
      openLogs.hidden !== true
  );
  show(technical, (failed && !upgradeRecoverable) || diagnosticsRequested);
  show(backToProgress, !failed && diagnosticsRequested);
  show(diagnose, !diagnosticsLoaded);
  show(copy, diagnosticsLoaded);
  show(exportButton, diagnosticsLoaded);
  if (failed) renderSnapshotDiagnostics();
  if (upgradeFailed && !diagnosticsLoaded) {
    void window.compozyBoot.invoke("diagnose", {}).then(showDiagnostics, () => undefined);
  }
  if (!upgradeReportSaved) setResult("");
  renderVersions();
  paint(journey.observe(snapshot, performance.now()));
}

window.compozyBoot.onState(render);
render({ state: "resolving" });
setInterval(() => paint(journey.view(performance.now())), 1000);
