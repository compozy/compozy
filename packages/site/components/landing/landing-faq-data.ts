import * as m from "@compozy/i18n/messages/site_landing";
import type { Locale } from "@compozy/i18n";

import { HREF } from "@/components/landing/content";
import { BUILTIN_PROVIDER_COUNT } from "@/components/landing/provider-data";

export interface LandingFaqItem {
  readonly id: string;
  readonly question: string;
  readonly answer: readonly string[];
  readonly link?: { readonly label: string; readonly href: string };
}

/** Grounded homepage FAQ items reused by the visible section and JSON-LD builders. */
export function landingFaq(locale: Locale): readonly LandingFaqItem[] {
  const count = BUILTIN_PROVIDER_COUNT.toLocaleString(locale);
  return [
    {
      id: "what-is-compozyos",
      question: m.site_landing_faq_what_q({}, { locale }),
      answer: [
        m.site_landing_faq_what_a1({}, { locale }),
        m.site_landing_faq_what_a2({}, { locale }),
      ],
    },
    {
      id: "supported-agents",
      question: m.site_landing_faq_agents_q({}, { locale }),
      answer: [
        m.site_landing_faq_agents_a1({ count }, { locale }),
        m.site_landing_faq_agents_a2({}, { locale }),
      ],
      link: {
        label: m.site_landing_supported({}, { locale }),
        href: HREF.providers,
      },
    },
    {
      id: "how-it-differs",
      question: m.site_landing_faq_diff_q({}, { locale }),
      answer: [
        m.site_landing_faq_diff_a1({}, { locale }),
        m.site_landing_faq_diff_a2({}, { locale }),
      ],
      link: {
        label: m.site_landing_compare_more({}, { locale }),
        href: HREF.compare,
      },
    },
    {
      id: "free-and-open-source",
      question: m.site_landing_faq_free_q({}, { locale }),
      answer: [
        m.site_landing_faq_free_a1({}, { locale }),
        m.site_landing_faq_free_a2({}, { locale }),
      ],
      link: {
        label: m.site_landing_faq_free_link({}, { locale }),
        href: HREF.pricing,
      },
    },
    {
      id: "code-and-privacy",
      question: m.site_landing_faq_privacy_q({}, { locale }),
      answer: [
        m.site_landing_faq_privacy_a1({}, { locale }),
        m.site_landing_faq_privacy_a2({}, { locale }),
      ],
      link: {
        label: m.site_landing_faq_privacy_link({}, { locale }),
        href: HREF.privacy,
      },
    },
  ];
}
