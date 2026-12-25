import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
/**
 * The move dialog's step list (`_uiux.md` S3), from the move record
 * (`GET /api/session-moves/{move_id}`). Steps show only what the daemon reported: a phase that has
 * not started stays pending.
 */
import { apiErrorMessage } from "@/lib/api-client";
import type { StepProgressItem } from "@/systems/computers/components/step-progress-list";

import type { SessionMoveStatusResponse } from "../adapters/session-move-api";
import { sessionMoveSizeLabel } from "./session-move-preflight-view";

type StepId = "stop" | "copy" | "prepare" | "setup" | "start";

const ORDER: readonly StepId[] = ["stop", "copy", "prepare", "setup", "start"];

type SessionMoveStep = StepProgressItem & { title: string };

export interface SessionMoveProgressView {
  steps: SessionMoveStep[];
  /** The move committed: Cancel is gone and the source waits for the target. */
  committed: boolean;
  /** The move aborted before its commit: the session stays on the source. */
  failed: boolean;
  moved: boolean;
  /** "Stopped: dev server. They were not restarted." after a failure that stopped writers. */
  note: string | null;
  error: string | null;
}

/** Which step runs now. `null` before the first one starts, `"done"` after activation. */
function activeStep(move: SessionMoveStatusResponse): StepId | "done" | null {
  const step = move.progress.prepare_step;
  switch (move.phase) {
    case "pending":
      return null;
    case "freezing":
      return "stop";
    case "exporting":
      if (step === "setup_running") return "setup";
      if (step === "setup_done") return "start";
      return step ? "prepare" : "copy";
    case "committed":
      return "start";
    case "moved":
    case "active":
      return "done";
    default:
      return null;
  }
}

/** The step a failed move stopped at: the last phase it reached before `aborted`. */
function failedStep(move: SessionMoveStatusResponse): StepId {
  const reached = [...move.phase_history].reverse().find(entry => entry.phase !== "aborted");
  const step = move.progress.prepare_step;
  if (reached?.phase === "freezing" || reached?.phase === "pending") return "stop";
  if (reached?.phase === "exporting") {
    if (step === "setup_running") return "setup";
    return step ? "prepare" : "copy";
  }
  return "start";
}

function writerNames(move: SessionMoveStatusResponse): string {
  return move.stopped.map(writer => writer.name).join(", ");
}

function titleOf(
  id: StepId,
  done: boolean,
  move: SessionMoveStatusResponse,
  target: string,
  locale: Locale
) {
  const { bytes_done: copied, bytes_total: total } = move.progress;
  switch (id) {
    case "stop":
      return done
        ? m.session_management_stopped_processes({}, { locale })
        : m.session_management_stopping_processes({}, { locale });
    case "copy":
      if (done)
        return m.session_management_copied_value(
          {
            value: sessionMoveSizeLabel(total || move.bytes, locale),
          },
          { locale }
        );
      return total > 0
        ? m.session_management_copying_value_of_detail1(
            {
              value: sessionMoveSizeLabel(copied, locale),
              detail1: sessionMoveSizeLabel(total, locale),
            },
            { locale }
          )
        : m.session_management_copying_changes({}, { locale });
    case "prepare":
      return done
        ? m.session_management_prepared_on_target({ target }, { locale })
        : m.session_management_preparing_on_target({ target }, { locale });
    case "setup":
      return done
        ? m.session_management_ran_setup_on_target({ target }, { locale })
        : m.session_management_running_setup_on_target({ target }, { locale });
    case "start":
      return done
        ? m.session_management_started_on_target({ target }, { locale })
        : m.session_management_starting_on_target({ target }, { locale });
  }
}

export function sessionMoveProgressView(
  move: SessionMoveStatusResponse,
  locale: Locale
): SessionMoveProgressView {
  const target = move.target.computer_name || move.target.computer_id;
  const failed = move.phase === "aborted";
  const active = failed ? failedStep(move) : activeStep(move);
  const activeIndex = active === "done" ? ORDER.length : active ? ORDER.indexOf(active) : -1;
  const names = writerNames(move);
  const error = apiErrorMessage(move.error);
  const steps = ORDER.map((id, index): SessionMoveStep => {
    const done = index < activeIndex;
    let status: StepProgressItem["status"] = "pending";
    if (done) status = "done";
    else if (index === activeIndex) status = failed ? "failed" : "running";
    else if (failed) status = "skipped";
    return {
      id,
      title: titleOf(id, done, move, target, locale),
      status,
      ...(id === "stop" && names ? { caption: names } : {}),
      ...(failed && index === activeIndex && error ? { caption: error } : {}),
    };
  });
  return {
    steps,
    committed: move.phase === "committed",
    failed,
    moved: move.phase === "moved" || move.phase === "active",
    note:
      failed && names
        ? m.session_management_stopped_names_they_were_not_restarted({ names }, { locale })
        : null,
    error: failed
      ? (error ?? m.session_management_move_to_target_failed({ target }, { locale }))
      : null,
  };
}
