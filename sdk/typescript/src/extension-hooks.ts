import type { ExtensionDescribeProcess } from "./extension-contract.js";
import type {
  ExtensionDefinition,
  HookEvent,
  HookPatchByEvent,
  HookPayloadByEvent,
} from "./types.js";

export interface HookOptions {
  profile?: string;
}

export type HookHandler<Event extends HookEvent> = (
  payload: HookPayloadByEvent[Event]
) => HookPatchByEvent[Event] | void | Promise<HookPatchByEvent[Event] | void>;

export class ExtensionHooks {
  private readonly handlers = new Map<string, (input: unknown) => Promise<unknown>>();

  public register<Event extends HookEvent>(
    definition: ExtensionDefinition,
    event: Event,
    options: HookOptions,
    handler: HookHandler<Event>
  ): void {
    if (this.handlers.has(event)) throw new Error(`Duplicate hook for ${event}`);
    const profile = options.profile?.trim();
    const events = definition.supported_hook_events ?? [];
    const existing = events.find(
      item => item.event === event && (item.profile?.trim() || undefined) === profile
    );
    if (existing) existing.handler = true;
    else
      definition.supported_hook_events = [
        ...events,
        { event, handler: true, ...(profile ? { profile } : {}) },
      ];
    this.handlers.set(event, async input => handler(input as HookPayloadByEvent[Event]));
  }

  public async run(io: ExtensionDescribeProcess): Promise<void> {
    const event = io.argv.at(-1) ?? "";
    const handler = this.handlers.get(event);
    if (!handler) throw new Error(`No hook handler for ${event}`);
    const chunks: Buffer[] = [];
    for await (const chunk of io.stdin ?? process.stdin) chunks.push(Buffer.from(chunk));
    const payload: unknown = JSON.parse(Buffer.concat(chunks).toString("utf8"));
    if (!payload || typeof payload !== "object" || Array.isArray(payload)) {
      throw new Error("The hook requires one JSON object.");
    }
    const patch = await handler(payload);
    io.stdout.write(`${JSON.stringify(patch ?? {})}\n`);
    io.setExitCode(0);
  }
}
