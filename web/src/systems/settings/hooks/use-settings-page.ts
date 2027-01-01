import { useLocale } from "@compozy/i18n/react";
import { useMatchRoute } from "@tanstack/react-router";

import { SETTINGS_ROOT_PATH, filterSettingsSections, settingsSectionPath } from "../lib/sections";
import type { SettingsSectionDescriptor } from "../types";
import { restartDialogStore } from "../stores/restart-dialog-store";
import { useScheduledRestart } from "./use-scheduled-restart";
import { useSettingsRestart } from "./use-settings-restart";

interface UseSettingsPageOptions {
  currentSlug?: string;
}

function useSettingsPage(options: UseSettingsPageOptions = {}) {
  const sections = filterSettingsSections("", useLocale());
  const matchRoute = useMatchRoute();
  const restart = useSettingsRestart();

  let matchedSection: SettingsSectionDescriptor | null = null;
  if (options.currentSlug) {
    matchedSection = sections.find(section => section.slug === options.currentSlug) ?? null;
  }
  if (!matchedSection) {
    matchedSection =
      sections.find(section =>
        matchRoute({ to: settingsSectionPath(section.slug), fuzzy: true })
      ) ?? null;
  }

  const { openSchedule } = useScheduledRestart();
  // A scheduled restart already answers this notice. The menubar shows it.
  const isRestartNoticeVisible =
    (restart.isRestartRequired && !restart.isNoticeSnoozed && !openSchedule) ||
    restart.operationId !== null;

  const restartNotice = {
    isVisible: isRestartNoticeVisible,
    isRestartRequired: restart.isRestartRequired,
    operationId: restart.operationId,
    status: restart.status,
    failureReason: restart.failureReason,
    activeSessionCount: restart.activeSessionCount,
    lastMutation: restart.lastMutation,
    trigger: () => restartDialogStore.trigger.restartDialogOpened({ action: "restart" }),
    isTriggerPending: restart.isTriggerPending,
    isOutageProlonged: restart.isOutageProlonged,
    triggerError: restart.triggerError,
    dismiss: restart.dismiss,
  } as const;

  return {
    sections,
    rootPath: SETTINGS_ROOT_PATH,
    activeSection: matchedSection,
    activeSectionSlug: matchedSection?.slug ?? null,
    sectionPath: (slug: SettingsSectionDescriptor["slug"]) => settingsSectionPath(slug),
    restart: restartNotice,
  };
}

export { useSettingsPage };
