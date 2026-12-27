import { A2uiSurface } from "@a2ui/react";
import { MessageProcessor } from "@a2ui/web_core";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useEffectEvent, useRef, useState } from "react";

import type { SurfacePayload } from "@/systems/session/lib/surface-payload";

import { officialCatalog } from "./official-catalog";

export interface SurfaceActionEvent {
  componentId: string;
  name: string;
  context: Record<string, unknown>;
  userMessage?: string;
}

function createSurface(data: SurfacePayload) {
  if (!isSupported(data)) return null;
  const processor = new MessageProcessor([officialCatalog]);
  try {
    processor.processMessages([
      {
        version: "1.0",
        createSurface: { surfaceId: data.surface_id, catalogId: officialCatalog.id },
      },
      {
        version: "1.0",
        updateDataModel: { surfaceId: data.surface_id, path: "/", value: data.data_model ?? {} },
      },
      {
        version: "1.0",
        updateComponents: { surfaceId: data.surface_id, components: data.components ?? [] },
      },
    ] as never);
    const surface = processor.model.surfacesMap.get(data.surface_id);
    if (!surface) throw new Error("Surface was not created");
    return { processor, surface };
  } catch {
    processor.dispose();
    return null;
  }
}

function isSupported(data: SurfacePayload) {
  return (
    (!data.catalog_id || data.catalog_id === officialCatalog.id) &&
    !data.components?.some(component => !officialCatalog.components.has(component.component))
  );
}

type DataModelUpdate = { path: string; value: unknown };

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function escapePointer(token: string): string {
  return token.replaceAll("~", "~0").replaceAll("/", "~1");
}

function cloneJSON<T>(value: T): T {
  return structuredClone(value);
}

/**
 * Path segments the official core forbids in an incremental update. A path
 * that carries one of them throws, so the update has to address an ancestor
 * instead.
 */
const FORBIDDEN_PATH_SEGMENTS = new Set(["__proto__", "constructor", "prototype"]);

/**
 * Whether one path segment can be addressed by an incremental update.
 * An empty segment collapses into the parent path, and the forbidden segments
 * throw inside the official core.
 */
function isAddressableSegment(segment: string): boolean {
  return segment !== "" && !FORBIDDEN_PATH_SEGMENTS.has(segment);
}

/**
 * Collect the server-owned changes between two data models. Sending only the
 * leaves the server actually changed keeps unrelated operator edits, which live
 * only in the official core's local model, intact across a surface revision.
 *
 * A change the official core cannot address incrementally is sent as a
 * replacement of its nearest addressable ancestor, rebuilt from the live local
 * model so the operator's own edits inside it survive.
 *
 * `previous` is the server model the last revision carried, `next` is the
 * server model this revision carries, and `local` is the live model, which
 * also holds the operator's own edits. All three address the same node.
 */
function diffDataModel(
  previous: unknown,
  next: unknown,
  local: unknown,
  path: string,
  updates: DataModelUpdate[]
): void {
  if (isPlainObject(previous) && isPlainObject(next)) {
    const keys = new Set([...Object.keys(previous), ...Object.keys(next)]);
    for (const key of keys) {
      const childPath = path === "/" ? `/${escapePointer(key)}` : `${path}/${escapePointer(key)}`;
      if (!isAddressableSegment(key)) {
        // The segment cannot be addressed on its own: an empty segment
        // collapses into the parent path and the forbidden ones throw inside
        // the official core. The parent object is replaced instead, carrying
        // the server's new value for this key and the local value elsewhere.
        // A key the server removed is dropped from that replacement, because
        // its own path cannot address the removal.
        const childNext = Object.prototype.hasOwnProperty.call(next, key) ? next[key] : undefined;
        updates.push({
          path,
          value: rebuildWithServerValue(local, next, previous, key, childNext),
        });
        return;
      }
      if (!Object.prototype.hasOwnProperty.call(next, key)) {
        // The server removed the key; the official core reads a null leaf as a
        // deletion, so the leaf update carries the removal. An own property
        // only: an inherited member is not a key the server carried.
        updates.push({ path: childPath, value: null });
        continue;
      }
      const childNext = next[key];
      const childPrevious = previous[key];
      if (childNext === null && JSON.stringify(childPrevious) !== JSON.stringify(childNext)) {
        // An explicit null is a value, not a deletion: the official core reads
        // a null leaf as a deletion, so the parent object is replaced instead.
        updates.push({
          path,
          value: rebuildWithServerValue(local, next, previous, key, childNext),
        });
        return;
      }
      diffDataModel(childPrevious, childNext, localValue(local, key), childPath, updates);
    }
    return;
  }
  if (JSON.stringify(previous) === JSON.stringify(next)) {
    return;
  }
  updates.push({ path: path === "" ? "/" : path, value: next });
}

/**
 * The live value at one key, when the live model holds an object there.
 */
function localValue(local: unknown, key: string): unknown {
  return isPlainObject(local) ? local[key] : undefined;
}

/**
 * Rebuild the object at one path for a replacement the official core cannot
 * address incrementally.
 *
 * The server owns the keys it changed: a key whose server value differs from
 * the previous server value takes the server's value, and a key the server
 * removed stays removed. Every other key keeps the live value, which is where
 * the operator's own edit lives: the server did not change it, so it must not
 * overwrite it. A key the server never carried is the operator's own, so it
 * stays as well.
 */
