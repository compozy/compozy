import {
  toMCPOverrideDraft,
  toMCPOverrideRequest,
  validateMCPOverride,
} from "../mcp-override-model";
import { mcpDefinitionKey } from "../mcp-management-target";
import { describe, expect, it } from "vitest";

import type { SettingsMCPServerEntry } from "../../types";
import {
  applyParsedServer,
  clearPastedServer,
  applySourceLine,
  formatCommandLine,
  parseCommandLine,
  parseMCPServersJSON,
  suggestMCPName,
} from "../mcp-editor-paste";
import {
  emptyDraft,
  type MCPDraft,
  toDraft,
  toRequest,
  validateDraft,
  withoutMCPSecretPreservation,
  withTransport,
} from "../mcp-editor-model";

function stdioEntry(): SettingsMCPServerEntry {
  return {
    name: "github-local",
    transport: "stdio",
    approval: {
      required: false,
      state: "not_required",
      definition_digest: "sha256:manual-github-local",
    },
    callable_in_sessions: true,
    command: "npx",
    args: ["-y", "@modelcontextprotocol/server-github"],
    env_keys: ["LOG_LEVEL"],
    secret_env_keys: ["GITHUB_TOKEN"],
    scope: "workspace",
    source_metadata: {
      available_targets: ["workspace-config"],
      effective_source: {
        kind: "workspace-config",
        scope: "workspace",
        workspace_id: "ws-platform",
      },
    },
  };
}

function remoteEntry(): SettingsMCPServerEntry {
  return {
    name: "linear",
    transport: "http",
    url: "https://mcp.linear.app/mcp",
    approval: {
      required: false,
      state: "not_required",
      definition_digest: "sha256:manual-linear",
    },
    callable_in_sessions: true,
    auth: {
      client_id: "compozy-linear-public",
      client_secret_configured: false,
      issuer_url: "https://auth.linear.app",
      registration: "pre_registered",
      scopes: ["read", "write"],
    },
    scope: "workspace",
    source_metadata: {
      available_targets: ["workspace-config"],
      effective_source: {
        kind: "workspace-config",
        scope: "workspace",
        workspace_id: "ws-platform",
      },
    },
  };
}

describe("emptyDraft", () => {
  it("defaults to stdio and carries an automatic OAuth policy", () => {
    const draft = emptyDraft();
    expect(draft.transport).toBe("stdio");
    expect(draft.oauth.enabled).toBe(false);
    expect(draft.oauth.registration).toBe("auto");
    expect(draft.args).toEqual([]);
  });

  it("honors an explicit transport", () => {
    expect(emptyDraft("http").transport).toBe("http");
  });
});

describe("withTransport", () => {
  it("clears stdio-only fields switching stdio → remote so the form stays completable", () => {
    const stdio: MCPDraft = {
      ...emptyDraft("stdio"),
      name: "srv",
      command: "npx",
      args: ["-y", "server"],
      env: [{ key: "LOG_LEVEL", value: "info" }],
      secretEnv: [
        {
          key: "TOKEN",
          binding: { mode: "typed", existing: false, typedValue: "x", vaultRef: "" },
        },
      ],
    };
    const remote = withTransport(stdio, "http");
    expect(remote.transport).toBe("http");
    expect(remote.command).toBe("");
    expect(remote.args).toEqual([]);
    expect(remote.env).toEqual([]);
    expect(remote.secretEnv).toEqual([]);
    expect(remote.name).toBe("srv");
    // No leaked stdio field deadlocks Save; only the url remains to be filled.
    const validated = validateDraft({ ...remote, url: "https://mcp.example/mcp" });
    expect(validated.valid).toBe(true);
    expect(validated.errors.remoteFields).toBeUndefined();
  });

  it("clears remote-only fields switching remote → stdio", () => {
    const remote: MCPDraft = {
      ...emptyDraft("http"),
      name: "srv",
      url: "https://mcp.example/mcp",
      oauth: {
        ...emptyDraft("http").oauth,
        enabled: true,
        registration: "pre_registered",
        clientId: "compozy",
        issuerUrl: "https://auth.example",
      },
    };
    const stdio = withTransport(remote, "stdio");
    expect(stdio.transport).toBe("stdio");
    expect(stdio.url).toBe("");
    expect(stdio.oauth.enabled).toBe(false);
    expect(stdio.oauth.registration).toBe("auto");
    expect(stdio.oauth.clientId).toBe("");
  });

  it("keeps a remote HTTP draft unchanged when the same transport is selected", () => {
    const http: MCPDraft = {
      ...emptyDraft("http"),
      name: "srv",
      url: "https://mcp.example/mcp",
      oauth: {
        ...emptyDraft("http").oauth,
        enabled: true,
        clientId: "compozy",
        registration: "pre_registered",
        issuerUrl: "https://auth",
      },
    };
    const same = withTransport(http, "http");
    expect(same).toBe(http);
    expect(same.url).toBe("https://mcp.example/mcp");
    expect(same.oauth.enabled).toBe(true);
    expect(same.oauth.clientId).toBe("compozy");
  });
});

