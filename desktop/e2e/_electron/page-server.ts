import type { Server } from "node:http";
import type { Server as SecureServer } from "node:https";
import type { AddressInfo } from "node:net";
import { once } from "node:events";

export interface PageServer {
  url(pathname: string): string;
  close(): Promise<void>;
}

/** Serves pages that need more than a body, for example an HTTP sign-in or a certificate. */
export async function startPageServer(server: Server | SecureServer): Promise<PageServer> {
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const { port } = server.address() as AddressInfo;
  const origin = `${"setSecureContext" in server ? "https" : "http"}://127.0.0.1:${port}`;
  return {
    url: pathname => origin + pathname,
    close: () =>
      new Promise((resolve, reject) => {
        server.close(error => (error ? reject(error) : resolve()));
        server.closeAllConnections();
      }),
  };
}
