import type { AgentAppearance } from "@compozy/client-core/identity";
import { AppState } from "react-native";

import { toComputerApiError } from "@/data/api-error";
import type { CompozyDataSource } from "@/data/data-source";
import type { SessionAgentOption, SessionsApi } from "@/data/sessions";

import { deriveComputerStatus } from "../computers/computer-status";
import type { ComputersListState } from "../computers/computers-list";
import { computersStoreFor } from "../computers/use-computers";

type Faces = ReadonlyMap<string, AgentAppearance>;

/** The reads that one computer answers at a time. A slow computer does not hold the others. */
const MAX_READS = 2;

const NO_FACES: Faces = new Map();

interface WorkspaceFaces {
  computerId: string;
  workspaceId: string;
  /**
   * `queued` waits for its turn, for its computer, or for a visible face. `due` waits for the next
   * computers update, so a computer that gives no answer is not asked in a loop.
   */
  state: "queued" | "reading" | "read" | "due";
  /** The last answer. It stays while the computer is offline. */
  faces: Faces;
  /** One for each visible face. */
  listeners: Set<() => void>;
}

/** The part of the computers store that this store follows. */
export interface ComputersSource {
  subscribe(listener: () => void): () => void;
  getSnapshot(): ComputersListState;
}

const entryKey = (computerId: string, workspaceId: string) => `${computerId}\n${workspaceId}`;

/**
 * The saved face of every visible agent, with one read for each workspace of a computer, because a
 * workspace can replace a global agent. A workspace is read when its first face shows, when its
 * computer comes online, and when the app returns to the foreground. A read that got no answer runs
 * again after the next update of the computers.
 */
export class AgentFacesStore {
  private readonly entries = new Map<string, WorkspaceFaces>();
  private online: ReadonlySet<string> = new Set();
  private watchers = 0;
  private stopListening: (() => void) | null = null;

  constructor(
    private readonly sessions: Pick<SessionsApi, "options">,
    private readonly computers: ComputersSource
  ) {}

  /** Follows the faces of one workspace while one of them shows. */
  watch(computerId: string, workspaceId: string, listener: () => void): () => void {
    const { listeners } = this.entry(computerId, workspaceId);
    listeners.add(listener);
    this.watchers += 1;
    if (this.watchers === 1) this.start();
    else this.readNext();
    return () => {
      if (!listeners.delete(listener)) return;
      this.watchers -= 1;
      if (this.watchers === 0) this.stop();
    };
  }

  /**
   * The saved appearance, or null when the phone does not know one. An unchanged appearance keeps
   * its object, so a read renders only the faces that changed.
   */
  appearance(computerId: string, workspaceId: string, agentName: string): AgentAppearance | null {
    return this.entries.get(entryKey(computerId, workspaceId))?.faces.get(agentName) ?? null;
  }

  private entry(computerId: string, workspaceId: string): WorkspaceFaces {
    const key = entryKey(computerId, workspaceId);
    const known = this.entries.get(key);
    if (known) return known;
    const entry: WorkspaceFaces = {
      computerId,
      workspaceId,
      state: "queued",
      faces: NO_FACES,
      listeners: new Set(),
    };
    this.entries.set(key, entry);
    return entry;
  }

  private start() {
    // Nobody followed the computers while no face showed.
    this.expire();
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") this.expire();
    });
    const stopComputers = this.computers.subscribe(this.sync);
    this.stopListening = () => {
      appState.remove();
      stopComputers();
    };
    this.sync();
  }

  /** The answers stay, so a list that was empty for a moment shows its faces at once. */
  private stop() {
    this.stopListening?.();
    this.stopListening = null;
  }

  private expire() {
    for (const entry of this.entries.values()) if (entry.state === "read") entry.state = "due";
  }

  private sync = () => {
    const state = this.computers.getSnapshot();
    if (state.status !== "ready") return;
    const known = new Set(state.snapshots.map(({ computer }) => computer.id));
    const before = this.online;
    this.online = new Set(
      state.snapshots
        .filter(snapshot => deriveComputerStatus(snapshot) === "online")
        .map(({ computer }) => computer.id)
    );
    for (const [key, entry] of [...this.entries]) {
      const { computerId } = entry;
      if (!known.has(computerId)) this.forget(key, entry);
      else if (entry.state === "due") entry.state = "queued";
      else if (entry.state === "read" && this.online.has(computerId) && !before.has(computerId)) {
        entry.state = "queued";
      }
    }
    this.readNext();
  };

  /** The faces of another account go away with its computers. A late answer finds a new entry. */
  private forget(key: string, entry: WorkspaceFaces) {
    if (entry.listeners.size === 0) {
      this.entries.delete(key);
      return;
    }
    this.entries.set(key, { ...entry, state: "queued", faces: NO_FACES });
    if (entry.faces.size > 0) notify(entry);
  }

  private readNext() {
    const reads = new Map<string, number>();
    for (const { computerId, state } of this.entries.values()) {
      if (state === "reading") reads.set(computerId, (reads.get(computerId) ?? 0) + 1);
    }
    for (const entry of this.entries.values()) {
      const { computerId, state, listeners } = entry;
      const running = reads.get(computerId) ?? 0;
      if (state !== "queued" || listeners.size === 0) continue;
      if (!this.online.has(computerId) || running >= MAX_READS) continue;
      reads.set(computerId, running + 1);
      void this.read(entry);
    }
  }

  private async read(entry: WorkspaceFaces): Promise<void> {
    const { computerId, workspaceId } = entry;
    entry.state = "reading";
    try {
      const { agents } = await this.sessions.options(computerId, workspaceId);
      entry.state = "read";
      if (this.entries.get(entryKey(computerId, workspaceId)) !== entry) return;
      entry.faces = savedFaces(agents, entry.faces);
      notify(entry);
    } catch (error) {
      // A refusal does not change with a repeat. The next connection asks again.
      entry.state = toComputerApiError(error).status === 0 ? "due" : "read";
    } finally {
      this.readNext();
    }
  }
}

function notify({ listeners }: WorkspaceFaces) {
  for (const listener of [...listeners]) listener();
}

function savedFaces(agents: readonly SessionAgentOption[], before: Faces): Faces {
  const faces = new Map<string, AgentAppearance>();
  for (const { name, appearance } of agents) {
    if (!appearance) continue;
    const known = before.get(name);
    faces.set(name, known && sameAppearance(known, appearance) ? known : appearance);
  }
  return faces;
}

/** `parseAgentAppearance` always writes the fields in one order. */
function sameAppearance(a: AgentAppearance, b: AgentAppearance): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

const stores = new WeakMap<SessionsApi, AgentFacesStore>();

/** Every screen of a data source shares one store. */
export function agentFacesStoreFor({
  sessions,
  computers,
}: Pick<CompozyDataSource, "sessions" | "computers">): AgentFacesStore {
  const store = stores.get(sessions) ?? new AgentFacesStore(sessions, computersStoreFor(computers));
  stores.set(sessions, store);
  return store;
}
