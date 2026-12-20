import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { ShellSnapshot } from "../../state/app-state";

export type StepId = "download" | "verify" | "install" | "migrate" | "start" | "connect";
export type StepStatus = "done" | "current" | "pending" | "failed";

export interface JourneyStep {
  readonly id: StepId;
  readonly label: string;
  readonly status: StepStatus;
  /** How long a finished step took, or the attempt a failed start reached. */
  readonly meta?: string;
}

export interface JourneyWork {
  readonly completed: number;
  /** 0 while the runtime is still counting the stage's work or reports only a percentage. */
  readonly total: number;
  readonly unit: "sessions" | "records";
  readonly percent: number | null;
  /** Remaining minutes at the observed rate; null until the rate is known. */
  readonly minutesLeft: number | null;
}

export interface JourneyNotice {
  readonly tone: "info" | "warning";
  readonly title: string;
  readonly text: string;
  /** A warning offers diagnostics as well as logs. */
  readonly diagnostics: boolean;
}

export interface JourneyView {
  readonly layout: "center" | "journey";
  readonly steps: readonly JourneyStep[];
  readonly current: StepId | null;
  readonly work: JourneyWork | null;
  readonly notice: JourneyNotice | null;
  /** Whole seconds since the window started observing this boot or its latest retry. */
  readonly elapsed: number;
  readonly stalled: boolean;
}

const LABELS: Record<StepId, typeof m.desktop_boot_download> = {
  download: m.desktop_boot_download,
  verify: m.desktop_boot_verify,
  install: m.desktop_boot_install,
  migrate: m.desktop_boot_migrate,
  start: m.desktop_boot_start,
  connect: m.desktop_boot_connect,
};
/** An app-driven runtime update downloads; the bundled runtime is verified, then installed. */
const UPDATE_FLOW: readonly StepId[] = ["download", "verify", "install", "start", "connect"];
const BOOT_FLOW: readonly StepId[] = ["verify", "install", "migrate", "start", "connect"];
/** Work that has not advanced for this long gets the slow-step notice with logs and diagnostics. */
export const STALL_AFTER_MS = 120_000;
/** A long data upgrade explains itself once it has run this long. */
export const LONG_AFTER_MS = 30_000;
/** The estimate waits for this much observed work so a first burst does not promise too much. */
const ESTIMATE_AFTER_MS = 10_000;

