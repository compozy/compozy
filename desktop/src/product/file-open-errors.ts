import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import type { OpenInEditorErrorCode } from "./open-in-editor-contract";
const ERROR_MESSAGES: Record<
  Exclude<OpenInEditorErrorCode, "not_found" | "not_a_file">,
  typeof m.desktop_dialog_target_unknown
> = {
  target_unknown: m.desktop_dialog_target_unknown,
  target_unavailable: m.desktop_dialog_target_unavailable,
  unsafe_file: m.desktop_dialog_unsafe_file,
  editor_invalid: m.desktop_dialog_editor_invalid,
  editor_unavailable: m.desktop_dialog_editor_unavailable,
  editor_not_configured: m.desktop_dialog_editor_not_configured,
  editor_failed: m.desktop_dialog_editor_failed,
};

export class OpenFailure extends Error {
  readonly code: OpenInEditorErrorCode;

  constructor(code: OpenInEditorErrorCode, message: string) {
    super(message);
    this.code = code;
  }
}

export function failure(code: keyof typeof ERROR_MESSAGES, detail?: string): OpenFailure {
  const message = ERROR_MESSAGES[code]({}, { locale: getLocale() });
  return new OpenFailure(code, detail ? `${message} ${detail}` : message);
}
