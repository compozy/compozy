import { InvalidParamsError } from "./errors.js";
import type { Extension } from "./extension.js";
import type { ExtensionContext } from "./extension-contract.js";
import type {
  Panel,
  PanelHostCapabilities,
  PanelItem,
  PanelRow,
  PanelSessionContext,
  PanelWindow,
  PatchOp,
  ViewCollection,
  ViewEvent,
  ViewFrame,
  ViewOpenRequest,
} from "./generated/contracts.js";
import { registerPanelViewProvider } from "./view-provider.js";

export interface PanelReadRequest {
  session_id: string;
  tab: string;
  after: number;
  limit: number;
}

export interface PanelOpenRequest {
  view_session: string;
  panel: string;
  session: PanelSessionContext;
  host: PanelHostCapabilities;
  updates: PanelSession;
}

/** Use the host language for this view and its updates. Older hosts use English. */
export function panelLocale(host: PanelHostCapabilities): "en" | "pt-BR" {
  return host.capabilities?.includes("locale:pt-BR") ? "pt-BR" : "en";
}

export interface PanelEvent extends ViewEvent {
  name: string;
  updates: PanelSession;
}

export interface PanelHandlers {
  open: (request: PanelOpenRequest, context: ExtensionContext) => Panel | Promise<Panel>;
  event?: (event: PanelEvent, context: ExtensionContext) => void | Promise<void>;
  close?: (viewSession: string, context: ExtensionContext) => void | Promise<void>;
}

/** Publishes frames on an open view. Declare the view/patch Host API permission to use it. */
export interface PanelSession {
  patch(...ops: PatchOp[]): Promise<void>;
  append(block: string, ...items: (PanelItem | PanelRow)[]): Promise<void>;
  prepend(block: string, ...items: (PanelItem | PanelRow)[]): Promise<void>;
  replaceRange(
    block: string,
    window: Pick<PanelWindow, "first" | "last">,
    items: (PanelItem | PanelRow)[]
  ): Promise<void>;
  collection(update: Omit<ViewCollection, "from">): Promise<void>;
  reset(tree: Panel): Promise<void>;
}

const panelEvents = [
  "tab.select",
  "range",
  "filter",
  "search",
  "focus",
  "replay",
  "visibility",
  "resync",
];

export class ExtensionSessionPanels {
  private readonly handlers = new Map<string, PanelHandlers>();
  private readonly sessions = new Map<string, OpenPanel>();

  public register(extension: Extension, id: string, handlers: PanelHandlers): void {
    if (!id || id.trim() !== id || typeof handlers?.open !== "function") {
      throw new InvalidParamsError("panel id and open handler are required");
    }
    const view = `ext.${extension.definition.name.trim()}.${id}`;
    if (this.handlers.has(view)) {
      throw new InvalidParamsError(`session panel is already registered: ${id}`);
    }
    if (this.handlers.size === 0) {
      registerPanelViewProvider(extension, {
        open: (context, request) => this.open(context, request),
        event: async (context, event) => {
          const panel = this.sessions.get(event.view_session);
          if (!panel) {
            throw new InvalidParamsError(`panel is not open: ${event.view_session}`);
          }
          panel.generation = Math.max(panel.generation, event.generation);
          await panel.handlers.event?.(
            {
              ...event,
              name: event.handler,
              updates: panel.updates({ event, signal: context.signal }),
            },
            context
          );
        },
        close: async (context, request) => {
          const panel = this.sessions.get(request.view_session);
          this.sessions.delete(request.view_session);
          if (panel) {
            panel.closed = true;
            await panel.handlers.close?.(request.view_session, context);
          }
        },
      });
    }
    this.handlers.set(view, handlers);
  }

  private async open(context: ExtensionContext, request: ViewOpenRequest): Promise<ViewFrame> {
    const handlers = this.handlers.get(request.view);
    if (!handlers || !request.session || !request.host) {
      throw new InvalidParamsError(`unknown panel or missing host context: ${request.view}`);
    }
    const panel = new OpenPanel(request, handlers, context.host);
    this.sessions.set(request.view_session, panel);
    try {
      const tree = await handlers.open(
        {
          view_session: request.view_session,
          panel: request.view,
          session: request.session,
          host: request.host,
          updates: panel.updates(),
        },
        context
      );
      return panel.initial(tree);
    } catch (error) {
      panel.closed = true;
      this.sessions.delete(request.view_session);
      throw error;
    }
  }
}

type PanelFrameBody = Pick<ViewFrame, "payload" | "patch" | "collection">;
type PanelEventReply = { event: ViewEvent; signal: AbortSignal };

class OpenPanel {
  private revision = 0;
  private tail: Promise<void> = Promise.resolve();
  public generation = 0;
  public closed = false;

  public constructor(
    private readonly request: ViewOpenRequest,
    public readonly handlers: PanelHandlers,
    private readonly host: ExtensionContext["host"]
  ) {}

  public initial(tree: Panel): ViewFrame {
    this.revision = 1;
    return { ...this.frame(1, 0), payload: { view: "v1", panel: tree } };
  }

  public updates(reply?: PanelEventReply): PanelSession {
    const collection = (update: Omit<ViewCollection, "from">) =>
      this.publish({ collection: { ...update, from: "" } }, reply);
    return {
      patch: (...ops) =>
        ops.length === 0
          ? Promise.resolve()
          : this.publish({ patch: { view_id: this.request.view, ops, from: "", to: "" } }, reply),
      append: (block, ...items) =>
        collection({ block, op: "append", items: collectionItems(items) }),
      prepend: (block, ...items) =>
        collection({ block, op: "prepend", items: collectionItems(items) }),
      replaceRange: (block, window, items) =>
        collection({
          block,
          op: "replace_range",
          items: collectionItems(items),
          first_seq: window.first,
          last_seq: window.last,
        }),
      collection,
      reset: tree => this.publish({ payload: { view: "v1", panel: tree } }, reply),
    };
  }

  private publish(body: PanelFrameBody, reply?: PanelEventReply): Promise<void> {
    const pending = this.tail.then(async () => {
      if (this.closed || this.revision === 0) {
        throw new InvalidParamsError("panel updates require an open view with an initial frame");
      }
      reply?.signal.throwIfAborted();
      const next = this.revision + 1;
      const from = String(this.revision);
      const frame = {
        ...this.frame(next, reply?.event.generation ?? this.generation, reply?.event.seq),
        ...body,
      };
      if (body.patch) {
        frame.patch = { ...body.patch, from, to: frame.revision };
      }
      if (body.collection) {
        frame.collection = { ...body.collection, from };
      }
      await this.host.request("view/patch", frame);
      this.revision = next;
    });
    this.tail = pending.catch(() => undefined);
    return pending;
  }

  private frame(revision: number, generation: number, seq?: number): ViewFrame {
    return {
      view_session: this.request.view_session,
      revision: String(revision),
      generation,
      ...(seq === undefined ? {} : { in_reply_to: seq }),
      handlers: this.handlers.event ? [...panelEvents] : [],
    };
  }
}

function collectionItems(items: (PanelItem | PanelRow)[]): ViewCollection["items"] {
  // Both generated item types contain only JSON fields.
  return items as unknown as ViewCollection["items"];
}
