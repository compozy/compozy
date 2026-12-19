import * as m from "@compozy/i18n/messages/site_download";
import type { Locale } from "@compozy/i18n";
/** Download page copy: terminal install methods and the first-run steps per platform. */
import {
  HOMEBREW_INSTALL_COMMAND,
  NPM_INSTALL_COMMAND,
  VERIFIED_INSTALLER_COMMAND,
} from "@/lib/release/install-commands";
import type { Platform } from "@/lib/release/download-offer";

export interface InstallMethod {
  id: string;
  command: string;
  note: string;
}

/** Official terminal install methods (ADR-014 §3; source builds live in the contributor guide). */
export const installMethods = (locale: Locale): readonly InstallMethod[] => [
  {
    id: "Installer",
    command: VERIFIED_INSTALLER_COMMAND,
    note: m.site_download_installer_note({}, { locale }),
  },
  {
    id: "Homebrew",
    command: HOMEBREW_INSTALL_COMMAND,
    note: m.site_download_brew_note({}, { locale }),
  },
  { id: "npm", command: NPM_INSTALL_COMMAND, note: m.site_download_npm_note({}, { locale }) },
];

export interface Step {
  title: string;
  body: string;
}

export function firstRunSteps(locale: Locale): Record<Platform, readonly Step[]> {
  const START: Step = {
    title: m.site_download_session({}, { locale }),
    body: m.site_download_session_hint({}, { locale }),
  };
  const OPEN: Step = {
    title: m.site_download_open({}, { locale }),
    body: m.site_download_open_hint({}, { locale }),
  };

  return {
    macos: [
      {
        title: m.site_download_mac({}, { locale }),
        body: m.site_download_mac_hint({}, { locale }),
      },
      OPEN,
      START,
    ],
    linux: [
      {
        title: m.site_download_linux({}, { locale }),
        body: m.site_download_linux_hint({}, { locale }),
      },
      OPEN,
      START,
    ],
    windows: [
      {
        title: m.site_download_windows({}, { locale }),
        body: m.site_download_windows_hint({}, { locale }),
      },
      OPEN,
      START,
    ],
  };
}
