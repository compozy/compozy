import { InvalidParamsError } from "./errors.js";
import { registerProvideSurface } from "./extension-provide-surface.js";
import type { Extension } from "./extension.js";
import type { ComponentContext, TranscriptConfig } from "./generated/contracts.js";
import { isRequestRecord, requestRecord, requiredString } from "./protocol-params.js";
import { block } from "./transcript/index.js";
import type { TranscriptBlock, TranscriptNode } from "./transcript/types.js";

export const COMPONENT_RENDER_METHOD = "component/render";
export const TRANSCRIPT_COMPONENT_PROVIDER = "transcript.component_provider";

export type ComponentHandler<Props> = (
  props: Props,
  context: ComponentContext
) => TranscriptNode | TranscriptBlock | Promise<TranscriptNode | TranscriptBlock>;

export class ExtensionComponents {
  private readonly handlers = new Map<string, ComponentHandler<unknown>>();

  register<Props>(extension: Extension, id: string, handler: ComponentHandler<Props>): void {
    if (!/^[a-z][a-z0-9_]{0,63}$/.test(id)) {
      throw new Error("component id must be a lowercase identifier, ≤ 64 chars");
    }
    if (this.handlers.has(id)) {
      throw new Error(`component already registered: ${id}`);
    }
    if (this.handlers.size === 0) {
      extension[registerProvideSurface](TRANSCRIPT_COMPONENT_PROVIDER, [
        {
          method: COMPONENT_RENDER_METHOD,
          handler: (_context, params) => this.render(params),
        },
      ]);
    }
    this.handlers.set(id, handler as ComponentHandler<unknown>);
  }

  async render(params: unknown): Promise<{ block: TranscriptBlock }> {
    const request = requestRecord(COMPONENT_RENDER_METHOD, params);
    const id = requiredString(COMPONENT_RENDER_METHOD, request, "component");
    const handler = this.handlers.get(id);
    if (!handler) throw new InvalidParamsError(`unknown transcript component "${id}"`);
    const context = request.context;
    if (
      !isRequestRecord(request.props) ||
      !isRequestRecord(context) ||
      typeof context.workspace !== "string" ||
      (context.origin !== "tool" && context.origin !== "agent" && context.origin !== "preview") ||
      (context.session_id !== undefined && typeof context.session_id !== "string") ||
      (context.tool_call_id !== undefined && typeof context.tool_call_id !== "string")
    ) {
      throw new InvalidParamsError(
        `${COMPONENT_RENDER_METHOD} requires object props and component context`
      );
    }
    const rendered = await handler(request.props, {
      workspace: context.workspace,
      origin: context.origin,
      ...(context.session_id === undefined ? {} : { session_id: context.session_id }),
      ...(context.tool_call_id === undefined ? {} : { tool_call_id: context.tool_call_id }),
    });
    return { block: "block" in rendered ? rendered : block(rendered) };
  }
}

export function validateTranscriptArgs(transcript: TranscriptConfig | undefined): void {
  for (const [index, component] of (transcript?.components ?? []).entries()) {
    const path = `resources.transcript.components[${index}].args`;
    const schema = component.props_schema;
    if (!isRequestRecord(schema) || schema.type !== "object") {
      throw new Error(
        `resources.transcript.components[${index}].props_schema: must be a JSON Schema object`
      );
    }
    const args = component.args ?? [];
    if (args.length === 0) continue;
    if (args.length > 12) throw new Error(`${path}: at most 12 arguments`);
    const properties = isRequestRecord(schema.properties) ? schema.properties : {};
    const seen = new Set<string>();
    for (const arg of args) {
      if (!/^[A-Za-z_][A-Za-z0-9_]{0,63}$/.test(arg)) {
        throw new Error(`${path}: "${arg}" is not a valid argument name`);
      }
      if (!Object.hasOwn(properties, arg))
        throw new Error(`${path}: "${arg}" is not a props_schema property`);
      if (seen.has(arg)) throw new Error(`${path}: duplicate argument "${arg}"`);
      seen.add(arg);
    }
    const required = Array.isArray(schema.required) ? schema.required : [];
    for (const prop of required) {
      if (typeof prop === "string" && !seen.has(prop)) {
        throw new Error(`${path}: required property "${prop}" missing`);
      }
    }
  }
}
