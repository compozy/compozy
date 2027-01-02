import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * The check that a schedule does before each run: its kinds, the parameters that the editor
 * changes, and when a check can be saved. An edit keeps each parameter that the editor does not show.
 */

import type { AutomationPrecheck } from "../types";

/** Kinds that the editor creates. A check of an extension is shown, and it stays as it is. */
export const CHECK_KINDS = ["script", "http", "file", "mcp"] as const;
export type AutomationCheckKind = (typeof CHECK_KINDS)[number];
export type AutomationCheckChoice = AutomationCheckKind | "none" | "extension";

export type CheckParams = Readonly<Record<string, unknown>>;

const SCRIPT_NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
const APPROVED_DIGEST = /^sha256:[0-9a-f]{64}$/;
const VAULT_PREFIX = "vault:automation/";
const MAX_PARAMS_BYTES = 4096;

export function isCheckObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function automationCheckChoice(
  precheck: AutomationPrecheck | null | undefined
): AutomationCheckChoice {
  if (!precheck) return "none";
  return CHECK_KINDS.find(kind => kind === precheck.kind) ?? "extension";
}

export function checkParams(precheck: AutomationPrecheck | null | undefined): CheckParams {
  return isCheckObject(precheck?.with) ? precheck.with : {};
}

/** A text parameter, or `""` when the check does not have it. */
export function checkText(precheck: AutomationPrecheck | null | undefined, key: string): string {
  const value = checkParams(precheck)[key];
  return typeof value === "string" ? value : "";
}

const EMPTY_PARAMS: Record<AutomationCheckKind, CheckParams> = {
  script: { script: "", approved_digest: "" },
  http: { url: "" },
  file: { path: "" },
  mcp: { tool_id: "", arguments: {}, read_only: false },
};

export function createCheck(kind: AutomationCheckKind): AutomationPrecheck {
  return { kind, with: { ...EMPTY_PARAMS[kind] } };
}

/** Changes parameters. `undefined` removes one, and the others stay. */
export function patchCheckParams(
  precheck: AutomationPrecheck,
  patch: CheckParams
): AutomationPrecheck {
  const next: Record<string, unknown> = { ...checkParams(precheck) };
  for (const [key, value] of Object.entries(patch)) {
    if (value === undefined) delete next[key];
    else next[key] = value;
  }
  return { ...precheck, with: next };
}

/** True when the check has a secret of the Vault or the confirmation that a tool only reads. */
export function checkHasComputerChoice(precheck: AutomationPrecheck): boolean {
  return checkText(precheck, "vault_ref") !== "" || checkParams(precheck).read_only === true;
}

/** Removes the secret and the confirmation. The address, the tool and its arguments stay. */
export function clearComputerChoice(precheck: AutomationPrecheck): AutomationPrecheck {
  if (!checkHasComputerChoice(precheck)) return precheck;
  return patchCheckParams(precheck, {
    vault_ref: undefined,
    ...("read_only" in checkParams(precheck) ? { read_only: false } : {}),
  });
}

/** A script and a file are read in a project, so the User scope has neither. */
export function checkNeedsProject(choice: AutomationCheckChoice): boolean {
  return choice === "script" || choice === "file";
}

/** The path rules of the daemon: inside the project, with no empty part. */
export function checkPathValid(path: string): boolean {
  if (path === "" || path === "." || path !== path.trim() || /[\\\0]/.test(path)) return false;
  return path.split("/").every(part => part !== "" && part !== "..");
}

export function checkAddressValid(address: string): boolean {
  let url: URL;
  try {
    url = new URL(address);
  } catch {
    return false;
  }
  return (
    url.protocol === "https:" &&
    url.hostname !== "" &&
    url.username === "" &&
    url.password === "" &&
    !address.includes("#")
  );
}

/** The value of the arguments field: an object, or the text itself while it is not one. */
export function parseCheckArguments(text: string): unknown {
  const trimmed = text.trim();
  if (trimmed === "") return {};
  try {
    const value: unknown = JSON.parse(trimmed);
    return isCheckObject(value) ? value : text;
  } catch {
    return text;
  }
}

