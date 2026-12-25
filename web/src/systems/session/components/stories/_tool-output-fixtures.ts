import { HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import type { UIMessage } from "@/systems/session/types";

import { browserPageImage } from "../../mocks/session-browser-fixtures";

const artifactID = `art_${"d".repeat(64)}`;
const artifactURI = `compozy://tool-artifacts/${artifactID}`;
const retainedResult = JSON.stringify(
  {
    content: [
      {
        type: "text",
        text: "Release verification completed across runtime, Web, and documentation surfaces.",
      },
    ],
    structured: {
      checkpoint: "iteration-043",
      status: "verified",
      evidence: ["make verify", "Storybook capture", "workspace isolation"],
    },
    truncated: false,
  },
  null,
  2
);
export const retainedResultBytes = new TextEncoder().encode(retainedResult);
const retainedPageBytes = 160;
export const retainedResultPreview =
  "Release verification completed across runtime, Web, and documentation surfaces…";

function base64Bytes(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return globalThis.btoa(binary);
}

export const artifactHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
  ({ request }) => {
    const offset = Number(new URL(request.url).searchParams.get("offset") ?? "0");
    const chunk = retainedResultBytes.slice(offset, offset + retainedPageBytes);
    const nextOffset = offset + chunk.byteLength;
    return HttpResponse.json({
      artifact: {
        uri: artifactURI,
        name: "tool-result.json",
        mime_type: "application/vnd.compozy.tool-result+json",
        bytes: retainedResultBytes.byteLength,
        sha256: "d".repeat(64),
      },
      offset,
      bytes: chunk.byteLength,
      total_bytes: retainedResultBytes.byteLength,
      data_base64: base64Bytes(chunk),
      next_offset: nextOffset,
      eof: nextOffset === retainedResultBytes.byteLength,
    });
  }
);

export const unavailableArtifactHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
  () =>
    HttpResponse.json(
      { error: { code: "tool_not_found", message: "tool artifact not found" } },
      { status: 404 }
    )
);

export const truncatedToolMessageFixture: UIMessage = {
  id: "tool_retained_result",
  role: "tool_result",
  content: "",
  toolName: "compozy__session_search",
  toolInput: { query: "release verification evidence" },
  toolResult: {
    preview: retainedResultPreview,
    truncated: true,
    artifacts: [
      {
        uri: artifactURI,
        name: "tool-result.json",
        mime_type: "application/vnd.compozy.tool-result+json",
        bytes: retainedResultBytes.byteLength,
        sha256: "d".repeat(64),
      },
    ],
  },
  timestamp: Date.parse("2026-07-19T04:32:00Z"),
};

const readableImageDigest = "a".repeat(64);

/** One image that a browser can decode, and one file that it cannot. */
export const toolImageHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/images/{digest}",
  ({ params }) =>
    params.digest === readableImageDigest
      ? new Response(browserPageImage())
      : new Response("no image data", { headers: { "Content-Type": "image/heic" } })
);

export const toolImagesFixture: UIMessage = {
  id: "tool_canvas_render",
  role: "tool_result",
  content: "",
  toolName: "mcp__canvas__render",
  toolInput: { frame: "checkout" },
  toolResult: {
    images: [
      { mime: "image/svg+xml", bytes: browserPageImage().size, digest: readableImageDigest },
      { mime: "image/heic", bytes: 2_411_724, digest: "b".repeat(64) },
    ],
  },
  timestamp: Date.parse("2026-12-24T16:07:00Z"),
};
