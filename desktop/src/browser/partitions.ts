import { app, session } from "electron";

import { BrowserSession, PartitionGrants, partitionHash } from "./browser-session";

const sessions = new WeakMap<Electron.Session, BrowserSession>();
// Relay replacement retains the Electron session. A delayed frame must not clear its successor.
interface PurgeHistory {
  running: Map<string, Promise<void>>;
  completed: Set<string>;
}
const purgeHistory = new WeakMap<BrowserSession, PurgeHistory>();
const recentPurgeLimit = 256;

function historyFor(session: BrowserSession): PurgeHistory {
  let history = purgeHistory.get(session);
  if (!history) {
    history = { running: new Map(), completed: new Set() };
    purgeHistory.set(session, history);
  }
  return history;
}

async function clearPartition(target: BrowserSession, history: PurgeHistory, id: string) {
  try {
    await target.purge(true);
    history.completed.add(id);
    if (history.completed.size > recentPurgeLimit) {
      const oldest = history.completed.values().next().value;
      if (oldest !== undefined) history.completed.delete(oldest);
    }
  } finally {
    history.running.delete(id);
  }
}

export function partitionSession(partition: string): BrowserSession {
  partitionHash(partition);
  const target = session.fromPartition(partition);
  let current = sessions.get(target);
  if (!current) {
    current = new BrowserSession(target, new PartitionGrants(app.getPath("userData"), partition));
    sessions.set(target, current);
  }
  return current;
}

/** Clears a partition one time for each purge. `started` runs before the partition closes its pages. */
export async function purgePartition(
  partition: string,
  id: string,
  started: () => void
): Promise<void> {
  const target = partitionSession(partition);
  const history = historyFor(target);
  if (history.completed.has(id)) return;
  started();
  let pending = history.running.get(id);
  if (!pending) {
    pending = clearPartition(target, history, id);
    history.running.set(id, pending);
  }
  await pending;
}
