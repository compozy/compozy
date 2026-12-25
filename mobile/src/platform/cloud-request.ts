import { toBridgeError } from "compozy-bridge";

export type CloudFetch = (path: string, init?: RequestInit) => Promise<Response>;

/** The cloud answered with an error, or did not answer. `code` is the cloud or the bridge code. */
export class CloudRequestError extends Error {
  readonly code: string;
  /** HTTP status. 0 when no answer arrived. */
  readonly status: number;

  constructor(code: string, status: number) {
    super(`Compozy Cloud request failed: ${code}.`);
    this.name = "CloudRequestError";
    this.code = code;
    this.status = status;
  }
}

/** Calls Compozy Cloud. It returns the JSON body, and throws `CloudRequestError` for all failures. */
export async function cloudRequest<Body>(
  cloudFetch: CloudFetch,
  method: "GET" | "POST" | "DELETE",
  path: string,
  body?: unknown
): Promise<Body> {
  let response: Response;
  try {
    response = await cloudFetch(path, {
      method,
      ...(body === undefined
        ? {}
        : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }),
    });
  } catch (cause) {
    throw new CloudRequestError(toBridgeError(cause).code, 0);
  }
  if (!response.ok) {
    const error = (await response.json().catch(() => null)) as { code?: unknown } | null;
    throw new CloudRequestError(
      typeof error?.code === "string" ? error.code : "unknown",
      response.status
    );
  }
  if (response.status === 204) return undefined as Body;
  try {
    return (await response.json()) as Body;
  } catch {
    throw new CloudRequestError("invalid_response", response.status);
  }
}

/** The error code of any thrown value. */
export function cloudErrorCode(cause: unknown): string {
  return cause instanceof CloudRequestError ? cause.code : toBridgeError(cause).code;
}

/** Maps the codes that every call can return. A caller handles its own codes first. */
export function commonErrorCode(code: string): "offline" | "rate_limited" | "unknown" {
  switch (code) {
    case "cloud_unreachable":
    case "network_error":
      return "offline";
    case "rate_limited":
      return "rate_limited";
    default:
      return "unknown";
  }
}
