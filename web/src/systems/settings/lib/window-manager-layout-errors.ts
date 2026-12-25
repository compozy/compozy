import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";

const layoutMessages = {
  readFile: m.settings_layout_the_selected_file_could_not_be_read,
  invalidFile: m.settings_layout_the_selected_file_is_not_a_layout_document,
  scope: m.settings_layout_layouts_for_this_project_and_profile_arent_available,
  savedFailed: m.settings_layout_couldnt_open_this_saved_layout_try_again,
  savedRefused: m.settings_layout_this_saved_layout_could_not_be_opened,
  refused: m.settings_layout_compozyos_cant_open_this_layout_document_it_may,
  tooLarge: m.settings_layout_this_layout_document_is_too_large_to_open,
  failed: m.settings_layout_couldnt_check_the_layout_file_try_again,
  apply: m.settings_layout_unable_to_apply_the_layout_9,
  saveConfig: m.settings_layout_unable_to_save_window_manager_settings,
  deleteProfile: m.settings_layout_unable_to_delete_the_layout_profile_9,
  saveProfile: m.settings_layout_unable_to_save_the_layout_profile_9,
};

export class LayoutEditorError extends Error {
  readonly code: keyof typeof layoutMessages;

  constructor(code: keyof typeof layoutMessages) {
    super(code);
    this.code = code;
    this.name = "LayoutEditorError";
  }
}

/** Keep daemon errors intact so callers can still inspect their status and revision. */
export function layoutEditorError(error: Error | null, locale: Locale): Error | null {
  return error instanceof LayoutEditorError
    ? new Error(layoutMessages[error.code]({}, { locale }))
    : error;
}
