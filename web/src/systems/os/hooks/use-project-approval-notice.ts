import { useEffect, useSyncExternalStore } from "react";
import { useProjectDeclarations } from "@/systems/settings/hooks/use-project-declarations";

const changed = new EventTarget();
const fallback = new Map<string, string>();

function subscribe(listener: () => void) {
  changed.addEventListener("change", listener);
  window.addEventListener("storage", listener);
  return () => {
    changed.removeEventListener("change", listener);
    window.removeEventListener("storage", listener);
  };
}

function read(key: string) {
  try {
    return fallback.get(key) ?? localStorage.getItem(key);
  } catch {
    return fallback.get(key) ?? null;
  }
}

function remember(key: string, value: string | null) {
  try {
    fallback.delete(key);
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    if (value === null) fallback.delete(key);
    else fallback.set(key, value);
  }
  changed.dispatchEvent(new Event("change"));
}

export function useProjectApprovalNotice() {
  const { computerId, workspaceId, profile, project, data, error } = useProjectDeclarations();
  const key = "compozy.project-approval." + JSON.stringify([computerId, workspaceId, profile]);
  const waiting = data?.filter(item => item.state === "waiting");
  const signature =
    waiting && JSON.stringify(waiting.map(item => JSON.stringify([item.id, item.digest])).sort());
  const dismissed = useSyncExternalStore(
    subscribe,
    () => read(key),
    () => null
  );
  // Forget a previous dismissal even when the new set is empty. A later revocation needs a notice again.
  useEffect(() => {
    if (!error && signature && dismissed && signature !== dismissed && read(key) === dismissed)
      remember(key, null);
  }, [key, signature, dismissed, error]);
  if (!project || error || !signature || !waiting?.length || signature === dismissed) return null;
  return { project, count: waiting.length, dismiss: () => remember(key, signature) };
}
