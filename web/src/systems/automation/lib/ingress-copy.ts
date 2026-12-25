import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
type IngressReachability = "off" | "unconfirmed" | "live" | "broken" | "reconfirmation_required";
type IngressTone = "neutral" | "warning" | "success" | "destructive";

const ingressReachabilityCopyForLocale = (
  locale = getLocale()
): Record<IngressReachability, { label: string; tone: IngressTone; detail: string }> => ({
  off: {
    label: m.automation_off({}, { locale }),
    tone: "neutral",
    detail: m.automation_public_delivery_ingress_is_turned_off_so_this({}, { locale }),
  },
  unconfirmed: {
    label: m.automation_unconfirmed({}, { locale }),
    tone: "warning",
    detail: m.automation_confirm_this_subject_against_the_current_public_address({}, { locale }),
  },
  live: {
    label: m.automation_live({}, { locale }),
    tone: "success",
    detail: m.automation_confirmed_against_the_verified_public_address({}, { locale }),
  },
  broken: {
    label: m.automation_broken({}, { locale }),
    tone: "destructive",
    detail: m.automation_the_public_address_is_no_longer_reachable({}, { locale }),
  },
  reconfirmation_required: {
    label: m.automation_needs_confirmation({}, { locale }),
    tone: "warning",
    detail: m.automation_the_public_address_changed_confirm_again_before_senders({}, { locale }),
  },
});

export function ingressReachabilityCopy(reachability: string, locale = getLocale()) {
  if (isIngressReachability(reachability, locale)) {
    return ingressReachabilityCopyForLocale(locale)[reachability];
  }
  return {
    label: m.automation_unknown({}, { locale }),
    tone: "neutral" as IngressTone,
    detail: m.automation_delivery_status_is_unavailable({}, { locale }),
  };
}

function isIngressReachability(value: string, locale = getLocale()): value is IngressReachability {
  return Object.prototype.hasOwnProperty.call(ingressReachabilityCopyForLocale(locale), value);
}
