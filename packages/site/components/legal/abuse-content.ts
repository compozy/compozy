import * as m from "@compozy/i18n/messages/site_legal";
import type { Locale } from "@compozy/i18n";
import type { LegalDocument } from "./legal-content";

export function abuseReport(locale: Locale): Omit<LegalDocument, "id"> {
  return {
    navLabel: m.site_legal_abuse_tab({}, { locale }),
    title: m.site_legal_abuse({}, { locale }),
    metaTitle: m.site_legal_abuse_meta_title({}, { locale }),
    metaDescription: m.site_legal_abuse_meta_desc({}, { locale }),
    route: "/abuse",
    summary: m.site_legal_abuse_summary({}, { locale }),
    lastUpdated: m.site_legal_abuse_date({}, { locale }),
    sections: [
      {
        id: "what-to-include",
        title: m.site_legal_include({}, { locale }),
        body: m.site_legal_include_body({}, { locale }),
      },
      {
        id: "what-happens-next",
        title: m.site_legal_next({}, { locale }),
        body: m.site_legal_next_body({}, { locale }),
      },
    ],
  };
}
