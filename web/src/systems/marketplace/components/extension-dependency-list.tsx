import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Eyebrow, Pill } from "@compozy/ui";

import type { ExtensionDependency } from "@/systems/extensions";

import {
  extensionDependencyBlockedReason,
  extensionDependencySourceLabel,
  isRegistryVerifiedDependency,
} from "./extension-dependency-model";
import { formatMarketplaceVersion } from "./marketplace-ui";

/**
 * Add's **Also installs** section: every dependency the install must add or turn on, in install
 * order, with its own trust word. A dependency Add cannot install blocks it with guidance.
 */
export function ExtensionDependencyList({
  dependencies,
}: {
  dependencies: readonly ExtensionDependency[];
}) {
  const locale = useLocale();

  if (dependencies.length === 0) return null;
  return (
    <section
      aria-label={m.marketplace_also_installs({}, { locale })}
      data-testid="extension-install-dependencies"
    >
      <Eyebrow className="text-subtle">{m.marketplace_also_installs({}, { locale })}</Eyebrow>
      <ul className="mt-2 divide-y divide-line-soft border-y border-line-soft">
        {dependencies.map(dependency => (
          <ExtensionDependencyRow dependency={dependency} key={dependency.name} />
        ))}
      </ul>
    </section>
  );
}

function ExtensionDependencyRow({ dependency }: { dependency: ExtensionDependency }) {
  const locale = useLocale();

  const version = formatMarketplaceVersion(dependency.version ?? dependency.installed_version);
  const verified = isRegistryVerifiedDependency(dependency);
  const blocked = extensionDependencyBlockedReason(dependency, locale);
  return (
    <li
      className="flex min-w-0 flex-col gap-1 py-2.5 text-small-body wrap-anywhere"
      data-testid={`extension-install-dependency-${dependency.name}`}
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="min-w-0 flex-1 basis-36 font-medium text-fg">
          {dependency.name}
          {version ? <span className="ms-1.5 text-muted-foreground">{version}</span> : null}
        </span>
        {dependency.state === "disabled" ? (
          <Pill size="xs" tone="neutral">
            {m.marketplace_turns_on({}, { locale })}
          </Pill>
        ) : null}
        {blocked ? null : (
          <Pill size="xs" tone={verified ? "neutral" : "warning"}>
            {verified
              ? m.marketplace_checked_by_compozyos_2({}, { locale })
              : m.marketplace_not_verified_2({}, { locale })}
          </Pill>
        )}
      </div>
      <span className="text-form-hint text-muted-foreground">
        {extensionDependencySourceLabel(dependency.source, locale)} · {dependency.ref}
      </span>
      {blocked ? (
        <span className="text-form-hint text-warning" role="alert">
          {blocked}
        </span>
      ) : null}
    </li>
  );
}