describe("toDraft", () => {
  it("reads stdio command/args/env and represents configured secrets without a binding ref", () => {
    const draft = toDraft(stdioEntry());
    expect(draft.transport).toBe("stdio");
    expect(draft.command).toBe("npx");
    expect(draft.args).toEqual(["-y", "@modelcontextprotocol/server-github"]);
    expect(draft.env).toEqual([
      {
        key: "LOG_LEVEL",
        value: "",
        existing: true,
        originalKey: "LOG_LEVEL",
        valueChanged: false,
      },
    ]);
    expect(draft.secretEnv).toHaveLength(1);
    const binding = draft.secretEnv[0].binding;
    expect(binding.mode).toBe("preserve");
    expect(binding.existing).toBe(true);
    expect(binding.vaultRef).toBe("");
    // Plaintext is never reflected.
    expect(binding.typedValue).toBe("");
  });

  it("reads a remote URL and its pre-registered OAuth policy", () => {
    const draft = toDraft(remoteEntry());
    expect(draft.transport).toBe("http");
    expect(draft.url).toBe("https://mcp.linear.app/mcp");
    expect(draft.oauth.enabled).toBe(true);
    expect(draft.oauth.clientId).toBe("compozy-linear-public");
    expect(draft.oauth.registration).toBe("pre_registered");
    expect(draft.oauth.issuerUrl).toBe("https://auth.linear.app");
    expect(draft.oauth.scopes).toBe("read write");
  });
});

