import type { Effect, ViewFrame, ViewPatch } from "@compozy/extension-sdk";
import { createElement } from "react";
import type { ReactElement } from "react";
import { LegacyRoot } from "react-reconciler/constants.js";

import { PALETTE_FRAME_FORMAT } from "./frame-format.js";
import type { ViewFrameFormat } from "./frame-format.js";
import { HandlerRegistry } from "./handler-registry.js";
import type { HandlerRegistryOptions } from "./handler-registry.js";
import type { HostContainer } from "./host-types.js";
import { flushViewWork, runViewSync, updateViewContainer, viewReconciler } from "./reconciler.js";
import type { ViewRoot } from "./reconciler.js";
import { ViewRuntimeContext } from "./runtime-context.js";
import type { ViewRuntime } from "./runtime-context.js";

const CONTROLLED_HANDLER_PROPERTIES = new Set([
  "onSearchTextChange",
  "onChipToggle",
  "onSelectionChange",
  "onChange",
]);

export interface ViewRendererOptions extends HandlerRegistryOptions {
  viewSession: string;
  viewID: string;
  signal: AbortSignal;
  publish: (frame: ViewFrame) => Promise<void> | void;
  scheduleFrame?: (callback: () => void) => void;
  /** The frame document. Defaults to the palette view payload. */
  format?: ViewFrameFormat;
}

interface ViewStackEntry {
  readonly container: HostContainer;
  readonly root: ViewRoot;
  failure?: { error: unknown };
}

export class ViewRenderer {
  private readonly handlers: HandlerRegistry;
  private readonly effects: Effect[] = [];
  private readonly stack: ViewStackEntry[] = [];
  private readonly runtime: ViewRuntime;
  private readonly sessionController = new AbortController();
  private readonly abortFromOwner: () => void;
  private readonly scheduleFrame: (callback: () => void) => void;
  private scheduled = false;
  private opened = false;
  private closed = false;
  private allowUnsolicitedPublish = true;
  private invokeSignal: AbortSignal | undefined;
  private revision = 0;
  private generation = 0;
  private confirmed = { revision: "", json: "" };
  private offered: { revision: string; json: string } | undefined;
  private needsSnapshot = false;
  private visible = true;
  private publishing = false;
  private pendingCommit = false;

  public constructor(private readonly options: ViewRendererOptions) {
    this.handlers = new HandlerRegistry(options);
    this.scheduleFrame = options.scheduleFrame ?? (callback => setTimeout(callback, 16));
    this.abortFromOwner = () => this.sessionController.abort(options.signal.reason);
    options.signal.addEventListener("abort", this.abortFromOwner, { once: true });
    if (options.signal.aborted) this.abortFromOwner();
    this.runtime = {
      signal: this.sessionController.signal,
      navigation: {
        push: target => this.push(target),
        pop: () => this.pop(),
        popToRoot: () => this.popToRoot(),
      },
      enqueueEffect: effect => {
        if (this.closed || this.sessionController.signal.aborted) return;
        if (this.invokeSignal?.aborted) return;
        if (!this.allowUnsolicitedPublish && this.invokeSignal === undefined) return;
        this.effects.push(effect);
        this.onCommit();
      },
    };
  }

  public open(element: ReactElement): ViewFrame {
    this.stack.push(this.createStackEntry(element));
    const frame = this.flushFrame(0, 0, true);
    if (!frame) {
      throw new Error("view renderer did not produce a first frame");
    }
    this.confirm(frame.revision);
    this.opened = true;
    return frame;
  }

  public async event(
    handler: string,
    args: unknown[],
    inReplyTo: number,
    generation: number,
    signal: AbortSignal,
    revision?: string
  ): Promise<ViewFrame | undefined> {
    this.assertOpen();
    if (signal.aborted || this.runtime.signal.aborted) return undefined;
    this.generation = Math.max(this.generation, generation);
    if (revision !== undefined) this.confirm(revision);
    else if (this.offered) this.confirm(this.offered.revision);
    if (handler === "visibility") {
      this.visible = args[0] === true;
      if (!this.visible) return undefined;
    }
    if (handler === "resync" || handler === "visibility") {
      return this.flushFrame(inReplyTo, generation, true);
    }
    const controller = new AbortController();
    const abort = () => controller.abort(signal.reason ?? this.runtime.signal.reason);
    signal.addEventListener("abort", abort, { once: true });
    this.runtime.signal.addEventListener("abort", abort, { once: true });
    this.allowUnsolicitedPublish = false;
    this.invokeSignal = controller.signal;
    const property = this.handlers.property(handler);
    const eventCount = args.at(-1);
    if (
      property &&
      CONTROLLED_HANDLER_PROPERTIES.has(property) &&
      typeof eventCount === "number" &&
      Number.isSafeInteger(eventCount) &&
      eventCount >= 0
    ) {
      this.handlers.recordEventCount(handler, eventCount);
    }
    try {
      const operation = runViewSync(() =>
        this.handlers.invoke(handler, args, { ...this.runtime, signal: controller.signal })
      );
      await operation;
      flushViewWork();
      if (controller.signal.aborted || this.closed) return undefined;
      return this.flushFrame(inReplyTo, generation, this.needsSnapshot || this.publishing);
    } catch (error) {
      if (controller.signal.aborted || this.closed) return undefined;
      throw error;
    } finally {
      signal.removeEventListener("abort", abort);
      this.runtime.signal.removeEventListener("abort", abort);
      if (this.invokeSignal === controller.signal) {
        this.invokeSignal = undefined;
        this.allowUnsolicitedPublish = !this.closed;
      }
    }
  }

