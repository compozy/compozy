import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import type { ExtensionInstallPreview } from "@/systems/extensions";
import type { ExtensionInstallRequest } from "../types";

export type ExtensionInstallSource = "local_path" | "github" | "git";

export const EXTENSION_INSTALL_SOURCES = (
  locale = getLocale()
): readonly {
  value: ExtensionInstallSource;
  label: string;
  hint: string;
  refLabel: string;
  refPlaceholder: string;
}[] => [
  {
    value: "local_path",
    label: m.marketplace_local_path({}, { locale }),
    hint: m.marketplace_an_absolute_path_to_a_built_extension_directory({}, { locale }),
    refLabel: m.marketplace_directory_path({}, { locale }),
    refPlaceholder: "/Users/you/src/hello/dist/gen-a1b2c3",
  },
  {
    value: "github",
    label: m.marketplace_github_release({}, { locale }),
    hint: m.marketplace_an_owner_repo_release_add_tag_to_pin({}, { locale }),
    refLabel: m.marketplace_repository({}, { locale }),
    refPlaceholder: "acme/hello",
  },
  {
    value: "git",
    label: m.marketplace_git_url({}, { locale }),
    hint: m.marketplace_a_public_https_repository_url_add_a_branch({}, { locale }),
    refLabel: m.marketplace_repository_url({}, { locale }),
    refPlaceholder: "https://git.example.com/acme/hello.git",
  },
];

export interface ExtensionInstallForm {
  source: ExtensionInstallSource;
  ref: string;
  version: string;
  asset: string;
  allowUnverified: boolean;
}

export type ExtensionInstallFieldError = Partial<Record<"ref" | "version" | "asset", string>>;

export function createExtensionInstallForm(
  source: ExtensionInstallSource = "local_path"
): ExtensionInstallForm {
  return { allowUnverified: false, asset: "", ref: "", source, version: "" };
}

/** Performs the form's early syntax checks; the daemon owns destination and DNS policy. */
export function validateExtensionInstallForm(
  form: ExtensionInstallForm,
  locale = getLocale()
): ExtensionInstallFieldError {
  const ref = form.ref.trim();
  if (ref === "") return { ref: m.marketplace_a_source_reference_is_required({}, { locale }) };
  if (form.source === "local_path") return validateLocalPath(ref, locale);
  if (form.source === "github") return validateGitHubRef(ref, locale);
  return validateGitRef(ref, locale);
}

function validateLocalPath(ref: string, locale = getLocale()): ExtensionInstallFieldError {
  const absolute = ref.startsWith("/") || /^[A-Za-z]:[\\/]/.test(ref);
  if (!absolute) {
    return { ref: m.marketplace_use_an_absolute_path_on_the_compozyos_machine({}, { locale }) };
  }
  return {};
}

function validateGitHubRef(ref: string, locale = getLocale()): ExtensionInstallFieldError {
  const at = ref.lastIndexOf("@");
  if (
    at === 0 ||
    at === ref.length - 1 ||
    (at > 0 && ref.indexOf("@") !== at) ||
    (at > 0 && ref.slice(at + 1).trim() !== ref.slice(at + 1))
  ) {
    return { ref: m.marketplace_use_owner_repo_optionally_pinned_with_tag({}, { locale }) };
  }
  const repository = at > 0 ? ref.slice(0, at) : ref;
  const parts = repository.split("/");
  if (
    parts.length !== 2 ||
    parts.some(part => part.trim() === "" || part.trim() !== part || part.includes("@"))
  ) {
    return { ref: m.marketplace_use_owner_repo_optionally_pinned_with_tag({}, { locale }) };
  }
  return {};
}

