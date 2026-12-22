import { readFile } from "node:fs/promises";
import { createServer } from "node:http";

import type { Download, Page } from "@playwright/test";

import { createDeferred } from "@/test/event-recorder";

/** A document of one page with one line of text. */
export function onePagePdf(text: string): Buffer {
  const content = `BT /F1 36 Tf 60 700 Td (${text}) Tj ET`;
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
    `<< /Length ${content.length} >>\nstream\n${content}\nendstream`,
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
  ];
  let file = "%PDF-1.4\n";
  const offsets = objects.map((object, index) => {
    const offset = file.length;
    file += `${index + 1} 0 obj\n${object}\nendobj\n`;
    return offset;
  });
  const table = file.length;
  const rows = offsets.map(offset => `${String(offset).padStart(10, "0")} 00000 n \n`).join("");
  file += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${rows}`;
  file += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${table}\n%%EOF\n`;
  return Buffer.from(file, "latin1");
}

/** A site that answers each request with this PDF. The test site has only pages and attachments. */
export async function startPdfSite(pdf: Buffer) {
  const server = createServer((_, response) => {
    response.writeHead(200, { "content-type": "application/pdf" });
    response.end(pdf);
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    server.close();
    throw new Error("The PDF site has no port.");
  }
  return {
    url: (pathname: string) => `http://127.0.0.1:${address.port}${pathname}`,
    close: () =>
      new Promise<void>((resolve, reject) => {
        server.close(error => (error ? reject(error) : resolve()));
        server.closeAllConnections();
      }),
  };
}

/** One connection that shows a page to the operator. */
interface PageStream {
  /** Settles when the daemon names a PDF document on this connection. */
  documentNamed: Promise<string>;
  drop(): Promise<void>;
}

/** A signal that does not arrive fails its observation, and the walk continues. */
export async function arrives<T>(signal: Promise<T>, name: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const limit = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(`${name} did not arrive in 10 s.`)), 10_000);
  });
  try {
    return await Promise.race([signal, limit]);
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Passes the real page streams through the walk, so it can drop the connection of one tab.
 * Call it before CompozyOS opens a page.
 */
export async function watchPageStreams(page: Page) {
  const current = new Map<string, PageStream>();
  const waiting = new Map<string, (stream: PageStream) => void>();
  await page.routeWebSocket(/\/browsers\/[^/?]+\/stream\?/, socket => {
    const tabId = /\/browsers\/([^/?]+)\/stream\?/.exec(socket.url())?.[1] ?? "";
    const daemon = socket.connectToServer();
    const document = createDeferred<string>();
    daemon.onMessage(message => {
      if (typeof message === "string") {
        const event = JSON.parse(message) as { type: string; doc_id?: string };
        if (event.type === "download" && event.doc_id) document.resolve(event.doc_id);
      }
      socket.send(message);
    });
    const stream = {
      documentNamed: document.promise,
      drop: async () => {
        await daemon.close();
        await socket.close({ code: 4001, reason: "Connection lost" });
      },
    };
    current.set(tabId, stream);
    waiting.get(tabId)?.(stream);
  });
  return {
    /** Drops the connection of a tab and returns the one that the client opens after it. */
    reconnect: async (tabId: string): Promise<PageStream> => {
      const stream = current.get(tabId);
      if (!stream) throw new Error(`The page ${tabId} has no connection.`);
      const next = createDeferred<PageStream>();
      waiting.set(tabId, next.resolve);
      await stream.drop();
      return arrives(next.promise, "The new connection of the page");
    },
  };
}

/** The file on the operator's computer. */
export async function savedFile(download: Download): Promise<Buffer> {
  return readFile(await download.path());
}
