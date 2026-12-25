import path from "node:path";
import process from "node:process";

import { isLikelyViteDevHTML } from "./artifacts";

interface RuntimeModeAttach {
  kind: "attach";
  baseURL: string;
}

interface RuntimeModeLaunch {
  kind: "launch";
}

export type RuntimeMode = RuntimeModeAttach | RuntimeModeLaunch;

export interface RuntimeConfigInput {
  /** The Chromium that renders the pages of Browser tabs. Without a path, CompozyOS manages it. */
  chromium?: { executablePath?: string; sandbox: boolean };
  extensionsAllowUnverified?: boolean;
  extensionsGitHubBaseURL?: string;
  host: string;
  includeMockAgentProvider?: boolean;
  modelsDevEnabled?: boolean;
  marketplaceCatalogBaseURL?: string;
  newWindowPolicy?: "beside_focus" | "tab";
  port: number;
  socketPath: string;
  toolsExternalDefault?: "disabled" | "ask" | "enabled";
  /** `[terminal].default_shell`; pins specs to a POSIX shell whatever the host account uses. */
  terminalDefaultShell?: string;
  /** `[session.voice].endpoint`; points composer dictation at a fake speech-to-text server. */
  voiceEndpoint?: string;
}

/**
 * The shell browser specs type POSIX commands into. An unset `default_shell`
 * follows the host account's login shell (fish on some machines), so specs pin
 * the runner's own `SHELL`, or `/bin/sh`. Windows keeps its native default.
 */
export function hermeticTerminalShell(
  env: NodeJS.ProcessEnv,
  platform: NodeJS.Platform = process.platform
): string | undefined {
  if (platform === "win32") return undefined;
  const shell = env.SHELL?.trim() ?? "";
  return shell.startsWith("/") ? shell : "/bin/sh";
}

export function resolveRuntimeMode(env: NodeJS.ProcessEnv = process.env): RuntimeMode {
  const rawBaseURL = env.COMPOZY_E2E_BASE_URL?.trim();
  if (rawBaseURL === undefined || rawBaseURL === "") {
    return { kind: "launch" };
  }

  return {
    kind: "attach",
    baseURL: normalizeBaseURL(rawBaseURL),
  };
}

export function normalizeBaseURL(rawValue: string): string {
  const baseURL = new URL(rawValue);
  baseURL.hash = "";
  baseURL.search = "";

  if (baseURL.pathname !== "/" && baseURL.pathname !== "") {
    throw new Error(
      `COMPOZY_E2E_BASE_URL must point at the daemon root, received path ${baseURL.pathname}`
    );
  }

  return baseURL.toString().replace(/\/$/, "");
}

