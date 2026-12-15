import {
  SDK_INPUTS_MIN_COMPOZY_VERSION,
  SDK_MIN_COMPOZY_VERSION,
  SDK_NAME,
  type ExtensionDescribeProcess,
} from "./extension-contract.js";
import { validateTranscriptArgs } from "./extension-components.js";
import {
  OPERATOR_ONLY_FLOOR,
  SCOPED_HOOK_FLOOR,
  TRANSCRIPT_COMPONENTS_FLOOR,
} from "./generated/contracts.js";
import { normalizeHostMethodList, normalizeStringList } from "./extension-runtime.js";
import type {
  CmdPaletteConfig,
  DescribePayload,
  DescribeHookEvent,
  DescribeInput,
  DescribeProfile,
  DescribeResourcePath,
  ExtensionDefinition,
  ExtensionCommandGroupSpec,
  ExtensionToolRuntimeDescriptor,
} from "./types.js";
import type { RegisteredTool } from "./extension-contract.js";

interface ExtensionDescribeInput {
  definition: ExtensionDefinition;
  tools: ExtensionToolRuntimeDescriptor[];
  commandGroups: ExtensionCommandGroupSpec[];
  watchSourceKinds: string[];
  heartbeatSourceKinds?: import("./types.js").HeartbeatSourceKind[];
  sdkVersion: string;
}

export function defaultExtensionDescribeProcess(): ExtensionDescribeProcess {
  return {
    argv: process.argv,
    stdout: process.stdout,
    setExitCode: code => {
      process.exitCode = code;
    },
  };
}

export function runExtensionDescribeMode(
  describeProcess: ExtensionDescribeProcess,
  describe: () => DescribePayload
): boolean {
  if (describeProcess.argv.at(-1)?.trim() !== "__describe") {
    return false;
  }
  describeProcess.stdout.write(`${JSON.stringify(describe())}\n`);
  describeProcess.setExitCode(0);
  return true;
}

export function cloneExtensionToolDescriptors(
  tools: Iterable<RegisteredTool>
): ExtensionToolRuntimeDescriptor[] {
  return [...tools].map(tool => ({
    ...tool.descriptor,
    ...(tool.descriptor.input_schema === undefined
      ? {}
      : { input_schema: structuredClone(tool.descriptor.input_schema) }),
    ...(tool.descriptor.output_schema === undefined
      ? {}
      : { output_schema: structuredClone(tool.descriptor.output_schema) }),
    capabilities: [...(tool.descriptor.capabilities ?? [])],
    ...(tool.descriptor.command === undefined
      ? {}
      : { command: structuredClone(tool.descriptor.command) }),
  }));
}

export function cmdPaletteViewIDs(config: CmdPaletteConfig | undefined): string[] {
  return (config?.views ?? []).map(view => view.id.trim()).filter(id => id.length > 0);
}

export function buildExtensionDescribePayload(input: ExtensionDescribeInput): DescribePayload {
  const command = input.definition.subprocess?.command.trim() ?? "";
  if (!command) {
    throw new Error("subprocess command is required");
  }
  const viewIDs = cmdPaletteViewIDs(input.definition.resources?.cmd_palette);
  const inputs = normalizeDescribeInputs(input.definition.inputs);
  const transcript = input.definition.resources?.transcript;
  validateTranscriptArgs(transcript);
  const declaredFloor = input.definition.min_compozy_version?.trim();
  if (declaredFloor && !semanticVersionPattern.test(declaredFloor)) {
    throw new Error("min_compozy_version must be a semantic version");
  }
  const sdkFloor =
    declaredFloor && !versionCoreLess(declaredFloor, SDK_MIN_COMPOZY_VERSION)
      ? declaredFloor
      : SDK_MIN_COMPOZY_VERSION;
  const inputsFloor = describeInputsFloor(sdkFloor, inputs.length > 0);
  const transcriptFloor =
    transcript !== undefined && versionCoreLess(inputsFloor, TRANSCRIPT_COMPONENTS_FLOOR)
      ? TRANSCRIPT_COMPONENTS_FLOOR
      : inputsFloor;
  const toolsFloor =
    input.tools.some(tool => tool.operator_only) &&
    versionCoreLess(transcriptFloor, OPERATOR_ONLY_FLOOR)
      ? OPERATOR_ONLY_FLOOR
      : transcriptFloor;
  const events = normalizeDescribeHookEvents(input.definition.supported_hook_events);
  const floor =
    events.some(event => event.own_session_annotation || event.required) &&
    versionCoreLess(toolsFloor, SCOPED_HOOK_FLOOR)
      ? SCOPED_HOOK_FLOOR
      : toolsFloor;

  return {
    name: input.definition.name.trim(),
    version: input.definition.version.trim(),
    ...(input.definition.description?.trim()
      ? { description: input.definition.description.trim() }
      : {}),
    provides: normalizeStringList(input.definition.capabilities?.provides),
    permissions: normalizeHostMethodList(input.definition.permissions?.requires),
    requires_env: normalizeStringList(input.definition.requires_env),
    ...(inputs.length === 0 ? {} : { inputs }),
    profiles: normalizeDescribeProfiles(input.definition.profiles),
    resources: {
      skills: normalizeDescribeResourcePaths(input.definition.resources?.skills),
      loops: normalizeDescribeResourcePaths(input.definition.resources?.loops),
      agents: normalizeDescribeResourcePaths(input.definition.resources?.agents),
      automation: normalizeDescribeResourcePaths(input.definition.resources?.automation),
      layouts: normalizeDescribeResourcePaths(input.definition.resources?.layouts),
      ...(input.definition.resources?.session_panels === undefined
        ? {}
        : { session_panels: structuredClone(input.definition.resources.session_panels) }),
      ...(transcript === undefined ? {} : { transcript: structuredClone(transcript) }),
      ...(input.definition.resources?.cmd_palette === undefined
        ? {}
        : { cmd_palette: structuredClone(input.definition.resources.cmd_palette) }),
    },
    subprocess: {
      command,
      args: [...(input.definition.subprocess?.args ?? [])],
      env: { ...input.definition.subprocess?.env },
    },
    tools: [...input.tools].sort((left, right) => left.handler.localeCompare(right.handler)),
    command_groups: input.commandGroups.map(group => ({ ...group })),
    hook_events: events,
    watch_source_kinds: input.watchSourceKinds,
    ...(input.heartbeatSourceKinds === undefined
      ? {}
      : { heartbeat_source_kinds: input.heartbeatSourceKinds }),
    ...(viewIDs.length === 0 ? {} : { cmd_palette_views: viewIDs }),
    sdk: {
      name: SDK_NAME,
      version: input.sdkVersion,
      protocol_version: "1",
      min_compozy_version: floor,
    },
  };
}

