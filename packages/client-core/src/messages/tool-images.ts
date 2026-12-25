/**
 * The images of a tool output. A page that the client reads with `tool_images=reference` holds one
 * reference for each different image, and the image blocks stay in the output without their bytes.
 */
import { isRecord } from "../internal/records";
import type { ToolImageRef } from "./event-payloads";

const DIGEST_PATTERN = /^[0-9a-f]{64}$/;

/** The valid references of a `tool_images` value, or `undefined` when there is none. */
export function toolImageRefs(value: unknown): ToolImageRef[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const refs = value.flatMap((candidate): ToolImageRef[] => {
    if (!isRecord(candidate)) return [];
    const { mime, bytes, digest } = candidate;
    return typeof mime === "string" &&
      typeof bytes === "number" &&
      typeof digest === "string" &&
      DIGEST_PATTERN.test(digest)
      ? [{ mime, bytes, digest }]
      : [];
  });
  return refs.length > 0 ? refs : undefined;
}

function declaresImage(block: Record<string, unknown>): boolean {
  const { type } = block;
  if (type === "image" || type === "input_image") return true;
  return [type, block.mimeType, block.mime_type, block.media_type].some(
    value => typeof value === "string" && value.toLowerCase().startsWith("image/")
  );
}

/** True when a tool output holds image blocks and no other content. */
export function isToolImagePayload(value: unknown): boolean {
  if (Array.isArray(value)) return value.length > 0 && value.every(isToolImagePayload);
  if (!isRecord(value)) return false;
  if (declaresImage(value)) return true;
  if (typeof value.text === "string" || isRecord(value.structuredContent)) return false;
  return isToolImagePayload(value.content ?? value.resource);
}

/** {@link isToolImagePayload} for a provider that repeats its blocks as JSON text. */
export function isToolImageText(text: string): boolean {
  if (!/^\s*[[{]/.test(text)) return false;
  try {
    return isToolImagePayload(JSON.parse(text));
  } catch {
    return false;
  }
}