export function renderRuntimeConfig(input: RuntimeConfigInput): string {
  return [
    "[daemon]",
    `socket = ${tomlString(input.socketPath)}`,
    "",
    // E2E runners are often saturated; host-load admission would delay background work.
    "[daemon.load]",
    "admission_threshold = 0",
    "",
    "[http]",
    `host = ${tomlString(input.host)}`,
    `port = ${input.port}`,
    "",
    "[mcp.oauth]",
    `redirect_uri = ${tomlString(`http://127.0.0.1:${input.port}/api/mcp/oauth/callback`)}`,
    "",
    ...(input.chromium === undefined
      ? []
      : [
          "[browser]",
          ...(input.chromium.executablePath === undefined
            ? []
            : [`executable_path = ${tomlString(input.chromium.executablePath)}`]),
          `sandbox = ${input.chromium.sandbox ? "true" : "false"}`,
          "",
        ]),
    ...(input.modelsDevEnabled === undefined
      ? []
      : [
          "[model_catalog.sources.models_dev]",
          `enabled = ${input.modelsDevEnabled ? "true" : "false"}`,
          "",
        ]),
    ...(input.extensionsAllowUnverified === undefined
      ? []
      : [
          "[extensions.trust]",
          `allow_unverified = ${input.extensionsAllowUnverified ? "true" : "false"}`,
          "",
        ]),
    ...(input.extensionsGitHubBaseURL === undefined
      ? []
      : [
          "[extensions.sources.github]",
          "enabled = true",
          `base_url = ${tomlString(input.extensionsGitHubBaseURL)}`,
          "",
        ]),
    ...(input.marketplaceCatalogBaseURL === undefined
      ? []
      : [
          "[marketplace.catalog]",
          `base_url = ${tomlString(input.marketplaceCatalogBaseURL)}`,
          'ttl = "1h"',
          'timeout = "5s"',
          "",
        ]),
    ...(input.newWindowPolicy === undefined
      ? []
      : ["[window_manager]", `new_window_policy = ${tomlString(input.newWindowPolicy)}`, ""]),
    ...(input.terminalDefaultShell === undefined
      ? []
      : ["[terminal]", `default_shell = ${tomlString(input.terminalDefaultShell)}`, ""]),
    ...(input.voiceEndpoint === undefined
      ? []
      : ["[session.voice]", `endpoint = ${tomlString(input.voiceEndpoint)}`, ""]),
    ...(input.toolsExternalDefault === undefined
      ? []
      : ["[tools.policy]", `external_default = ${tomlString(input.toolsExternalDefault)}`, ""]),
    ...(input.includeMockAgentProvider === true
      ? [
          "[providers.acpmock]",
          'command = "acpmock-driver"',
          'display_name = "ACP Mock"',
          'harness = "acp"',
          'auth_mode = "none"',
          'none_security = "local_transport"',
          // Apply reasoning via the ACP config option the mock advertises, and expose
          // ONE curated catalog model that carries selectable efforts (matching the
          // fixture's `reasoning_effort` values). `qa-browser-model` stays uncurated so
          // the custom-id flows keep testing an unknown model. The reasoning table is
          // `[providers.<id>.models.reasoning]` (schema ProviderConfig.Models.Reasoning) —
          // NOT `[providers.<id>.reasoning]`, which is an unknown table that fails boot.
          "[providers.acpmock.models.reasoning]",
          'apply = "acp_option"',
          "[[providers.acpmock.models.curated]]",
          'id = "qa-browser-model-alt"',
          'display_name = "QA Browser Model Alt"',
          "supports_tools = true",
          "supports_reasoning = true",
          'reasoning_efforts = ["low", "medium", "high"]',
          'default_reasoning_effort = "medium"',
          "",
        ]
      : []),
  ].join("\n");
}

export function requiresHTTPAPIReadinessProbe(host: string | undefined): boolean {
  const normalized = host?.trim().replace(/^\[/, "").replace(/\]$/, "").toLowerCase() ?? "";
  if (normalized === "" || normalized === "localhost" || normalized === "::1") {
    return true;
  }
  return /^127(?:\.|$)/.test(normalized);
}

export function runtimeURL(baseURL: string, pathname = "/"): string {
  const url = new URL(ensureLeadingSlash(pathname), `${baseURL.replace(/\/$/, "")}/`);
  return url.toString();
}

export function buildResolveWorkspaceRequest(path: string): { path: string } {
  return { path };
}

export function assertDaemonServedHTML(html: string, baseURL: string): void {
  if (isLikelyViteDevHTML(html)) {
    throw new Error(`expected daemon-served embedded assets at ${baseURL}, received Vite dev HTML`);
  }
}

function ensureLeadingSlash(value: string): string {
  return value.startsWith("/") ? value : `/${value}`;
}

export function prependPath(prefix: string, currentPath: string | undefined): string {
  if (currentPath === undefined || currentPath.trim() === "") {
    return prefix;
  }
  return `${prefix}${process.platform === "win32" ? ";" : ":"}${currentPath}`;
}

export function buildLaunchRuntimeEnv(repoRoot: string, env: NodeJS.ProcessEnv): NodeJS.ProcessEnv {
  return {
    ...env,
    COMPOZY_WEB_DIST_DIR: path.join(repoRoot, "web", "dist"),
  };
}

/** Serving HTTP precedes discovery publication and completed boot. */
export function isLaunchRuntimeReady(info: unknown, pid: number | undefined): boolean {
  if (info === null || typeof info !== "object" || pid === undefined) return false;
  return Reflect.get(info, "pid") === pid && Reflect.get(info, "readiness_phase") === "ready";
}

function tomlString(value: string): string {
  return JSON.stringify(value);
}
