import { makeExtensionNotificationContext, writeExtensionError } from "./extension-context.js";
import type { ExtensionContext, ExtensionHandler } from "./extension-contract.js";
import { registerProvideSurface } from "./extension-provide-surface.js";
import type { Extension } from "./extension.js";
import { requestRecord, requiredString } from "./protocol-params.js";
import { SESSION_CHANGED_METHOD } from "./transport.js";
import type { SessionChangedNotification } from "./types.js";

export { SESSION_CHANGED_METHOD };
export const SESSION_SUBSCRIBER_CAPABILITY = "session.subscriber";

const notify = Symbol("sessionChangedNotification");

export type SessionChangedContext = Omit<ExtensionContext, "requestId">;

export type SessionChangedHandler = (
  context: SessionChangedContext,
  notification: SessionChangedNotification
) => Promise<void> | void;

export function registerSessionSubscriber(
  extension: Extension,
  handler: SessionChangedHandler
): Extension {
  if (typeof handler !== "function") {
    throw new Error("session change handler is required");
  }
  const handleChange = async (context: SessionChangedContext, params: unknown): Promise<void> => {
    const notification = requestRecord(SESSION_CHANGED_METHOD, params);
    requiredString(SESSION_CHANGED_METHOD, notification, "session_id");
    await handler(context, notification as unknown as SessionChangedNotification);
  };
  return extension[registerProvideSurface](SESSION_SUBSCRIBER_CAPABILITY, [
    {
      method: SESSION_CHANGED_METHOD,
      handler: Object.assign(handleChange, { [notify]: handleChange }),
    },
  ]);
}

interface SessionChangeDispatch {
  request: ExtensionContext["request"];
  signal: AbortSignal;
  host: ExtensionContext["host"];
  session: ExtensionContext["session"] | undefined;
  stderr: NodeJS.WritableStream;
}

export async function dispatchSessionChange(
  handler: ExtensionHandler | undefined,
  params: unknown,
  dispatch: SessionChangeDispatch
): Promise<void> {
  const { request, signal, host, session, stderr } = dispatch;
  if (!session || !handler || !(notify in handler) || typeof handler[notify] !== "function") {
    return;
  }
  try {
    await handler[notify](
      makeExtensionNotificationContext(request, signal, host, session, stderr),
      params
    );
  } catch (error) {
    writeExtensionError(stderr, "session change handler failed", error);
  }
}
