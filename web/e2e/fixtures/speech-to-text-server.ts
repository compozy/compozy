import { createServer, type Server } from "node:http";

const DEFAULT_HOST = "127.0.0.1";

export interface SpeechToTextTestServer {
  /** The `/v1/audio/transcriptions` URL to put in `session.voice.endpoint`. */
  endpoint: string;
  /** Transcription requests received so far, with the multipart body size of each. */
  readonly requests: { bytes: number; contentType: string }[];
  close(): Promise<void>;
}

/**
 * Stands in for an operator-run OpenAI-compatible speech-to-text service, so dictation specs
 * exercise the daemon's real forwarding path without a model. Every request answers `text`.
 */
export async function startSpeechToTextServer(text: string): Promise<SpeechToTextTestServer> {
  const requests: SpeechToTextTestServer["requests"] = [];
  const server: Server = createServer((request, response) => {
    if (request.method !== "POST" || request.url !== "/v1/audio/transcriptions") {
      response.writeHead(404).end();
      return;
    }
    let bytes = 0;
    request.on("data", (chunk: Buffer) => {
      bytes += chunk.length;
    });
    request.on("end", () => {
      requests.push({ bytes, contentType: request.headers["content-type"] ?? "" });
      response.writeHead(200, { "content-type": "application/json" });
      response.end(JSON.stringify({ text }));
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, DEFAULT_HOST, () => resolve());
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    server.close();
    throw new Error("failed to resolve speech-to-text test server address");
  }
  return {
    endpoint: `http://${DEFAULT_HOST}:${address.port}/v1/audio/transcriptions`,
    requests,
    close: () =>
      new Promise<void>((resolve, reject) => {
        server.close(error => (error ? reject(error) : resolve()));
      }),
  };
}
