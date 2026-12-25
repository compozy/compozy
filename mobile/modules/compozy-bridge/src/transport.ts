// Fetch-shaped transport over the native module. JavaScript never sees a cloud token
// or a computer credential: native code adds Authorization and DPoP to every call.
import NativeBridge from "./CompozyBridgeModule";
import {
  BridgeError,
  bodyToBytes,
  computerResponse,
  dataUriResponse,
  decodeBridgeResponse,
  decodeUtf8,
  encodeBridgeRequest,
  headersToWire,
  toBridgeError,
  toResponse,
  type BridgeResponseWire,
} from "./wire";

/**
 * Calls a Compozy Cloud `/v1/*` route. Native code adds the access token and a DPoP proof,
 * refreshes the token single-flight, and refuses every route outside its list, also the routes
 * that return a credential.
 */
export async function cloudFetch(path: string, init?: RequestInit): Promise<Response> {
  if (!path.startsWith("/v1/")) {
    throw new BridgeError("invalid_request", "cloudFetch accepts Compozy Cloud /v1/ paths only.");
  }
  const bytes = bodyToBytes(init?.body ?? null);
  try {
    const result = await NativeBridge.cloudFetch({
      method: (init?.method ?? "GET").toUpperCase(),
      path,
      headers: headersToWire(init?.headers),
      body: bytes === null ? null : decodeUtf8(bytes),
    });
    return toResponse(result.status, result.headers, result.body);
  } catch (cause) {
    throw toBridgeError(cause);
  }
}

/** Opens the pinned tunnel to a computer and mints a credential. Idempotent. */
export async function connectComputer(
  computerId: string,
  origin: string,
  rootPin: string
): Promise<void> {
  try {
    await NativeBridge.connectComputer(computerId, origin, rootPin);
  } catch (cause) {
    throw toBridgeError(cause);
  }
}

/**
 * Returns a `fetch` for `@compozy/client` that sends every request through the computer's
 * pinned inner-TLS tunnel. Use `BRIDGE_BASE_URL` as the client's base URL.
 */
export function bridgeFetch(computerId: string): typeof fetch {
  return bridgedFetch(computerId, computerResponse);
}

/** As `bridgeFetch`, but the text of a good answer is its body as a `data:` URI, for images. */
export function bridgeDataUriFetch(computerId: string): typeof fetch {
  return bridgedFetch(computerId, dataUriResponse);
}

function bridgedFetch(
  computerId: string,
  toFetchResponse: (wire: BridgeResponseWire) => Response
): typeof fetch {
  const bridged = async (input: string | URL | Request, init?: RequestInit): Promise<Response> => {
    const signal =
      init?.signal ??
      (typeof Request !== "undefined" && input instanceof Request ? input.signal : null);
    if (signal?.aborted) throw abortError();
    const wire = await encodeBridgeRequest(input, init);
    let raw: string;
    try {
      raw = await raceAbort(NativeBridge.bridgeRequest(computerId, JSON.stringify(wire)), signal);
    } catch (cause) {
      if (cause instanceof Error && cause.name === "AbortError") throw cause;
      throw toBridgeError(cause);
    }
    return toFetchResponse(decodeBridgeResponse(raw));
  };
  return bridged as typeof fetch;
}

function abortError(): Error {
  const error = new Error("The request was aborted.");
  error.name = "AbortError";
  return error;
}

function raceAbort<T>(promise: Promise<T>, signal: AbortSignal | null | undefined): Promise<T> {
  if (!signal) return promise;
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => reject(abortError());
    signal.addEventListener("abort", onAbort, { once: true });
    promise.then(
      value => {
        signal.removeEventListener("abort", onAbort);
        resolve(value);
      },
      (error: unknown) => {
        signal.removeEventListener("abort", onAbort);
        reject(error);
      }
    );
  });
}

export interface BridgeStreamEvent {
  id: string;
  event: string;
  data: string;
}

export interface BridgeStreamHandlers {
  /** A transient code means Go is still reconnecting with Last-Event-ID. */
  onError?: (error: BridgeError) => void;
  /** The stream stopped by itself. Always the last callback. It does not run after `close()`. */
  onClose?: () => void;
}

let nextStreamId = 1;

/**
 * Opens an SSE stream on a computer through the bridge. Go resumes with `Last-Event-ID`
 * after a drop or a `suspend()`. Apply every event: a snapshot can repeat or lower the ID, and the
 * ID can be empty.
 */
export function openBridgeStream(
  computerId: string,
  path: string,
  lastEventId: string | null,
  onEvent: (event: BridgeStreamEvent) => void,
  handlers: BridgeStreamHandlers = {}
): { close(): void } {
  const streamId = nextStreamId++;
  let closed = false;
  const subscriptions = [
    NativeBridge.addListener("streamEvent", payload => {
      if (payload.streamId === streamId && !closed) {
        onEvent({ id: payload.id, event: payload.event, data: payload.data });
      }
    }),
    NativeBridge.addListener("streamError", payload => {
      if (payload.streamId === streamId && !closed) {
        handlers.onError?.(new BridgeError(payload.code, payload.message));
      }
    }),
    NativeBridge.addListener("streamClose", payload => {
      if (payload.streamId === streamId) finish();
    }),
  ];
  function stopListening() {
    closed = true;
    for (const subscription of subscriptions) subscription.remove();
  }
  function finish() {
    if (closed) return;
    stopListening();
    handlers.onClose?.();
  }
  const opened = NativeBridge.openStream(streamId, computerId, path, lastEventId).catch(
    (cause: unknown) => {
      if (closed) return;
      handlers.onError?.(toBridgeError(cause));
      finish();
    }
  );
  return {
    close() {
      if (closed) return;
      stopListening();
      // The native open can still run. A close before it would find no stream and leak it.
      void opened.then(() => NativeBridge.closeStream(streamId));
    },
  };
}

/**
 * Call when the app goes to the background. Reads in progress fail with the code `suspended`, and
 * open streams wait. A write in progress has 20 seconds to finish and then fails with the same code.
 * A new call works, but only `resumeBridge()` starts the streams again.
 */
export function suspendBridge(): void {
  NativeBridge.suspend();
}

/** Starts the streams again. Call when the app returns to the foreground. */
export function resumeBridge(): void {
  NativeBridge.resume();
}