describe("toRequest stdio", () => {
  it("keeps existing secret refs on the server and sends typed values via secret_values", () => {
    const draft = toDraft(stdioEntry());
    // Rotate one secret to a typed write-only value.
    draft.secretEnv[0].binding = {
      mode: "typed",
      existing: true,
      typedValue: "ghp_new",
      vaultRef: "",
    };
    const request = toRequest(draft);
    expect(request.server.transport).toBe("stdio");
    expect(request.server.command).toBe("npx");
    expect(request.server.args).toEqual(["-y", "@modelcontextprotocol/server-github"]);
    expect(request.server.env).toBeUndefined();
    expect(request.preserve_env).toEqual(["LOG_LEVEL"]);
    // The rotated secret is not on the server object.
    expect(request.server.secret_env).toBeUndefined();
    expect(request.secret_values).toEqual({ secret_env: { GITHUB_TOKEN: "ghp_new" } });
    // Never emits url/auth for stdio.
    expect(request.server.url).toBeUndefined();
    expect(request.server.auth).toBeUndefined();
  });

  it("preserves an unchanged configured secret without reconstructing its binding", () => {
    const request = toRequest(toDraft(stdioEntry()));
    expect(request.server.secret_env).toBeUndefined();
    expect(request.preserve_secrets).toEqual({ secret_env: ["GITHUB_TOKEN"] });
    expect(request.secret_values).toBeUndefined();
  });

  it("keeps the start folder, the home policy and the time limit of the saved definition", () => {
    const draft = toDraft({
      ...stdioEntry(),
      cwd: "tools",
      home_policy: "operator",
      tool_timeout: "10m",
    });
    expect(toRequest(draft).server).toMatchObject({
      cwd: "tools",
      home_policy: "operator",
      tool_timeout: "10m",
    });

    const remote = toRequest({ ...withTransport(draft, "http"), url: "https://mcp.example/mcp" });
    expect(remote.server.tool_timeout).toBe("10m");
    expect(remote.server.cwd).toBeUndefined();
    expect(remote.server.home_policy).toBeUndefined();
  });

  it("preserves an unchanged plain env value without serializing a redaction marker", () => {
    const request = toRequest(toDraft(stdioEntry()));

    expect(request.server.env).toBeUndefined();
    expect(request.preserve_env).toEqual(["LOG_LEVEL"]);
    expect(JSON.stringify(request)).not.toContain("[redacted]");
  });

  it("requires an explicit value after a plain env rename", () => {
    const draft = toDraft(stdioEntry());
    draft.env[0].key = "RENAMED_LEVEL";

    expect(validateDraft(draft).errors.env?.[0]).toBe(
      "Enter a value after changing this existing key or target"
    );
    expect(toRequest(draft).preserve_env).toBeUndefined();

    draft.env[0].value = "debug";
    draft.env[0].valueChanged = true;
    expect(validateDraft(draft).errors.env).toBeUndefined();
    expect(toRequest(draft).server.env).toEqual({ RENAMED_LEVEL: "debug" });
  });

  it("writes an explicitly selected Vault ref without treating it as a read binding", () => {
    const draft = toDraft(stdioEntry());
    draft.secretEnv[0].binding = {
      mode: "ref",
      existing: true,
      typedValue: "",
      vaultRef: "vault:mcp/ws/ws-platform/shared/github-token",
    };
    const request = toRequest(draft);
    expect(request.server.secret_env).toEqual({
      GITHUB_TOKEN: "vault:mcp/ws/ws-platform/shared/github-token",
    });
    expect(request.preserve_secrets).toBeUndefined();
  });

  it("refuses to preserve a configured secret after its field is renamed", () => {
    const draft = toDraft(stdioEntry());
    draft.secretEnv[0].key = "RENAMED_TOKEN";

    const validation = validateDraft(draft);
    const request = toRequest(draft);

    expect(validation.valid).toBe(false);
    expect(validation.errors.secretEnv?.[0]).toBe("Enter a value or select a Vault reference");
    expect(request.preserve_secrets).toBeUndefined();
  });

  it("removes inherited presence before creating a different-scope override", () => {
    const draft = withoutMCPSecretPreservation(toDraft(stdioEntry()));

    expect(draft.secretEnv[0]).toMatchObject({
      key: "GITHUB_TOKEN",
      originalKey: undefined,
      binding: { mode: "typed", existing: false, typedValue: "", vaultRef: "" },
    });
    expect(draft.env[0]).toMatchObject({
      key: "LOG_LEVEL",
      existing: true,
      originalKey: undefined,
      valueChanged: false,
    });
    expect(validateDraft(draft).errors.env?.[0]).toBe(
      "Enter a value after changing this existing key or target"
    );
    expect(validateDraft(draft).errors.secretEnv?.[0]).toBe(
      "Enter a value or select a Vault reference"
    );
    expect(toRequest(draft).preserve_secrets).toBeUndefined();
    expect(toRequest(draft).preserve_env).toBeUndefined();
  });
});

describe("toRequest remote", () => {
  it("emits URL plus the pre-registered policy and never command/args/env/secret_env", () => {
    const request = toRequest(toDraft(remoteEntry()));
    expect(request.server.transport).toBe("http");
    expect(request.server.url).toBe("https://mcp.linear.app/mcp");
    expect(request.server.command).toBeUndefined();
    expect(request.server.args).toBeUndefined();
    expect(request.server.env).toBeUndefined();
    expect(request.server.secret_env).toBeUndefined();
    expect(request.server.auth?.registration).toBe("pre_registered");
    expect(request.server.auth?.client_id).toBe("compozy-linear-public");
    expect(request.server.auth?.issuer_url).toBe("https://auth.linear.app");
    expect(request.server.auth?.scopes).toEqual(["read", "write"]);
    expect(request.server.auth?.client_secret_ref).toBeUndefined();
    expect(request.preserve_secrets).toBeUndefined();
  });

  it("omits the auth block entirely when oauth is disabled", () => {
    const draft = toDraft(remoteEntry());
    draft.oauth.enabled = false;
    const request = toRequest(draft);
    expect(request.server.auth).toBeUndefined();
    expect(request.secret_values).toBeUndefined();
  });
});