  public close(): void {
    if (this.closed) {
      return;
    }
    this.closed = true;
    this.options.signal.removeEventListener("abort", this.abortFromOwner);
    this.sessionController.abort(new DOMException("View session closed", "AbortError"));
    for (const entry of this.stack) updateViewContainer(null, entry.root);
    this.stack.length = 0;
    this.effects.length = 0;
  }

  private push(target: ReactElement): void {
    this.assertOpen();
    this.stack.push(this.createStackEntry(target));
  }

  private pop(): void {
    this.assertOpen();
    if (this.stack.length > 1) {
      const popped = this.stack.pop();
      if (popped) updateViewContainer(null, popped.root);
      this.onCommit();
    }
  }

  private popToRoot(): void {
    this.assertOpen();
    if (this.stack.length > 1) {
      const popped = this.stack.splice(1);
      for (const entry of popped) updateViewContainer(null, entry.root);
      this.onCommit();
    }
  }

  private createStackEntry(element: ReactElement): ViewStackEntry {
    let entry: ViewStackEntry;
    const container: HostContainer = {
      children: [],
      onCommit: () => {
        if (this.stack.at(-1) === entry) this.onCommit();
      },
    };
    const root = viewReconciler.createContainer(
      container,
      LegacyRoot,
      null,
      false,
      null,
      "compozy-view-",
      (error: unknown) => {
        entry.failure = { error };
      },
      () => undefined,
      (error: unknown) => this.warn("React recovered from a view error", error),
      () => undefined,
      null
    );
    entry = { container, root };
    updateViewContainer(createElement(ViewRuntimeContext, { value: this.runtime }, element), root);
    return entry;
  }

  private warn(message: string, error: unknown): void {
    const text = `${message}: ${String(error)}`;
    if (this.options.diagnostics) this.options.diagnostics.warn(text);
    else console.warn(text);
  }

  private confirm(revision: string): void {
    if (this.offered?.revision === revision) {
      this.confirmed = this.offered;
      this.offered = undefined;
      this.needsSnapshot = false;
    } else if (this.offered || this.confirmed.revision !== revision) {
      this.offered = undefined;
      this.needsSnapshot = true;
    }
  }

  private onCommit(): void {
    if (
      !this.opened ||
      this.closed ||
      this.scheduled ||
      !this.visible ||
      !this.allowUnsolicitedPublish
    )
      return;
    if (this.publishing) {
      this.pendingCommit = true;
      return;
    }
    this.scheduled = true;
    this.scheduleFrame(() => {
      this.scheduled = false;
      if (
        !this.closed &&
        this.visible &&
        this.allowUnsolicitedPublish &&
        !this.runtime.signal.aborted
      ) {
        void this.publishFrame();
      }
    });
  }

  private async publishFrame(): Promise<void> {
    this.publishing = true;
    try {
      const frame = this.flushFrame(0, this.generation, this.needsSnapshot);
      if (!frame) return;
      await this.options.publish(frame);
      if (this.offered?.revision === frame.revision) this.confirm(frame.revision);
    } catch (error) {
      this.needsSnapshot = true;
      this.offered = undefined;
      this.warn("view frame publish failed", error);
    } finally {
      this.publishing = false;
      if (this.pendingCommit) {
        this.pendingCommit = false;
        this.onCommit();
      }
    }
  }

  private flushFrame(
    inReplyTo: number,
    generation: number,
    forcePayload: boolean
  ): ViewFrame | undefined {
    const active = this.stack.at(-1);
    if (!active) throw new Error("view session is closed");
    if (active.failure) throw active.failure.error;
    const base = this.offered ?? this.confirmed;
    const format = this.options.format ?? PALETTE_FRAME_FORMAT;
    const serialized = format.serialize(active.container.children, this.handlers);
    const payloadJSON = JSON.stringify(serialized.document);
    const effects = this.effects.splice(0);
    if (!forcePayload && payloadJSON === base.json && effects.length === 0) {
      return undefined;
    }
    const previousRevision = base.revision;
    this.revision++;
    const revision = `vr_${this.revision}`;
    const patch: ViewPatch | undefined = forcePayload
      ? undefined
      : {
          view_id: this.options.viewID,
          from: previousRevision,
          to: revision,
          ops: payloadJSON === base.json ? [] : [format.replace(serialized.document)],
        };
    this.offered = { revision, json: payloadJSON };
    return {
      view_session: this.options.viewSession,
      revision,
      ...(inReplyTo > 0 ? { in_reply_to: inReplyTo } : {}),
      generation,
      ...(forcePayload ? format.full(serialized.document) : { patch: patch! }),
      ...(effects.length > 0 ? { effects } : {}),
      handlers: serialized.handlers,
    };
  }

  private assertOpen(): void {
    if (this.closed || this.stack.length === 0) {
      throw new Error("view session is closed");
    }
  }
}
