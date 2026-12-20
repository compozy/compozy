import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import type { ExtensionDependency, ExtensionInstallPreview } from "@/systems/extensions";
import type { ExtensionInstallRequest } from "../types";

/** One consent decision a dependency needs before the joint install, in preview order. */
export interface ExtensionDependencyGate {
  name: string;
  requiredBy: string[];
}

const sourceLabelForLocale = (locale = getLocale()): Record<string, string> => ({
  curated: m.marketplace_curated_catalog({}, { locale }),
  git: m.marketplace_git_url({}, { locale }),
  github: m.marketplace_github_release({}, { locale }),
  local_path: m.marketplace_local_path({}, { locale }),
  marketplace: m.marketplace_marketplace({}, { locale }),
});

export function extensionDependencySourceLabel(source: string, locale = getLocale()): string {
  return sourceLabelForLocale(locale)[source] ?? source;
}

/**
 * Only the recorded official or community tier is registry verification; consent an installed
 * dependency was granted earlier is not.
 */
export function isRegistryVerifiedDependency(dependency: ExtensionDependency): boolean {
  if (dependency.consent_required) return false;
  return dependency.registry_tier === "official" || dependency.registry_tier === "community";
}

/** The dependencies Add acts on; a met dependency needs nothing and stays hidden. */
export function unmetExtensionDependencies(
  preview: Pick<ExtensionInstallPreview, "dependencies">
): ExtensionDependency[] {
  return (preview.dependencies ?? []).filter(dependency => dependency.state !== "met");
}

/**
 * A dependency Add cannot install blocks it: an installed one below the required version, a source
 * with no satisfying version, or a different copy another profile or workspace uses. Nothing is
 * auto-updated.
 */
export function blockedExtensionDependencies(
  preview: Pick<ExtensionInstallPreview, "dependencies">
): ExtensionDependency[] {
  return (preview.dependencies ?? []).filter(
    dependency => extensionDependencyBlockedReason(dependency) !== null
  );
}

/**
 * The guidance a blocking dependency row shows, or null when Add can install the dependency. The
 * daemon's retry_command is the only command that can unblock it; without one, no update reaches
 * min_version and the copy must be reinstalled from a source that provides it.
 */
export function extensionDependencyBlockedReason(
  dependency: ExtensionDependency,
  locale = getLocale()
): string | null {
  const minVersion = dependency.min_version ?? m.marketplace_the_required_version({}, { locale });
  const run = dependency.retry_command;
  if (dependency.state === "installed_elsewhere") {
    const copy = m.marketplace_another_profile_or_workspace_uses_a_different_copy(
      { name: dependency.name },
      { locale }
    );
    return run
      ? m.marketplace_copy_run_run_first({ copy, run }, { locale })
      : m.marketplace_copy_reinstall_it_there_from_a_source_with({ copy, minVersion }, { locale });
  }
  if (dependency.state !== "version_unmet") return null;
  if (!dependency.installed_version) {
    return m.marketplace_its_source_has_no_version_of_name_at(
      { name: dependency.name, minVersion },
      { locale }
    );
  }
  return run
    ? m.marketplace_update_name_to_minversion_or_later_first_run(
        { name: dependency.name, minVersion, run },
        { locale }
      )
    : m.marketplace_no_update_of_name_reaches_minversion_reinstall_it(
        { name: dependency.name, minVersion, minVersion3: minVersion },
        { locale }
      );
}

function installableDependencies(preview: Pick<ExtensionInstallPreview, "dependencies">) {
  return (preview.dependencies ?? []).filter(
    dependency => dependency.state === "missing" || dependency.state === "disabled"
  );
}

/** Collects unverified dependency consent in dependency order. */
export function extensionDependencyGates(
  preview: Pick<ExtensionInstallPreview, "dependencies">
): ExtensionDependencyGate[] {
  const gates: ExtensionDependencyGate[] = [];
  for (const dependency of installableDependencies(preview)) {
    if (dependency.consent_required) {
      gates.push({ name: dependency.name, requiredBy: dependency.required_by });
    }
  }
  return gates;
}

/**
 * The joint-install fields for a preview with dependencies to install or turn on: the opt-in plus
 * the per-dependency consent the gates above confirmed, pinned to the previewed digests.
 */
export function extensionDependencyInstallFields(
  preview: Pick<ExtensionInstallPreview, "dependencies">
): Pick<ExtensionInstallRequest, "with_dependencies" | "dependencies"> {
  const installable = installableDependencies(preview);
  if (installable.length === 0) return {};
  const dependencies: NonNullable<ExtensionInstallRequest["dependencies"]> = {};
  for (const dependency of installable) {
    const consent = {
      ...(dependency.digest_sha256 ? { expected_digest: dependency.digest_sha256 } : {}),
      ...(dependency.consent_required ? { allow_unverified: true } : {}),
    };
    if (Object.keys(consent).length > 0) dependencies[dependency.name] = consent;
  }
  return {
    with_dependencies: true,
    ...(Object.keys(dependencies).length > 0 ? { dependencies } : {}),
  };
}
