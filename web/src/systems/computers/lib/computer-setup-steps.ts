import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/computers";

import { isSingular } from "@/lib/plural";

import type { StepProgressItem } from "../components/step-progress-list";
import type { ComputerFixture } from "./remote-computers-types";

/** The four hops of a connection. A hop has a caption only after the check passed. */
export function buildConnectionCheckSteps(
  computer: ComputerFixture,
  passed: boolean,
  locale: Locale = getLocale()
): StepProgressItem[] {
  const hops = [
    {
      id: "cloud",
      title: m.computers_compozy_cloud({}, { locale }),
      caption: m.computers_ssh_verified_grant({}, { locale }),
    },
    {
      id: "route",
      title: m.computers_ssh_route({}, { locale }),
      caption: computer.routeInUse
        ? m.computers_ssh_route_connected({ route: computer.routeInUse.label }, { locale })
        : m.computers_ssh_healthy({}, { locale }),
    },
    {
      id: "computer",
      title: m.computers_ssh_computer({}, { locale }),
      caption: `CompozyOS ${computer.version}`,
    },
    {
      id: "sign_in",
      title: m.computers_ssh_sign_in({}, { locale }),
      caption: grantedPermissionsText(computer.scopes.length, locale),
    },
  ];
  return hops.map<StepProgressItem>(({ caption, ...hop }) =>
    passed ? { ...hop, caption, status: "done" } : { ...hop, status: "pending" }
  );
}

function grantedPermissionsText(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.computers_ssh_granted_one({ count }, { locale })
    : m.computers_ssh_granted_other({ count }, { locale });
}