export function checkArgumentsText(precheck: AutomationPrecheck): string {
  const value = checkParams(precheck).arguments;
  if (typeof value === "string") return value;
  return JSON.stringify(value ?? {}, null, 2);
}

/** Why a check cannot be saved, in the order of its fields. */
export type CheckProblem =
  | "project"
  | "script"
  | "approval"
  | "address"
  | "path"
  | "tool"
  | "arguments"
  | "read-only"
  | "size";

export function checkProblem(
  precheck: AutomationPrecheck | null | undefined,
  hasProject: boolean
): CheckProblem | null {
  if (!precheck) return null;
  const choice = automationCheckChoice(precheck);
  if (checkNeedsProject(choice) && !hasProject) return "project";
  const params = checkParams(precheck);
  const problem = kindProblem(precheck, choice, params);
  if (problem) return problem;
  const bytes = new TextEncoder().encode(JSON.stringify(params)).length;
  return bytes > MAX_PARAMS_BYTES ? "size" : null;
}

function kindProblem(
  precheck: AutomationPrecheck,
  choice: AutomationCheckChoice,
  params: CheckParams
): CheckProblem | null {
  switch (choice) {
    case "script":
      if (!SCRIPT_NAME.test(checkText(precheck, "script"))) return "script";
      return APPROVED_DIGEST.test(checkText(precheck, "approved_digest")) ? null : "approval";
    case "http":
      return checkAddressValid(checkText(precheck, "url")) ? null : "address";
    case "file":
      return checkPathValid(checkText(precheck, "path")) ? null : "path";
    case "mcp":
      if (!checkText(precheck, "tool_id").startsWith("mcp__")) return "tool";
      if (!isCheckObject(params.arguments)) return "arguments";
      return params.read_only === true ? null : "read-only";
    default:
      return null;
  }
}

/** The secrets that a check can use, and the saved one even when the Vault does not list it. */
export function checkSecretRefs(
  secrets: readonly { ref: string }[],
  saved: string
): readonly string[] {
  const refs = new Set<string>();
  for (const { ref } of secrets) {
    if (ref.startsWith(VAULT_PREFIX)) refs.add(ref);
  }
  if (saved !== "") refs.add(saved);
  return [...refs];
}

export function checkSecretLabel(ref: string): string {
  return ref.startsWith(VAULT_PREFIX) ? ref.slice(VAULT_PREFIX.length) : ref;
}

/** True when both values save the same check. The order of the keys does not count. */
export function sameCheck(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((item, index) => sameCheck(item, b[index]));
  }
  if (!isCheckObject(a) || !isCheckObject(b)) return (a ?? null) === (b ?? null);
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]);
  return [...keys].every(key => sameCheck(a[key], b[key]));
}

export function checkChoiceLabel(choice: AutomationCheckChoice, locale = getLocale()): string {
  switch (choice) {
    case "none":
      return m.automation_check_kind_none({}, { locale });
    case "script":
      return m.automation_check_kind_script({}, { locale });
    case "http":
      return m.automation_check_kind_address({}, { locale });
    case "file":
      return m.automation_check_kind_file({}, { locale });
    case "mcp":
      return m.automation_check_kind_mcp({}, { locale });
    case "extension":
      return m.automation_check_kind_extension({}, { locale });
  }
}

/** What the check reads, in one short text. An address hides its query, which can hold a key. */
export function checkSubject(precheck: AutomationPrecheck): string {
  switch (automationCheckChoice(precheck)) {
    case "script":
      return checkText(precheck, "script") || precheck.kind;
    case "file":
      return checkText(precheck, "path") || precheck.kind;
    case "mcp":
      return checkText(precheck, "tool_id") || precheck.kind;
    case "http": {
      const address = checkText(precheck, "url");
      if (!URL.canParse(address)) return precheck.kind;
      const { origin, pathname, search } = new URL(address);
      return `${origin}${pathname === "/" ? "" : pathname}${search === "" ? "" : "?…"}`;
    }
    default:
      return precheck.kind;
  }
}