/**
 * Raises floor to SDK_INPUTS_MIN_COMPOZY_VERSION when inputs are emitted, since released daemons
 * reject them; a higher floor wins, matching the Go SDK.
 */
export function describeInputsFloor(floor: string, hasInputs: boolean): string {
  return hasInputs && versionCoreLess(floor, SDK_INPUTS_MIN_COMPOZY_VERSION)
    ? SDK_INPUTS_MIN_COMPOZY_VERSION
    : floor;
}

const semanticVersionPattern =
  /^[vV]?(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)(?:-[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*)?(?:\+[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*)?$/;

// Orders versions by their numeric cores; under SemVer a prerelease of the same core precedes the
// release, and build metadata never affects the order, as in the Go SDK.
function versionCoreLess(left: string, right: string): boolean {
  const core = (version: string) =>
    (version.replace(/^[vV]/, "").split(/[-+]/, 1)[0] ?? "")
      .split(".")
      .map(part => Number.parseInt(part, 10) || 0);
  const prerelease = (version: string) => (version.split("+", 1)[0] ?? "").includes("-");
  const [a, b] = [core(left), core(right)];
  for (let index = 0; index < 3; index++) {
    if ((a[index] ?? 0) !== (b[index] ?? 0)) {
      return (a[index] ?? 0) < (b[index] ?? 0);
    }
  }
  return prerelease(left) && !prerelease(right);
}

function normalizeDescribeInputs(inputs: DescribeInput[] | undefined): DescribeInput[] {
  return (inputs ?? []).map(input => ({
    id: input.id.trim(),
    prompt: input.prompt.trim(),
    type: input.type,
    required: input.required,
    binding: { type: input.binding.type, name: input.binding.name.trim() },
    ...(input.default === undefined ? {} : { default: structuredClone(input.default) }),
  }));
}

function normalizeDescribeResourcePaths(
  resources: DescribeResourcePath[] | undefined
): DescribeResourcePath[] {
  const unique = new Map<string, DescribeResourcePath>();
  for (const resource of resources ?? []) {
    const normalized = { path: resource.path.trim(), profile: resource.profile?.trim() };
    unique.set(`${normalized.path}\u0000${normalized.profile ?? ""}`, {
      path: normalized.path,
      ...(normalized.profile ? { profile: normalized.profile } : {}),
    });
  }
  return [...unique.values()].sort(
    (left, right) =>
      left.path.localeCompare(right.path) || (left.profile ?? "").localeCompare(right.profile ?? "")
  );
}

function normalizeDescribeHookEvents(events: DescribeHookEvent[] | undefined): DescribeHookEvent[] {
  const unique = new Map<string, DescribeHookEvent>();
  for (const item of events ?? []) {
    const event = item.event.trim() as DescribeHookEvent["event"];
    const profile = item.profile?.trim();
    const key = [
      event,
      profile ?? "",
      Boolean(item.own_session_annotation),
      Boolean(item.required),
    ].join("\u0000");
    unique.set(key, {
      event,
      ...(profile ? { profile } : {}),
      ...(item.own_session_annotation ? { own_session_annotation: true } : {}),
      ...(item.required ? { required: true } : {}),
    });
  }
  return [...unique.values()].sort(
    (left, right) =>
      left.event.localeCompare(right.event) ||
      (left.profile ?? "").localeCompare(right.profile ?? "")
  );
}

function normalizeDescribeProfiles(profiles: DescribeProfile[] | undefined): DescribeProfile[] {
  return [...(profiles ?? [])]
    .map(profile => {
      const defaults = profile.defaults ?? {};
      return {
        name: profile.name.trim(),
        ...(profile.color?.trim() ? { color: profile.color.trim() } : {}),
        ...(profile.icon?.trim() ? { icon: profile.icon.trim() } : {}),
        ...(profile.emoji?.trim() ? { emoji: profile.emoji.trim() } : {}),
        defaults: {
          ...(defaults.agent?.trim() ? { agent: defaults.agent.trim() } : {}),
          ...(defaults.provider?.trim() ? { provider: defaults.provider.trim() } : {}),
        },
        credentials: [...(profile.credentials ?? [])]
          .map(credential => ({
            provider: credential.provider.trim(),
            slot: credential.slot.trim(),
          }))
          .sort(
            (left, right) =>
              left.provider.localeCompare(right.provider) || left.slot.localeCompare(right.slot)
          ),
      };
    })
    .sort((left, right) => left.name.localeCompare(right.name));
}
