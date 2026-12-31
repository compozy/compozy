import { randomBytes } from "node:crypto";
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";

const DEFAULT_HOST = "127.0.0.1";
const MANAGEMENT = "/v8/management/";
const OWNERS = { claude: "anthropic", codex: "openai" } as const;

/** One account of the proxy. Use invented names only. */
export interface ProviderProxyTestAccount {
  provider: keyof typeof OWNERS;
  email: string;
  plan: string;
  /** The proxy lost the sign-in of the account. */
  requiresSignIn?: boolean;
  /** The account is at its limit until this time. A test can change it between two readings. */
  waitsUntil?: Date;
  /** What the provider answers when the proxy asks for the limits of the account. */
  usage: Record<string, unknown>;
}

export interface ProviderProxyTestServer {
  baseURL: string;
  /** New random keys for each server. Send them to the daemon only. */
  clientKey: string;
  managementKey: string;
  close(): Promise<void>;
}

function sendJSON(response: ServerResponse, body: unknown) {
  response.writeHead(200, {
    "content-type": "application/json",
    "x-cpa-version": "8.1.36",
    "x-cpa-server-id": "e2e-provider-proxy",
  });
  response.end(JSON.stringify(body));
}

/** An account with the IDs that the proxy gives it. They are opaque and never show its name. */
interface ProxyCredential {
  account: ProviderProxyTestAccount;
  authIndex: string;
  /** The ID of the account at its provider. Only Codex sends one. */
  upstreamID?: string;
}

function proxyCredential(account: ProviderProxyTestAccount): ProxyCredential {
  return {
    account,
    authIndex: randomBytes(8).toString("hex"),
    upstreamID: account.provider === "codex" ? randomBytes(16).toString("hex") : undefined,
  };
}

function credentialFile({ account, authIndex, upstreamID }: ProxyCredential) {
  return {
    auth_index: authIndex,
    name: `${authIndex}.json`,
    id_token: upstreamID ? { chatgpt_account_id: upstreamID } : undefined,
    provider: account.provider,
    email: account.email,
    plan: account.plan,
    status: "active",
    disabled: false,
    requires_sign_in: account.requiresSignIn ?? false,
    cooldowns: account.waitsUntil
      ? [
          {
            scope: "credential",
            model_key: "",
            reason: "quota",
            retry_at: account.waitsUntil.toISOString(),
          },
        ]
      : [],
  };
}

async function readBody(request: IncomingMessage): Promise<string> {
  const chunks: Buffer[] = [];
  for await (const chunk of request) chunks.push(Buffer.from(chunk));
  return Buffer.concat(chunks).toString("utf8");
}

async function readJSON(request: IncomingMessage): Promise<Record<string, unknown>> {
  return JSON.parse(await readBody(request)) as Record<string, unknown>;
}

/**
 * Stands in for the operator's own CLIProxyAPI, so specs exercise the daemon's real client and
 * decoders without an account. It answers the three routes that usage reads and the one that a
 * Claude agent calls, each with its own key. `internal/providerproxy/proxytest` is the same server
 * for the Go suites.
 */
export async function startProviderProxyServer(
  accounts: readonly ProviderProxyTestAccount[]
): Promise<ProviderProxyTestServer> {
  const clientKey = randomBytes(20).toString("hex");
  const managementKey = randomBytes(20).toString("hex");
  const credentials = accounts.map(proxyCredential);

  async function answer(request: IncomingMessage, response: ServerResponse) {
    const path = request.url ?? "";
    const key = path.startsWith(MANAGEMENT) ? managementKey : clientKey;
    // The Anthropic protocol sends its key in a header of its own.
    const token = request.headers["x-api-key"] ?? request.headers.authorization?.slice(7);
    if (token !== key) {
      response.writeHead(401).end();
      return;
    }
    switch (`${request.method} ${path}`) {
      case "GET /v1/models": {
        const providers = [...new Set(accounts.map(({ provider }) => provider))];
        sendJSON(response, {
          data: providers.map(provider => ({
            id: `e2e-${provider}`,
            owned_by: OWNERS[provider],
          })),
        });
        return;
      }
      // The mock ACP agent makes this request at the start of each turn (`proxy_verify_path`).
      case "POST /v1/messages": {
        await readBody(request);
        const open = accounts.some(
          ({ provider, requiresSignIn, waitsUntil }) =>
            provider === "claude" && !requiresSignIn && !waitsUntil
        );
        if (open) sendJSON(response, { ok: true });
        else response.writeHead(429).end();
        return;
      }
      case `GET ${MANAGEMENT}credentials`:
        sendJSON(response, { files: credentials.map(credentialFile) });
        return;
      case `POST ${MANAGEMENT}requests/api-call`: {
        const { auth_index: authIndex, header } = await readJSON(request);
        const credential = credentials.find(entry => entry.authIndex === authIndex);
        const sent = (header as Record<string, string> | undefined)?.["Chatgpt-Account-Id"];
        // An account answers only to its own two IDs, so a mix-up cannot show the wrong limits.
        const account = credential?.upstreamID === sent ? credential?.account : undefined;
        sendJSON(
          response,
          account
            ? { status_code: 200, body: JSON.stringify(account.usage) }
            : { status_code: 404, body: "" }
        );
        return;
      }
      default:
        response.writeHead(404).end();
    }
  }

  const server: Server = createServer((request, response) => {
    answer(request, response).catch(() => {
      if (!response.headersSent) response.writeHead(500);
      response.end();
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, DEFAULT_HOST, () => resolve());
  });
  const address = server.address();
  if (address === null || typeof address === "string") {
    server.close();
    throw new Error("failed to resolve provider proxy test server address");
  }
  return {
    baseURL: `http://${DEFAULT_HOST}:${address.port}`,
    clientKey,
    managementKey,
    close: () =>
      new Promise<void>((resolve, reject) => {
        server.close(error => (error ? reject(error) : resolve()));
        // The daemon keeps its connections open between readings.
        server.closeAllConnections();
      }),
  };
}
