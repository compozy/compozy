import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

import { locales } from "../src/locales.ts";

const prefix = "daemon_errors_";

/** Go sources without errors of the local API. */
const skipped = [
  // Compozy Cloud and the command line have their own catalogs.
  "internal/cloud/",
  "internal/cli/",
  // These tools prepare a demo and a release.
  "internal/demoseed/",
  "internal/desktoprelease/",
  // The checks of a Loop file name a line and a field, and the editor shows them there.
  "internal/loop/dsl/",
  "internal/loop/gate/",
  "internal/loop/linter_inputs.go",
  "internal/loop/linter_result_views.go",
  "internal/loop/types.go",
  // The tool policy reports these facts to agents.
  "internal/tools/reason.go",
];

/**
 * Codes that no person reads as the text of a failed request. The list can only become shorter:
 * the check rejects a code that has a sentence now or that is no longer in the Go source.
 */
const codesWithoutSentence: readonly string[] = [
  // The skill page has its own text for each availability reason.
  "capability_context_unavailable",
  "environment_context_unavailable",
  "environment_mismatch",
  "missing_capability",
  "missing_tool",
  "platform_mismatch",
  "tool_context_unavailable",
  // The sign-in page of an MCP server has its own text for each result.
  "callback_unavailable",
  "invalid_exchange",
  "provider_error",
  "settings_unavailable",
  "token_missing",
  // Only the MCP process of an agent reads these answers.
  "hosted_mcp_projection_failed",
  "peer_credentials_unavailable",
  "windows_peer_credentials_unsupported",
  // Only an extension reads these answers of the Host API.
  "annotation_conflict",
  "host_api_retired",
  "invocation_not_found",
  "parent_policy_restricted",
  "parent_required",
  // The load error of config.toml has this code.
  "autopause_rule_invalid",
  // A Goal finds damaged stored data. The run keeps the code.
  "creation_agent_mismatch",
  "creation_policy_digest_invalid",
  "creation_policy_digest_mismatch",
  "creation_profile_invalid",
  "creation_profile_ref_invalid",
  "creation_profile_ref_mismatch",
  "creation_workspace_mismatch",
  "origin_session_missing",
  // A Loop run stores the result of a step, and the run page shows it.
  "action_contract_stale",
  "action_dependency_missing",
  "action_materialization_failed",
  "action_result_too_large",
  "action_stalled",
  "action_timeout",
  "allowed_tools_policy_violation",
  "blocking_issues_repeated",
  "canceled_by_strategy",
  "canceled_never_started",
  "circuit_breaker",
  "credential_missing",
  "effect_emit_invalid",
  "effect_kind_invalid",
  "effect_payload_invalid",
  "effect_render_failed",
  "effect_tool_approval_required",
  "effect_tool_failed",
  "effect_tool_input_invalid",
  "effect_tool_missing",
  "invalid_output",
  "model_refusal",
  "no_ready_nodes",
  "payload_declared",
  "predicate_cost_warning",
  "provider_auth_failure",
  "provider_failure",
  "quota_exceeded",
  "target_unavailable",
  "transport_failure",
  "unknown_action_kind",
  "watch_events_ledger_unavailable",
  "watch_poll_failed",
  "coordinator_failed",
  // The composer has its own text for a refused prompt.
  "prompt_attachments_too_large",
  "provider_start_failed",
  // The web app shows the cause of `source_unreachable` with a detail sentence.
  "host_unreachable",
  "ref_not_found",
  "repository_not_found",
  // The move dialog has its own text for each item of the plan and each thing that stops a move.
  "browser_logins",
  "definition_conflict",
  "follow_ups",
  "instance_conflict",
  "static_jobs",
  "webhook_addresses",
  // Only the command line shows a request timeout.
  "daemon_request_timeout",
  // These values name a field, a state or a notice.
  "branch_tip",
  "email_code",
  "ended_early",
  "exit_code",
  "reason_code",
  "retained_changed",
  "retained_matching",
  "turn_failed",
  "window_manager_surface_deprecated",
];

/** A code has two or more lowercase words. A literal that continues after a plus sign is a part. */
const code = String.raw`"([a-z][a-z0-9]*(?:_[a-z0-9]+)+)"(?!\s*\+)`;

/** Functions that receive the code of the error that they create. */
const makers = [
  "NewActionFailure",
  "childSessionRPCError",
  "conflict",
  "domainError",
  "[fF]ailure",
  "moveError",
  "nativeComputerToolError",
  "panelError",
  "refusal",
  "respondSessionFilesError",
  "sendViewerError",
  "sessionPullRequestError",
  "subagentError",
  "subagentErrorResult",
].join("|");