describe("validateDraft", () => {
  function base(): MCPDraft {
    return emptyDraft("stdio");
  }

  it("requires a name", () => {
    const result = validateDraft({ ...base(), name: "  " });
    expect(result.valid).toBe(false);
    expect(result.errors.name).toBe("Name is required");
  });

  it("requires a command for stdio", () => {
    const result = validateDraft({ ...base(), name: "srv", command: "" });
    expect(result.errors.command).toBe("Command is required");
  });

  it("requires a url for remote transports", () => {
    const draft = emptyDraft("http");
    const result = validateDraft({ ...draft, name: "srv", url: "" });
    expect(result.errors.url).toBe("URL is required for http transport");
  });

  it("blocks command and secret_env on a remote draft with the daemon message", () => {
    const draft = emptyDraft("http");
    const withCommand = validateDraft({ ...draft, name: "srv", url: "https://x", command: "npx" });
    expect(withCommand.errors.remoteFields).toBe("Command is only valid for stdio transport");
    const withSecret = validateDraft({
      ...draft,
      name: "srv",
      url: "https://x",
      secretEnv: [
        {
          key: "TOKEN",
          binding: { mode: "typed", existing: false, typedValue: "x", vaultRef: "" },
        },
      ],
    });
    expect(withSecret.errors.remoteFields).toBe("Secret env is only valid for stdio transport");
  });

  it("requires issuer and client ID only for a pre-registered OAuth policy", () => {
    const draft = emptyDraft("http");
    const missingClient = validateDraft({
      ...draft,
      name: "srv",
      url: "https://x",
      oauth: {
        ...draft.oauth,
        enabled: true,
        registration: "pre_registered",
        issuerUrl: "https://auth",
      },
    });
    expect(missingClient.errors.clientId).toBe("Client ID is required for OAuth");

    const missingIssuer = validateDraft({
      ...draft,
      name: "srv",
      url: "https://x",
      oauth: {
        ...draft.oauth,
        enabled: true,
        registration: "pre_registered",
        clientId: "compozy",
      },
    });
    expect(missingIssuer.errors.issuerUrl).toBe("Issuer URL is required");
  });

  it("flags a non-empty stdio secret key whose binding resolves to nothing", () => {
    const result = validateDraft({
      ...base(),
      name: "srv",
      command: "npx",
      secretEnv: [
        {
          key: "TOKEN",
          binding: { mode: "typed", existing: false, typedValue: "", vaultRef: "" },
        },
      ],
    });
    expect(result.valid).toBe(false);
    expect(result.errors.secretEnv?.[0]).toBe("Enter a value or select a Vault reference");
  });

  it("accepts a stdio secret row completed by a typed value, a Vault ref, or preservation", () => {
    const typed = validateDraft({
      ...base(),
      name: "srv",
      command: "npx",
      secretEnv: [
        {
          key: "TOKEN",
          binding: { mode: "typed", existing: false, typedValue: "ghp_x", vaultRef: "" },
        },
      ],
    });
    expect(typed.valid).toBe(true);
    expect(typed.errors.secretEnv).toBeUndefined();

    const ref = validateDraft({
      ...base(),
      name: "srv",
      command: "npx",
      secretEnv: [
        {
          key: "TOKEN",
          binding: {
            mode: "ref",
            existing: false,
            typedValue: "",
            vaultRef: "vault:mcp/ws/x/env/t",
          },
        },
      ],
    });
    expect(ref.valid).toBe(true);

    const preserved = validateDraft({
      ...base(),
      name: "srv",
      command: "npx",
      secretEnv: [
        {
          key: "TOKEN",
          binding: {
            mode: "preserve",
            existing: true,
            typedValue: "",
            vaultRef: "",
          },
        },
      ],
    });
    expect(preserved.valid).toBe(true);
  });

  it("ignores a pristine blank-key secret row", () => {
    const result = validateDraft({
      ...base(),
      name: "srv",
      command: "npx",
      secretEnv: [
        {
          key: "  ",
          binding: { mode: "typed", existing: false, typedValue: "", vaultRef: "" },
        },
      ],
    });
    expect(result.valid).toBe(true);
    expect(result.errors.secretEnv).toBeUndefined();
  });

  it("accepts a valid stdio draft and a valid auto-discovered remote OAuth draft", () => {
    expect(validateDraft({ ...base(), name: "srv", command: "npx" }).valid).toBe(true);
    const remote = emptyDraft("http");
    expect(
      validateDraft({
        ...remote,
        name: "srv",
        url: "https://mcp.linear.app/mcp",
        oauth: {
          ...remote.oauth,
          enabled: true,
          registration: "auto",
        },
      }).valid
    ).toBe(true);
  });
});