function rebuildWithServerValue(
  local: unknown,
  server: unknown,
  previousServer: unknown,
  changedKey: string,
  changedValue: unknown
): unknown {
  if (!isPlainObject(local) || !isPlainObject(server)) return cloneJSON(server);
  const previousKeys = isPlainObject(previousServer) ? previousServer : {};
  // The live model can still hold a key the server removed, so the rebuilt
  // object starts from the server's key set. A removed key never returns.
  const entries: [string, unknown][] = [];
  for (const key of Object.keys(server)) {
    if (key === changedKey) {
      entries.push([key, cloneJSON(changedValue)]);
      continue;
    }
    entries.push([key, mergedServerValue(local, server, previousKeys, key)]);
  }
  // A key the server never carried is the operator's own: it stays, so a form
  // field the operator filled in is not lost by an unrelated server change.
  for (const key of Object.keys(local)) {
    if (Object.prototype.hasOwnProperty.call(server, key)) continue;
    if (Object.prototype.hasOwnProperty.call(previousKeys, key)) continue;
    entries.push([key, cloneJSON(local[key])]);
  }
  // `fromEntries` defines the keys instead of assigning them, so a forbidden
  // key stays an inert own property rather than changing the prototype.
  return Object.fromEntries(entries);
}

/**
 * The value one server key takes in a rebuilt ancestor.
 *
 * The server owns a key it changed in this revision, even when a sibling
 * forced the ancestor replacement: the live value there is the stale one the
 * operator never saw. A key the server did not change keeps the live value,
 * which carries the operator's own edit. An own property only: an inherited
 * member is not part of the model.
 */
function mergedServerValue(
  local: unknown,
  server: Record<string, unknown>,
  previousServer: Record<string, unknown>,
  key: string
): unknown {
  const serverValue = server[key];
  const localHasKey = isPlainObject(local) && Object.prototype.hasOwnProperty.call(local, key);
  const localValue = localHasKey ? (local as Record<string, unknown>)[key] : undefined;
  const previousHasKey = Object.prototype.hasOwnProperty.call(previousServer, key);
  const previousValue = previousHasKey ? previousServer[key] : undefined;
  if (!previousHasKey) {
    // The server supplies this key for the first time, so its value is the
    // server's. A key the server still never carries is the operator's own
    // field and stays as the operator typed it.
    return cloneJSON(serverValue);
  }
  if (JSON.stringify(previousValue) === JSON.stringify(serverValue)) {
    // The server did not change this key, so the live value wins.
    return localHasKey ? cloneJSON(localValue) : cloneJSON(serverValue);
  }
  // The server changed this key. An object it changed is merged leaf by leaf,
  // so an unrelated operator edit inside it survives the replacement.
  if (isPlainObject(serverValue) && isPlainObject(previousValue) && isPlainObject(localValue)) {
    return mergeServerObject(localValue, serverValue, previousValue);
  }
  return cloneJSON(serverValue);
}

/**
 * Merge a server object over the live one, key by key.
 *
 * Every key the server changed takes the server's value; every key it did not
 * change keeps the live value, and every key it never carried is the
 * operator's own and stays.
 */
function mergeServerObject(
  local: Record<string, unknown>,
  server: Record<string, unknown>,
  previousServer: Record<string, unknown>
): Record<string, unknown> {
  const entries: [string, unknown][] = [];
  for (const key of Object.keys(server)) {
    entries.push([key, mergedServerValue(local, server, previousServer, key)]);
  }
  for (const key of Object.keys(local)) {
    if (Object.prototype.hasOwnProperty.call(server, key)) continue;
    if (Object.prototype.hasOwnProperty.call(previousServer, key)) continue;
    entries.push([key, cloneJSON(local[key])]);
  }
  return Object.fromEntries(entries);
}

export function OfficialSurface({
  data,
  disabled,
  onAction,
}: {
  data: SurfacePayload;
  disabled: boolean;
  onAction: (action: SurfaceActionEvent) => void;
}) {
  const locale = useLocale();
  const [initial] = useState(() => ({
    instance: createSurface(data),
    baseline: cloneJSON(data.data_model ?? {}),
  }));
  const instance = initial.instance;
  const serverModel = useRef<unknown>(initial.baseline);
  const dispatchAction = useEffectEvent(
    (action: {
      sourceComponentId: string;
      name: string;
      context: Record<string, unknown>;
      userMessage?: string;
    }) => {
      onAction({
        componentId: action.sourceComponentId,
        name: action.name,
        context: action.context,
        userMessage: action.userMessage,
      });
    }
  );
  useEffect(() => {
    if (!instance || !isSupported(data)) return;
    const nextModel = data.data_model ?? {};
    const updates: DataModelUpdate[] = [];
    diffDataModel(
      serverModel.current,
      nextModel,
      instance.surface.dataModel.get("/"),
      "/",
      updates
    );
    instance.processor.processMessages([
      ...updates.map(update => ({
        version: "1.0",
        updateDataModel: { surfaceId: data.surface_id, path: update.path, value: update.value },
      })),
      {
        version: "1.0",
        updateComponents: { surfaceId: data.surface_id, components: data.components ?? [] },
      },
    ] as never);
    // The baseline advances only after the batch is processed, so a rejected
    // update does not hide the change from the next revision.
    serverModel.current = cloneJSON(nextModel);
  }, [instance, data]);
  useEffect(() => {
    if (!instance) return;
    const subscription = instance.surface.onAction.subscribe(dispatchAction);
    return () => subscription.unsubscribe();
  }, [instance]);
  if (!instance || !isSupported(data)) {
    return (
      <div role="status">
        <p>{m.session_surfaces_surface_unsupported({ surface_id: data.surface_id }, { locale })}</p>
        <details>
          <summary>{m.session_surfaces_surface_show_details({}, { locale })}</summary>
          <p>{m.session_surfaces_surface_unsupported_catalog({}, { locale })}</p>
        </details>
      </div>
    );
  }
  return (
    <fieldset disabled={disabled} className="min-w-0 border-0 p-0">
      <A2uiSurface surface={instance.surface} />
    </fieldset>
  );
}