/** Each place where the Go source gives a code to an error. */
const places = [
  // Code: "x", code = "x", Error: "x"
  String.raw`\b[cC]ode\s*:?[:=]\s*${code}`,
  String.raw`\bError:\s*${code}`,
  // code, status := "x", 409 and status, code := 409, "x"
  String.raw`\bcode(?:, \w+)+\s*:?=\s*${code}`,
  String.raw`\bstatus, (?:\w+\.)?[cC]ode(?:, \w+)*\s*:?=\s*[^,\n]+,\s*${code}`,
  String.raw`\bhttp\.Status\w+,\s*${code}`,
  // const CodeX = "x" and X ReasonCode = "x"
  String.raw`^\s*(?:const\s+)?(?:\w*Code\w*(?:\s+[\w.]+)?|\w+\s+[\w.]*Code\w*)\s*=\s*${code}`,
  // errors.New("x") and a table row {ErrX, "x"}
  String.raw`\berrors\.New\(\s*${code}\s*,?\s*\)`,
  String.raw`\{\s*(?:\w+\.)?[eE]rr\w*,[^\n]*?${code}`,
  String.raw`\b(?:${makers})\(\s*(?:[\w.]+,\s*)?${code}`,
].map(source => new RegExp(source, "gm"));

const codeFunction = /^func (?:\([^)]*\) )?\w*(?:Code|ErrorFields)\w*\(.*?\n\}/gms;
const returnedCode = new RegExp(String.raw`^\s*return (?:[^"\n]*, )?${code}`, "gm");

function goSources(root: string): string[] {
  return readdirSync(join(root, "internal"), { encoding: "utf8", recursive: true })
    .map(path => "internal/" + path)
    .filter(
      path =>
        path.endsWith(".go") &&
        !path.endsWith("_test.go") &&
        !/\/(?:node_modules|sqlcgen|testdata|testutil)\//.test(path) &&
        !skipped.some(item => path.startsWith(item))
    )
    .sort();
}

/** The error codes of the Go source, each with the first file and line that has it. */
export function readDaemonCodes(root: string): Map<string, string> {
  const codes = new Map<string, string>();
  for (const path of goSources(root)) {
    // Keep the empty lines, so each position keeps its line number.
    const source = readFileSync(join(root, path), "utf8").replace(/^[ \t]*\/\/.*$/gm, "");
    const add = (match: RegExpMatchArray, start = 0) => {
      const value = match[1]!;
      if (codes.has(value)) return;
      const position = start + match.index! + match[0].lastIndexOf(value);
      codes.set(value, `${path}:${source.slice(0, position).split("\n").length}`);
    };
    for (const place of places) for (const match of source.matchAll(place)) add(match);
    for (const body of source.matchAll(codeFunction)) {
      for (const match of body[0].matchAll(returnedCode)) add(match, body.index);
    }
  }
  return codes;
}

/** Rejects an error code of the daemon that has no sentence in one of the languages. */
export function validateDaemonCodes(
  root: string,
  withoutSentence: readonly string[] = codesWithoutSentence
): number {
  const codes = readDaemonCodes(root);
  if (!codes.size) throw new Error(`Found no error code of the daemon in ${root}.`);
  const catalogs = locales.map(locale => {
    const path = `packages/i18n/messages/daemon_errors/${locale}.json`;
    const messages: object = JSON.parse(readFileSync(join(root, path), "utf8"));
    return { path, has: (value: string) => Object.hasOwn(messages, prefix + value) };
  });
  const exempt = new Set(withoutSentence);
  const problems: string[] = [];
  for (const [value, place] of codes) {
    if (exempt.has(value)) continue;
    const missing = catalogs.filter(catalog => !catalog.has(value)).map(({ path }) => path);
    if (missing.length) {
      problems.push(`${value} (${place}): add ${prefix}${value} to ${missing.join(" and ")}.`);
    }
  }
  for (const value of withoutSentence) {
    if (codes.has(value) && !catalogs.some(catalog => catalog.has(value))) continue;
    const reason = codes.has(value) ? "it has a sentence" : "the Go source does not have it";
    problems.push(`${value}: remove it from codesWithoutSentence, because ${reason}.`);
  }
  if (problems.length) {
    throw new Error(
      "Each error code of the daemon needs one complete sentence in every language.\n" +
        "Use codesWithoutSentence in packages/i18n/scripts/daemon-codes.ts only for a code that " +
        `no person reads.\n${problems.join("\n")}`
    );
  }
  return codes.size;
}

if (import.meta.url === pathToFileURL(process.argv[1]!).href) {
  const root = fileURLToPath(new URL("../../../", import.meta.url));
  console.log(`Validated ${validateDaemonCodes(root)} error codes of the daemon.`);
}