// Invariant: extension overrides contain only editable values, with no manifest or credential fields.
// Owner: Settings editor serialization; canonical suite: mcp-editor-model.test.ts.
describe("extension MCP overrides", () => {
  it("Should initialize only explicit overrides and preserve empty values", () => {
    const entry = {
      ...remoteEntry(),
      owner: "extension:linear",
      override: {
        headers: { "X-Team": "  exact  ", "X-Empty": "" },
        url: "https://override.example/mcp",
      },
    };
    const draft = toMCPOverrideDraft(entry);
    expect(draft.env).toEqual([]);
    expect(toMCPOverrideRequest(entry.name, draft)).toEqual({
      server: {
        name: "linear",
        env: {},
        headers: { "X-Team": "  exact  ", "X-Empty": "" },
        url: "https://override.example/mcp",
      },
    });
    expect(toMCPOverrideDraft(remoteEntry())).toEqual({ env: [], headers: [], url: "" });
  });
  it("Should reject duplicate headers, multiline values and transport-incompatible overrides", () => {
    expect(
      validateMCPOverride(
        {
          env: [],
          headers: [
            { key: "X-Team", value: "a" },
            { key: "x-team", value: "b" },
            { key: "X-Line", value: "a\r\nb" },
          ],
          url: "",
        },
        "http"
      ).errors.headers
    ).toEqual({ 1: "Duplicate name", 2: "Invalid value" });
    expect(
      validateMCPOverride({ env: [{ key: "REGION", value: "us" }], headers: [], url: "" }, "http")
        .valid
    ).toBe(false);
    expect(validateMCPOverride({ env: [], headers: [], url: "" }, "http").valid).toBe(true);
    expect(
      validateMCPOverride({ env: [], headers: [], url: "https://user:secret@example.test" }, "http")
        .valid
    ).toBe(false);
  });
  it("Should distinguish equal names across owner and scope", () => {
    const manual = remoteEntry();
    const extension = { ...manual, owner: "extension:kit" };
    const sibling = { ...extension, owner: "extension:other" };
    const scoped: SettingsMCPServerEntry = {
      ...extension,
      scope: "workspace",
      workspace_id: "ws-b",
      source_metadata: {
        available_targets: [],
        effective_source: { kind: "extension", scope: "workspace", workspace_id: "ws-b" },
      },
    };
    expect(new Set([manual, extension, sibling, scoped].map(mcpDefinitionKey)).size).toBe(4);
  });
});

// Invariant: editor saves retain opaque headers only for the same remote and write target.
describe("header preservation", () => {
  it("keeps headers opaque and refuses to forward them to a changed endpoint", () => {
    const draft = toDraft({ ...remoteEntry(), auth: null, headers_configured: true });
    expect(toRequest(draft).preserve_headers).toBe(true);
    expect(toRequest(draft).server.headers).toBeUndefined();
    expect(validateDraft(draft).valid).toBe(true);
    expect(validateDraft({ ...draft, url: "https://other.test/mcp" }).valid).toBe(false);
    expect(toRequest(withTransport(draft, "stdio")).preserve_headers).toBeUndefined();
    expect(toRequest(withoutMCPSecretPreservation(draft)).preserve_headers).toBeUndefined();
  });
});

it("preserves operator read-only overrides when editing an MCP server", () => {
  for (const entry of [stdioEntry(), remoteEntry()]) {
    entry.read_only_tools = ["list_issues"];
    const draft = toDraft(entry);
    draft.name = "renamed";
    const request = toRequest(draft);
    expect(request.server.read_only_tools).toEqual(["list_issues"]);
    expect(request.server.read_only_tools).not.toBe(entry.read_only_tools);
  }
});

