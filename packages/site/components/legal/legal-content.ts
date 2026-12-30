import * as m from "@compozy/i18n/messages/site_legal";
import type { Locale } from "@compozy/i18n";
/** Legal documents for `/legal/terms`, `/legal/privacy`, and `/legal/refunds` (ADR-014 §8). */

export type LegalDocId = "terms" | "privacy" | "refunds";

export interface LegalSection {
  readonly id: string;
  readonly title: string;
  readonly body: string;
}

export interface LegalDocument {
  readonly id: LegalDocId;
  readonly navLabel: string;
  readonly title: string;
  readonly metaTitle: string;
  readonly metaDescription: string;
  readonly route: string;
  readonly summary: string;
  readonly lastUpdated: string;
  readonly sections: readonly LegalSection[];
}

export const LEGAL_DOC_IDS: readonly LegalDocId[] = ["terms", "privacy", "refunds"];

export function legalDocuments(locale: Locale): Record<LegalDocId, LegalDocument> {
  return {
    terms: {
      id: "terms",
      navLabel: m.site_legal_terms_tab({}, { locale }),
      title: m.site_legal_terms({}, { locale }),
      metaTitle: m.site_legal_terms_meta_title({}, { locale }),
      metaDescription: m.site_legal_terms_meta_desc({}, { locale }),
      route: "/legal/terms",
      summary: m.site_legal_terms_summary({}, { locale }),
      lastUpdated: m.site_legal_date({}, { locale }),
      sections: [
        {
          id: "entity-and-governing-law",
          title: m.site_legal_jurisdiction({}, { locale }),
          body: m.site_legal_jurisdiction_body({}, { locale }),
        },
        {
          id: "eligibility-and-accounts",
          title: m.site_legal_eligibility({}, { locale }),
          body: m.site_legal_eligibility_body({}, { locale }),
        },
        {
          id: "software-and-cloud-service",
          title: m.site_legal_software({}, { locale }),
          body: m.site_legal_software_body({}, { locale }),
        },
        {
          id: "acceptable-use-and-suspension",
          title: m.site_legal_acceptable({}, { locale }),
          body: m.site_legal_acceptable_body({}, { locale }),
        },
        {
          id: "subscriptions-renewal-and-cancellation",
          title: m.site_legal_subscription({}, { locale }),
          body: m.site_legal_subscription_body({}, { locale }),
        },
        {
          id: "hosted-routes-and-fair-use",
          title: m.site_legal_hosted({}, { locale }),
          body: m.site_legal_hosted_body({}, { locale }),
        },
        {
          id: "no-sla-and-liability-limits",
          title: m.site_legal_liability({}, { locale }),
          body: m.site_legal_liability_body({}, { locale }),
        },
        {
          id: "changes-and-contact",
          title: m.site_legal_contact({}, { locale }),
          body: m.site_legal_contact_body({}, { locale }),
        },
      ],
    },

    privacy: {
      id: "privacy",
      navLabel: m.site_legal_privacy_tab({}, { locale }),
      title: m.site_legal_privacy({}, { locale }),
      metaTitle: m.site_legal_privacy_meta_title({}, { locale }),
      metaDescription: m.site_legal_privacy_meta_desc({}, { locale }),
      route: "/legal/privacy",
      summary: m.site_legal_privacy_summary({}, { locale }),
      lastUpdated: m.site_legal_date({}, { locale }),
      sections: [
        {
          id: "who-we-are",
          title: m.site_legal_identity({}, { locale }),
          body: m.site_legal_identity_body({}, { locale }),
        },
        {
          id: "data-we-store",
          title: m.site_legal_stored({}, { locale }),
          body: m.site_legal_stored_body({}, { locale }),
        },
        {
          id: "data-we-never-store",
          title: m.site_legal_never({}, { locale }),
          body: m.site_legal_never_body({}, { locale }),
        },
        {
          id: "purposes-and-legal-bases",
          title: m.site_legal_purposes({}, { locale }),
          body: m.site_legal_purposes_body({}, { locale }),
        },
        {
          id: "retention-and-deletion",
          title: m.site_legal_retention({}, { locale }),
          body: m.site_legal_retention_body({}, { locale }),
        },
        {
          id: "sub-processors",
          title: m.site_legal_processors({}, { locale }),
          body: m.site_legal_processors_body({}, { locale }),
        },
        {
          id: "cookies-and-analytics",
          title: m.site_legal_cookies({}, { locale }),
          body: m.site_legal_cookies_body({}, { locale }),
        },
        {
          id: "your-rights-and-lgpd-contact",
          title: m.site_legal_rights({}, { locale }),
          body: m.site_legal_rights_body({}, { locale }),
        },
        {
          id: "international-transfers",
          title: m.site_legal_transfers({}, { locale }),
          body: m.site_legal_transfers_body({}, { locale }),
        },
      ],
    },

    refunds: {
      id: "refunds",
      navLabel: m.site_legal_refunds_tab({}, { locale }),
      title: m.site_legal_refunds({}, { locale }),
      metaTitle: m.site_legal_refunds_meta_title({}, { locale }),
      metaDescription: m.site_legal_refunds_meta_desc({}, { locale }),
      route: "/legal/refunds",
      summary: m.site_legal_refunds_summary({}, { locale }),
      lastUpdated: m.site_legal_refunds_date({}, { locale }),
      sections: [
        {
          id: "14-day-full-refund-window",
          title: m.site_legal_window({}, { locale }),
          body: m.site_legal_window_body({}, { locale }),
        },
        {
          id: "after-14-days-and-cancellations",
          title: m.site_legal_expired({}, { locale }),
          body: m.site_legal_expired_body({}, { locale }),
        },
        {
          id: "deleting-your-account-while-on-pro",
          title: m.site_legal_delete({}, { locale }),
          body: m.site_legal_delete_body({}, { locale }),
        },
        {
          id: "switching-between-monthly-and-annual",
          title: m.site_legal_billing({}, { locale }),
          body: m.site_legal_billing_body({}, { locale }),
        },
        {
          id: "how-to-request-a-refund",
          title: m.site_legal_request({}, { locale }),
          body: m.site_legal_request_body({}, { locale }),
        },
      ],
    },
  };
}
