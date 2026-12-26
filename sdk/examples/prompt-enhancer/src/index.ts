import { writeFile, mkdir, open } from "node:fs/promises";
import path from "node:path";
import { pathToFileURL } from "node:url";

import {
  Extension,
  isRPCError,
  type ExtensionOptions,
  type PromptPatch,
  type ShutdownRequest,
} from "@compozy/extension-sdk";

const handshakePath = process.env.COMPOZY_PROMPT_ENHANCER_HANDSHAKE_PATH?.trim() ?? "";
const hostCallPath = process.env.COMPOZY_PROMPT_ENHANCER_HOST_CALL_PATH?.trim() ?? "";
const capabilityPath = process.env.COMPOZY_PROMPT_ENHANCER_CAPABILITY_PATH?.trim() ?? "";
const shutdownPath = process.env.COMPOZY_PROMPT_ENHANCER_SHUTDOWN_PATH?.trim() ?? "";

function workspacePrefix(workspace?: string, workspaceID?: string): string {
  return workspace?.trim() || workspaceID?.trim() || "unknown";
}

function applyPromptEnhancement(
  prompt: string,
  workspace?: string,
  workspaceID?: string
): PromptPatch {
  return {
    prompt: `[Workspace: ${workspacePrefix(workspace, workspaceID)}]\n\n${prompt}`,
  };
}

async function ensureParentDir(target: string): Promise<void> {
  if (!target) {
    return;
  }
  await mkdir(path.dirname(target), { recursive: true });
}

async function writeJSON(target: string, value: unknown): Promise<void> {
  if (!target) {
    return;
  }
  await ensureParentDir(target);
  await writeFile(target, `${JSON.stringify(value, null, 2)}\n`, "utf8");
}

async function appendLine(target: string, line: string): Promise<void> {
  if (!target) {
    return;
  }
  await ensureParentDir(target);
  const handle = await open(target, "a");
  try {
    await handle.appendFile(`${line.trim()}\n`, "utf8");
  } finally {
    await handle.close();
  }
}

export function createExtension(options: ExtensionOptions = {}): Extension {
  const extension = new Extension(
    {
      name: "prompt-enhancer",
      version: "0.1.0",
      capabilities: { provides: [] },
      permissions: { requires: ["sessions/list"] },
      description: "Adds workspace context to the assembled prompt",
      subprocess: {
        command: "node",
        args: ["index.js"],
        env: {
          COMPOZY_PROMPT_ENHANCER_HANDSHAKE_PATH: "{{env:COMPOZY_PROMPT_ENHANCER_HANDSHAKE_PATH}}",
          COMPOZY_PROMPT_ENHANCER_HOST_CALL_PATH: "{{env:COMPOZY_PROMPT_ENHANCER_HOST_CALL_PATH}}",
          COMPOZY_PROMPT_ENHANCER_CAPABILITY_PATH:
            "{{env:COMPOZY_PROMPT_ENHANCER_CAPABILITY_PATH}}",
          COMPOZY_PROMPT_ENHANCER_SHUTDOWN_PATH: "{{env:COMPOZY_PROMPT_ENHANCER_SHUTDOWN_PATH}}",
        },
      },
    },
    options
  );

  extension.hook("prompt.post_assemble", {}, payload =>
    applyPromptEnhancement(payload.prompt ?? "", payload.workspace, payload.workspace_id)
  );

  extension.handle("shutdown", async (_ctx, params: ShutdownRequest) => {
    await appendLine(shutdownPath, `reason=${params.reason ?? "unknown"}`);
    return { acknowledged: true };
  });

  extension.onReady(async (host, session) => {
    await writeJSON(handshakePath, {
      request: session.initializeRequest,
      response: session.initializeResponse,
      pid: process.pid,
    });

    try {
      const sessions = await host.sessions.list({});
      await writeJSON(hostCallPath, {
        session_count: sessions.length,
        sessions,
        pid: process.pid,
      });
    } catch (error) {
      await writeJSON(hostCallPath, {
        error: error instanceof Error ? error.message : String(error),
        pid: process.pid,
      });
    }

    try {
      await host.sessions.create({
        agent: "coder",
        workspace: session.initializeRequest.extension.name,
      });
      await writeJSON(capabilityPath, {
        denied: false,
      });
    } catch (error) {
      await writeJSON(capabilityPath, {
        denied: true,
        code: isRPCError(error) ? error.code : undefined,
        data: isRPCError(error) ? error.data : undefined,
        message: error instanceof Error ? error.message : String(error),
      });
    }
  });

  return extension;
}

const entryPoint = process.argv[1];
if (entryPoint && import.meta.url === pathToFileURL(entryPoint).href) {
  void createExtension()
    .start()
    .catch(error => {
      console.error(error);
      process.exitCode = 1;
    });
}
