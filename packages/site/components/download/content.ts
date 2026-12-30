import * as m from "@compozy/i18n/messages/site_download";
import type { Locale } from "@compozy/i18n";
/** Download page copy: terminal install methods, first-run steps, next steps, and FAQ data. */
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";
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

export interface DownloadNextStep {
  readonly label: string;
  readonly href: string;
}

export function downloadNextSteps(locale: Locale): readonly DownloadNextStep[] {
  return [
    {
      label: m.site_download_install_guide({}, { locale }),
      href: "/docs/getting-started/installation",
    },
    {
      label: m.site_download_quick_start({}, { locale }),
      href: "/docs/getting-started/quick-start",
    },
    {
      label: m.site_download_compare_plans({}, { locale }),
      href: "/pricing",
    },
    {
      label: m.site_download_release_history({}, { locale }),
      href: "/changelog",
    },
  ];
}

export interface DownloadFaqItem {
  readonly id: string;
  readonly question: string;
  readonly answer: readonly string[];
  readonly link?: { readonly label: string; readonly href: string };
}

/** Grounded download FAQ items reused by the visible section and JSON-LD builders. */
export function downloadFaq(locale: Locale): readonly DownloadFaqItem[] {
  const count = BUILTIN_PROVIDER_COUNT.toLocaleString(locale);
  return [
    {
      id: "supported-platforms",
      question: m.site_download_faq_os_q({}, { locale }),
      answer: [
        m.site_download_faq_os_a1({}, { locale }),
        m.site_download_faq_os_a2({}, { locale }),
      ],
    },
    {
      id: "app-vs-cli",
      question: m.site_download_faq_diff_q({}, { locale }),
      answer: [
        m.site_download_faq_diff_a1({}, { locale }),
        m.site_download_faq_diff_a2({}, { locale }),
      ],
    },
    {
      id: "verify-download",
      question: m.site_download_faq_verify_q({}, { locale }),
      answer: [
        m.site_download_faq_verify_a1({}, { locale }),
        m.site_download_faq_verify_a2({}, { locale }),
      ],
    },
    {
      id: "agent-clis",
      question: m.site_download_faq_agents_q({}, { locale }),
      answer: [
        m.site_download_faq_agents_a1({ count }, { locale }),
        m.site_download_faq_agents_a2({}, { locale }),
      ],
      link: {
        label: m.site_download_faq_agents_link({}, { locale }),
        href: "/docs/agents/providers",
      },
    },
    {
      id: "offline-use",
      question: m.site_download_faq_offline_q({}, { locale }),
      answer: [
        m.site_download_faq_offline_a1({}, { locale }),
        m.site_download_faq_offline_a2({}, { locale }),
      ],
      link: {
        label: m.site_download_faq_offline_link({}, { locale }),
        href: "/docs/account/sign-in",
      },
    },
  ];
}
