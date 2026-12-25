import * as m from "@compozy/i18n/messages/theme";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";

import { useSettingsShell, useUpdateSettingsShell } from "@/systems/settings";

import type { FontAppearance, FontRole } from "../lib/font-appearance";

export interface FontAppearanceHandle {
  appearance: FontAppearance;
  /** False until the daemon answered — the boot cache paints meanwhile. */
  loaded: boolean;
  /** Persists one role's family (`""` resets it) for every connected client. */
  setFont: (role: FontRole, family: string) => void;
  saving: boolean;
}

/**
 * The operator's Appearance fonts, read from the daemon-wide
 * `[shell.appearance]` section (`compozy config get/set shell.appearance.*`).
 * A write sends only the changed key, so it never rewrites session-list
 * preferences or the other font.
 */
export function useFontAppearance(): FontAppearanceHandle {
  const locale = useLocale();
  const query = useSettingsShell();
  const mutation = useUpdateSettingsShell();
  const stored = query.data?.config.appearance;

  return {
    appearance: { sans: stored?.ui_font ?? "", mono: stored?.mono_font ?? "" },
    loaded: query.data !== undefined,
    setFont: (role, family) => {
      // mutateAsync, not mutate callbacks: TanStack only runs per-call callbacks
      // for the latest call, so an earlier overlapping save would fail silently.
      // The serialized `settings-shell` mutation queue attaches and advances
      // `expected_revision` per write so rapid changes do not conflict with each other.
      mutation
        .mutateAsync({
          config: {
            sessions: {},
            appearance: role === "sans" ? { ui_font: family } : { mono_font: family },
          },
        })
        .catch((error: unknown) => {
          if (
            error instanceof Error &&
            Reflect.get(error, "status") === 409 &&
            Reflect.get(error, "code") === "settings_stale"
          ) {
            void query.refetch();
          }
          const subject =
            role === "sans"
              ? m.theme_interface_font({}, { locale })
              : m.theme_code_font({}, { locale });
          toast.error(
            error instanceof Error && error.message
              ? m.theme_couldnt_save_the({ subject, message: error.message }, { locale })
              : m.theme_couldnt_save_the_try_again({ subject }, { locale })
          );
        });
    },
    saving: mutation.isPending,
  };
}