function validateGitRef(ref: string, locale = getLocale()): ExtensionInstallFieldError {
  const repository = splitGitDistributionRef(ref);
  let parsed: URL;
  try {
    parsed = new URL(repository);
  } catch {
    return {
      ref: m.marketplace_use_a_public_https_repository_url_such_as({}, { locale }),
    };
  }
  if (parsed.protocol !== "https:") {
    return {
      ref: m.marketplace_use_a_public_https_repository_url_such_as({}, { locale }),
    };
  }
  const authority = gitURLAuthority(repository);
  if (parsed.username !== "" || parsed.password !== "" || authority.includes("@")) {
    return {
      ref: m.marketplace_remove_credentials_from_the_url_credentials_in_git({}, { locale }),
    };
  }
  if (
    parsed.search !== "" ||
    parsed.hash !== "" ||
    repository.includes("?") ||
    repository.includes("#")
  ) {
    return { ref: m.marketplace_remove_the_query_or_fragment_put_the_git({}, { locale }) };
  }
  if (
    parsed.hostname === "" ||
    parsed.hostname.endsWith(".") ||
    /\P{ASCII}/u.test(authority) ||
    parsed.pathname === "/" ||
    parsed.port === "0"
  ) {
    return { ref: m.marketplace_add_a_valid_host_and_repository_path_to({}, { locale }) };
  }
  return {};
}

function gitURLAuthority(value: string): string {
  const start = value.indexOf("://") + 3;
  const end = value.indexOf("/", start);
  return value.slice(start, end < 0 ? undefined : end);
}

function splitGitDistributionRef(value: string): string {
  const index = value.lastIndexOf("@");
  if (index <= 0 || index === value.length - 1) return value;
  const scheme = value.indexOf("://");
  if (scheme >= 0) {
    const hostEnd = value.slice(scheme + 3).indexOf("/");
    if (hostEnd < 0 || index < scheme + 3 + hostEnd) return value;
  }
  return value.slice(0, index).trim();
}

export function buildExtensionInstallRequest(form: ExtensionInstallForm): ExtensionInstallRequest {
  const version = form.version.trim();
  const asset = form.asset.trim();
  return {
    ...(form.allowUnverified ? { allow_unverified: true } : {}),
    ...(asset !== "" && form.source === "github" ? { asset } : {}),
    // A direct install keeps its explicit enable step; only catalog Add enables in the same call.
    enable: false,
    ref: form.ref.trim(),
    // The direct install form has no overwrite control, so it never replaces an installed package.
    replace: false,
    source: form.source,
    ...(version !== "" ? { version } : {}),
  };
}

export type ExtensionInputDefinitions = ExtensionInstallPreview["inputs"];
export type ExtensionInputDraft = Partial<Record<string, string | boolean>>;

export function createExtensionInputDraft(
  definitions: ExtensionInputDefinitions
): ExtensionInputDraft {
  return Object.fromEntries(
    definitions.flatMap(input => {
      if (typeof input.default === "string" || typeof input.default === "boolean") {
        return [[input.id, input.default]];
      }
      return input.type === "boolean" && input.required ? [[input.id, false]] : [];
    })
  );
}

export function prepareExtensionInputs(
  definitions: ExtensionInputDefinitions,
  draft: ExtensionInputDraft,
  locale = getLocale()
) {
  const inputs: NonNullable<ExtensionInstallRequest["inputs"]> = {};
  const errors: Record<string, string> = {};
  for (const input of definitions) {
    const value = draft[input.id];
    const error = extensionInputError(input, value, locale);
    if (error) {
      errors[input.id] = error;
      continue;
    }
    if (value === undefined || value === "") continue;
    inputs[input.id] = {
      value: input.type === "identifier" && typeof value === "string" ? value.trim() : value,
    };
  }
  return { inputs, errors, valid: Object.keys(errors).length === 0 };
}

function extensionInputError(
  input: ExtensionInputDefinitions[number],
  value: string | boolean | undefined,
  locale = getLocale()
): string | undefined {
  const blank = value === undefined || value === "";
  if (blank) return input.required ? m.marketplace_required({}, { locale }) : undefined;
  if (input.type === "boolean")
    return typeof value === "boolean"
      ? undefined
      : m.marketplace_choose_true_or_false({}, { locale });
  if (typeof value !== "string") return m.marketplace_enter_a_text_value({}, { locale });
  if (new TextEncoder().encode(value).length > 8192)
    return m.marketplace_too_long_max_8_kb({}, { locale });
  if (value.includes("\0")) return m.marketplace_null_characters_are_not_allowed({}, { locale });
  if (input.type === "identifier" && !/^[A-Za-z0-9._~-]+$/.test(value.trim())) {
    return m.marketplace_use_letters_numbers_dots_underscores_tildes_or_hyphens({}, { locale });
  }
  if (input.type === "secret" && value.trim() === "") return m.marketplace_required({}, { locale });
  return undefined;
}
