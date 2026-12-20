import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { ShellSnapshot } from "../../state/app-state";
import { estimateFor, workNameFor } from "./copy";
import type { JourneyView } from "./journey";
import { PointField } from "./points";

export function createWorkRenderer(byId: (id: string) => HTMLElement) {
  const work = byId("boot-work");
  const workName = byId("boot-work-name");
  const workCount = byId("boot-work-count");
  const progress = byId("boot-progress");
  const workHint = byId("boot-work-hint");
  const workPercent = byId("boot-work-percent");
  const notice = byId("boot-notice");
  const noticeTitle = byId("boot-notice-title");
  const noticeText = byId("boot-notice-text");
  const noticeDiagnose = byId("boot-notice-diagnose");
  const field = new PointField(byId("boot-field"), 52, 18);
  let previous = getLocale();
  let number = new Intl.NumberFormat(previous);
  return function renderWork(
    view: JourneyView,
    snapshot: ShellSnapshot,
    technicalOpen: boolean
  ): void {
    const running = view.layout === "journey" && snapshot.state !== "error" && view.current;
    work.hidden = !running || technicalOpen;
    if (!running || !view.current) return;
    const locale = getLocale();
    if (locale !== previous) {
      previous = locale;
      number = new Intl.NumberFormat(locale);
    }
    const counted = view.work;
    const unit =
      counted?.unit === "sessions"
        ? counted.total === 1
          ? m.desktop_boot_session({}, { locale })
          : m.desktop_boot_sessions({}, { locale })
        : counted?.total === 1
          ? m.desktop_boot_record({}, { locale })
          : m.desktop_boot_records({}, { locale });
    workName.textContent = workNameFor(view.current, snapshot.work);
    workCount.hidden = !counted || counted.total <= 0;
    if (counted && counted.total > 0) {
      const done = document.createElement("b");
      done.textContent = number.format(counted.completed);
      workCount.replaceChildren(
        done,
        m.desktop_boot_of_total({ total: number.format(counted.total), unit }, { locale })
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
          : number.format(counted.completed) +
              m.desktop_boot_of_total({ total: number.format(counted.total), unit }, { locale })
      );
    }
    workHint.textContent = view.stalled
      ? m.desktop_boot_waiting_runtime({}, { locale })
      : percentOnly
        ? m.desktop_boot_estimating({}, { locale })
        : counted
          ? estimateFor(counted.minutesLeft, counted.total, view.stalled)
          : "";
    workPercent.hidden = counted === null || counted.percent === null;
    workPercent.textContent = counted?.percent === null || !counted ? "" : `${counted.percent}%`;
    notice.hidden = view.notice === null;
    if (view.notice) {
      notice.dataset.tone = view.notice.tone;
      noticeTitle.textContent = view.notice.title;
      noticeText.textContent = view.notice.text;
      noticeDiagnose.hidden = !view.notice.diagnostics;
    }
  };
}
