import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_composer";

/** Default `max_files` of one prompt. */
export const MAX_IMAGES = 10;

/** What went wrong in the field. It has no words, because a store keeps it. */
export type ComposerNotice =
  | "too_large"
  | "refused_type"
  | "unreadable"
  | "upload_failed"
  | "camera_denied"
  | "too_many"
  /** The computer did not take the request to stop the turn. */
  | { kind: "stop_failed"; computerName: string };

export function composerNoticeText(notice: ComposerNotice, locale: Locale): string {
  switch (notice) {
    case "too_large":
      return m.mobile_composer_notice_too_large({}, { locale });
    case "refused_type":
      return m.mobile_composer_notice_refused_type({}, { locale });
    case "unreadable":
      return m.mobile_composer_notice_unreadable({}, { locale });
    case "upload_failed":
      return m.mobile_composer_notice_upload_failed({}, { locale });
    case "camera_denied":
      return m.mobile_composer_notice_camera_denied({}, { locale });
    case "too_many":
      return m.mobile_composer_notice_too_many({ count: MAX_IMAGES }, { locale });
    default:
      return m.mobile_composer_notice_stop_failed({ computer: notice.computerName }, { locale });
  }
}
