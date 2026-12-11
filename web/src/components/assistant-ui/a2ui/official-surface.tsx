import { A2uiSurface } from "@a2ui/react";
import { MessageProcessor } from "@a2ui/web_core";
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
 * Collect the server-owned changes between two data models. Sending only the
 * leaves the server actually changed keeps unrelated operator edits, which live
 * only in the official core's local model, intact across a surface revision.
 */
function diffDataModel(
  previous: unknown,
  next: unknown,
  path: string,
  updates: DataModelUpdate[]
): void {
  if (isPlainObject(previous) && isPlainObject(next)) {
    const keys = new Set([...Object.keys(previous), ...Object.keys(next)]);
    for (const key of keys) {
      const childPath = path === "/" ? `/${escapePointer(key)}` : `${path}/${escapePointer(key)}`;
      if (!(key in next)) {
        updates.push({ path: childPath, value: null });
        continue;
      }
      diffDataModel(previous[key], next[key], childPath, updates);
    }
    return;
  }
  if (JSON.stringify(previous) !== JSON.stringify(next)) {
    updates.push({ path: path === "" ? "/" : path, value: next ?? null });
  }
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
    diffDataModel(serverModel.current, nextModel, "/", updates);
    serverModel.current = cloneJSON(nextModel);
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
  }, [instance, data]);
  useEffect(() => {
    if (!instance) return;
    const subscription = instance.surface.onAction.subscribe(dispatchAction);
    return () => subscription.unsubscribe();
  }, [instance]);
  if (!instance || !isSupported(data)) {
    return (
      <div role="status">
        <p>Unsupported surface {data.surface_id}</p>
        <details>
          <summary>Show details</summary>
          <p>This surface could not be rendered with the supported catalog.</p>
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