// Invariant: what people paste (a URL, a command line, or a README's mcpServers JSON) becomes the
// same transport-aware draft the editor saves, and nothing from the other transport leaks in.
describe("pasted MCP sources", () => {
  it("Should read a URL as a remote server and anything else as a command line", () => {
    const remote = applySourceLine(emptyDraft("stdio"), "https://mcp.linear.app/mcp", null);
    expect(remote).toMatchObject({ transport: "http", url: "https://mcp.linear.app/mcp" });
    expect(remote.command).toBe("");

    const local = applySourceLine(remote, "npx -y @modelcontextprotocol/server-github", null);
    expect(local).toMatchObject({
      transport: "stdio",
      command: "npx",
      args: ["-y", "@modelcontextprotocol/server-github"],
      url: "",
    });
  });

  it("Should keep the picked transport even when the line looks like the other one", () => {
    const draft = applySourceLine(emptyDraft("stdio"), "https://example.test/run", "stdio");
    expect(draft).toMatchObject({ transport: "stdio", command: "https://example.test/run" });
  });

  it("Should round-trip quoted command lines", () => {
    const line = `node "/Users/me/My Servers/index.js" --label 'a "b"' plain`;
    const parsed = parseCommandLine(line);
    expect(parsed).toEqual({
      command: "node",
      args: ["/Users/me/My Servers/index.js", "--label", 'a "b"', "plain"],
    });
    expect(parseCommandLine(formatCommandLine(parsed.command, parsed.args))).toEqual(parsed);
    expect(parseCommandLine(formatCommandLine("run", ["", "it's"]))).toEqual({
      command: "run",
      args: ["", "it's"],
    });
    // The saved program receives the parsed arguments unchanged, empty and padded ones included.
    const pasted = applySourceLine(
      { ...emptyDraft("stdio"), name: "run" },
      `run --prefix "" --label " padded "`,
      null
    );
    expect(toRequest(pasted).server.args).toEqual(["--prefix", "", "--label", " padded "]);
  });

  it("Should suggest the name agents see from the host or the package", () => {
    expect(
      suggestMCPName({
        transport: "http",
        url: "https://mcp.linear.app/mcp",
        command: "",
        args: [],
      })
    ).toBe("linear");
    expect(
      suggestMCPName({
        transport: "stdio",
        url: "",
        command: "npx",
        args: ["-y", "@modelcontextprotocol/server-github"],
      })
    ).toBe("github");
    expect(suggestMCPName({ transport: "http", url: "not a url", command: "", args: [] })).toBe("");
  });

  it("Should read every server from the mcpServers JSON people copy from docs", () => {
    const result = parseMCPServersJSON(
      JSON.stringify({
        mcpServers: {
          github: {
            command: "npx",
            args: ["-y", "@modelcontextprotocol/server-github"],
            env: { GITHUB_TOKEN: "", GITHUB_HOST: "github.com" },
          },
          linear: { type: "http", url: "https://mcp.linear.app/mcp", headers: { "X-Team": "a" } },
        },
      })
    );
    expect(result).toEqual({
      ok: true,
      servers: [
        {
          name: "github",
          transport: "stdio",
          command: "npx",
          args: ["-y", "@modelcontextprotocol/server-github"],
          env: { GITHUB_TOKEN: "", GITHUB_HOST: "github.com" },
          url: "",
          ignored: [],
        },
        {
          name: "linear",
          transport: "http",
          command: "",
          args: [],
          env: {},
          url: "https://mcp.linear.app/mcp",
          ignored: ["headers"],
        },
      ],
    });
  });

  it("Should accept the VS Code servers map, a bare map, and a lone server", () => {
    const vscode = parseMCPServersJSON('{"servers":{"docs":{"url":"https://docs.test/mcp"}}}');
    expect(vscode.ok && vscode.servers.map(server => server.name)).toEqual(["docs"]);
    const bare = parseMCPServersJSON('{"fs":{"command":"npx","args":["mcp-fs","/tmp"]}}');
    expect(bare.ok && bare.servers[0]).toMatchObject({
      name: "fs",
      command: "npx",
      args: ["mcp-fs", "/tmp"],
    });
    const lone = parseMCPServersJSON('{"command":"uvx","args":["mcp-server-time"]}');
    expect(lone.ok && lone.servers[0]).toMatchObject({ name: "", command: "uvx" });
  });

  it("Should keep the JSON command literal, even a path with spaces", () => {
    const result = parseMCPServersJSON(
      '{"mcpServers":{"tools":{"command":"/Applications/My Tools/mcp server","args":["--stdio"]}}}'
    );
    expect(result.ok && result.servers[0]).toMatchObject({
      command: "/Applications/My Tools/mcp server",
      args: ["--stdio"],
    });
  });

  it("Should read JSONC with comments and trailing commas, leaving strings as typed", () => {
    const result = parseMCPServersJSON(`{
      // from the README
      "mcpServers": {
        /* remote */
        "docs": { "url": "https://docs.test/mcp//v1", },
        "fs": { "command": "npx", "args": ["a, }", "/*b*/",], },
      },
    }`);
    expect(result.ok && result.servers).toMatchObject([
      { name: "docs", url: "https://docs.test/mcp//v1" },
      { name: "fs", command: "npx", args: ["a, }", "/*b*/"] },
    ]);
  });

  it("Should reject text that isn't JSON or holds no server", () => {
    expect(parseMCPServersJSON("{ mcpServers")).toEqual({ ok: false, reason: "invalid-json" });
    expect(parseMCPServersJSON('{"mcpServers":{}}')).toEqual({ ok: false, reason: "no-servers" });
    expect(parseMCPServersJSON("[1]")).toEqual({ ok: false, reason: "no-servers" });
  });

  it("Should fill a draft with secret-looking env as write-only keys and the rest as settings", () => {
    const result = parseMCPServersJSON(
      JSON.stringify({
        mcpServers: {
          github: {
            command: "npx",
            args: ["-y", "pkg"],
            env: { GITHUB_TOKEN: "<YOUR_TOKEN>", API_KEY: "real-key", REGION: "eu" },
          },
        },
      })
    );
    if (!result.ok) throw new Error("expected a server");
    const draft = applyParsedServer(
      { ...emptyDraft("http"), url: "https://old.test" },
      result.servers[0]!,
      false
    );
    expect(draft).toMatchObject({
      name: "github",
      transport: "stdio",
      url: "",
      args: ["-y", "pkg"],
    });
    expect(draft.env).toEqual([{ key: "REGION", value: "eu" }]);
    expect(draft.secretEnv.map(entry => [entry.key, entry.binding.typedValue])).toEqual([
      ["GITHUB_TOKEN", ""],
      ["API_KEY", "real-key"],
    ]);
    const request = toRequest(draft);
    expect(request.secret_values).toEqual({ secret_env: { API_KEY: "real-key" } });
    expect(validateDraft(draft).errors.secretEnv).toEqual({
      0: "Enter a value or select a Vault reference",
    });
  });

  it("Should treat only AUTH-named keys as auth secrets and never require a blank setting", () => {
    const result = parseMCPServersJSON(
      JSON.stringify({
        mcpServers: {
          tool: {
            command: "npx",
            env: {
              AUTH: "a",
              SERVICE_AUTH: "b",
              AUTHORIZATION: "c",
              AUTHOR: "me",
              OAUTH_CALLBACK_PORT: "3000",
              DEBUG: "",
            },
          },
        },
      })
    );
    if (!result.ok) throw new Error("expected a server");
    const draft = applyParsedServer(emptyDraft("stdio"), result.servers[0]!, false);
    expect(draft.secretEnv.map(entry => entry.key)).toEqual([
      "AUTH",
      "SERVICE_AUTH",
      "AUTHORIZATION",
    ]);
    expect(draft.env).toEqual([
      { key: "AUTHOR", value: "me" },
      { key: "OAUTH_CALLBACK_PORT", value: "3000" },
      { key: "DEBUG", value: "" },
    ]);
    expect(validateDraft(draft).errors.secretEnv ?? {}).toEqual({});
  });

  it("Should take a pasted server back out of the draft, keeping a typed name", () => {
    const filled = { ...emptyDraft("stdio"), name: "mine", command: "npx", args: ["x"] };
    expect(clearPastedServer(filled, true)).toMatchObject({ name: "mine", command: "", args: [] });
    expect(clearPastedServer(filled, false).name).toBe("");
  });

  it("Should keep a typed name and drop the other transport's fields", () => {
    const result = parseMCPServersJSON(
      '{"mcpServers":{"linear":{"url":"https://mcp.linear.app/mcp"}}}'
    );
    if (!result.ok) throw new Error("expected a server");
    const draft = applyParsedServer(
      { ...emptyDraft("stdio"), name: "mine", command: "npx", args: ["x"] },
      result.servers[0]!,
      true
    );
    expect(draft).toMatchObject({
      name: "mine",
      transport: "http",
      url: "https://mcp.linear.app/mcp",
    });
    expect(toRequest(draft).server).not.toHaveProperty("command");
  });
});