/** `18s`, `4m 07s`, `1h 02m`: compact durations for finished steps. */
export function formatDuration(milliseconds: number): string {
  if (milliseconds < 1000) return "<1s";
  const seconds = Math.round(milliseconds / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ${String(seconds % 60).padStart(2, "0")}s`;
  return `${Math.floor(minutes / 60)}h ${String(minutes % 60).padStart(2, "0")}m`;
}

/** The step a snapshot reports, or null for states that are not part of a journey. */
export function stepOf(snapshot: ShellSnapshot): StepId | null {
  switch (snapshot.state) {
    case "provisioning":
      // A completed provision reports `verify`: the copy is in place and being checked.
      return snapshot.stage === "migrate" ? "migrate" : "install";
    case "updating":
      if (snapshot.stage === "ready") return "connect";
      return snapshot.stage && snapshot.stage !== "migrate" ? snapshot.stage : "download";
    case "starting":
      return snapshot.stage === "ready" ? "connect" : "start";
    case "attaching":
      return "connect";
    default:
      return null;
  }
}

interface Sample {
  readonly completed: number;
  readonly total: number;
  readonly at: number;
}

/**
 * Follows one boot across snapshots: which steps ran, how long each took, whether the counted
 * work still advances and how long it has left. Everything is observed from the snapshot stream,
 * so the window never claims a step or a number the runtime did not report.
 */
export class BootJourney {
  #startedAt: number;
  #flow: "boot" | "update" | null = null;
  #migrated = false;
  #current: StepId | null = null;
  #stepStartedAt: number;
  #lastAdvance: number;
  #first: Sample | null = null;
  #last: Sample | null = null;
  /** A stage that reports only a percentage still shows it and still counts as advancing. */
  #pct: number | null = null;
  #durations = new Map<StepId, number>();
  #snapshot: ShellSnapshot = { state: "resolving" };

  constructor(now: number) {
    this.#startedAt = now;
    this.#stepStartedAt = now;
    this.#lastAdvance = now;
  }

  observe(snapshot: ShellSnapshot, now: number): JourneyView {
    // A retry after a failure is a new boot: its clock, steps and samples exclude the failed one.
    if (this.#snapshot.state === "error" && snapshot.state !== "error") this.#restart(now);
    this.#snapshot = snapshot;
    const step = stepOf(snapshot);
    if (snapshot.state === "updating") this.#flow = "update";
    else if (step === "install" || step === "migrate") this.#flow ??= "boot";
    if (step === "migrate") this.#migrated = true;
    if (step && step !== this.#current) {
      if (this.#current) this.#durations.set(this.#current, now - this.#stepStartedAt);
      this.#current = step;
      this.#stepStartedAt = now;
      this.#lastAdvance = now;
      this.#first = null;
      this.#last = null;
      this.#pct = null;
    }
    this.#sample(snapshot, now);
    return this.view(now);
  }

  #restart(now: number): void {
    this.#startedAt = now;
    this.#flow = null;
    this.#migrated = false;
    this.#current = null;
    this.#stepStartedAt = now;
    this.#lastAdvance = now;
    this.#first = null;
    this.#last = null;
    this.#pct = null;
    this.#durations.clear();
  }

  #sample(snapshot: ShellSnapshot, now: number): void {
    if (snapshot.completed === undefined || snapshot.total === undefined) {
      if (snapshot.pct !== undefined && snapshot.pct !== this.#pct) {
        this.#pct = snapshot.pct;
        this.#lastAdvance = now;
      }
      return;
    }
    const sample = { completed: snapshot.completed, total: snapshot.total, at: now };
    const last = this.#last;
    // A count that drops is a new run of the stage: its estimate must not span the earlier run.
    const restarted = last !== null && sample.completed < last.completed;
    if (!last || last.completed !== sample.completed || last.total !== sample.total) {
      this.#lastAdvance = now;
      this.#last = sample;
    }
    if (!this.#first || restarted || (this.#first.total !== sample.total && sample.total > 0)) {
      this.#first = sample;
    }
  }

  /** The view at `now`; the page calls it every second so clocks and notices stay current. */
  view(now: number): JourneyView {
    const snapshot = this.#snapshot;
    const failed = snapshot.state === "error";
    const running = ["provisioning", "starting", "updating", "attaching"].includes(snapshot.state);
    const work = running ? this.#work(now) : null;
    const idle = now - this.#lastAdvance;
    // An indeterminate copy-then-swap upgrade reports no row counts; never mark it stalled.
    const indeterminateUpgrade = running && this.#current === "migrate" && work === null;
    const stalled =
      running && this.#current !== null && !indeterminateUpgrade && idle >= STALL_AFTER_MS;
    // A stalled plain start leaves the centered layout so its notice can offer logs and diagnostics.
    const layout =
      failed || stalled || (this.#flow !== null && running) || snapshot.state === "updating"
        ? "journey"
        : "center";
    return {
      layout,
      steps: this.#flow ? this.#steps(failed) : [],
      current: running || failed ? this.#current : null,
      work,
      notice: running ? this.#notice(work, idle, now) : null,
      elapsed: Math.floor((now - this.#startedAt) / 1000),
      stalled,
    };
  }

  #steps(failed: boolean): JourneyStep[] {
    const flow = (this.#flow === "update" ? UPDATE_FLOW : BOOT_FLOW).filter(
      id => id !== "migrate" || this.#migrated
    );
    const at = this.#current ? flow.indexOf(this.#current) : -1;
    return flow.map((id, index): JourneyStep => {
      let status: StepStatus = "pending";
      if (index < at) status = "done";
      else if (index === at) status = failed ? "failed" : "current";
      const duration = this.#durations.get(id);
      const attempt = this.#snapshot.attempt;
      let meta: string | undefined;
      if (status === "done" && duration !== undefined) meta = formatDuration(duration);
      else if (status === "failed" && id === "start" && attempt)
        meta = m.desktop_boot_attempt_short({ attempt }, { locale: getLocale() });
      const label = LABELS[id]({}, { locale: getLocale() });
      return meta === undefined ? { id, label, status } : { id, label, status, meta };
    });
  }

  #work(now: number): JourneyWork | null {
    const last = this.#last;
    if (!last) {
      if (this.#pct === null) return null;
      const unit = this.#snapshot.work ?? "records";
      return { completed: 0, total: 0, unit, percent: this.#pct, minutesLeft: null };
    }
    const percent =
      last.total > 0 ? Math.min(100, Math.floor((last.completed * 100) / last.total)) : null;
    return {
      completed: last.completed,
      total: last.total,
      unit: this.#snapshot.work ?? "records",
      percent,
      minutesLeft: this.#minutesLeft(last, now),
    };
  }

  #minutesLeft(last: Sample, now: number): number | null {
    const first = this.#first;
    if (!first || last.total <= 0 || now - this.#lastAdvance >= STALL_AFTER_MS) return null;
    const span = last.at - first.at;
    const done = last.completed - first.completed;
    if (span < ESTIMATE_AFTER_MS || done <= 0) return null;
    return (last.total - last.completed) / (done / span) / 60_000;
  }

  #notice(work: JourneyWork | null, idle: number, now: number): JourneyNotice | null {
    if (this.#current === null) return null;
    if (this.#current === "migrate" && work === null) {
      if (now - this.#stepStartedAt >= LONG_AFTER_MS) {
        return {
          tone: "info",
          title: m.desktop_boot_large({}, { locale: getLocale() }),
          text: m.desktop_boot_large_text({}, { locale: getLocale() }),
          diagnostics: false,
        };
      }
      return null;
    }
    if (idle >= STALL_AFTER_MS) {
      const minutes = Math.floor(idle / 60_000);
      return {
        tone: "warning",
        title: work
          ? m.desktop_boot_no_progress({ minutes }, { locale: getLocale() })
          : m.desktop_boot_stalled({ minutes }, { locale: getLocale() }),
        text: m.desktop_boot_waiting_logs({}, { locale: getLocale() }),
        diagnostics: true,
      };
    }
    if (this.#current === "migrate" && work && now - this.#stepStartedAt >= LONG_AFTER_MS) {
      return {
        tone: "info",
        title:
          work.unit === "sessions"
            ? m.desktop_boot_long_history({}, { locale: getLocale() })
            : m.desktop_boot_large({}, { locale: getLocale() }),
        text:
          work.unit === "sessions" && work.total > 0
            ? work.total === 1
              ? m.desktop_boot_history_one({}, { locale: getLocale() })
              : m.desktop_boot_history_count(
                  { count: work.total.toLocaleString(getLocale()) },
                  { locale: getLocale() }
                )
            : m.desktop_boot_large_text({}, { locale: getLocale() }),
        diagnostics: false,
      };
    }
    return null;
  }
}
