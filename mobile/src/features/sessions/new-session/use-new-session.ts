import * as Crypto from "expo-crypto";
import { useCallback, useEffect, useRef, useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionOptions, SessionRef, SessionsApi } from "@/data/sessions";

import { deriveComputerStatus } from "../../computers/computer-status";
import { useComputers } from "../../computers/use-computers";
import { createLastChoices } from "./last-choices";
import { createAttemptStorage } from "./start-attempt";
import {
  chooseAgent,
  chooseProject,
  SessionStarter,
  startSessionError,
  type NewSessionError,
} from "./start-session";

type Answer = SessionOptions | "error" | undefined;

/** Each project has its own answer, so the agents of one project never show for another one. */
const answerKey = (computerId: string, projectId?: string) =>
  JSON.stringify([computerId, projectId ?? null]);

function optionList<Key extends keyof SessionOptions>(answer: Answer, key: Key) {
  if (!answer) return { status: "loading" } as const;
  if (answer === "error") return { status: "error" } as const;
  return { status: "ready", items: answer[key] } as const;
}

export interface NewSessionOptions {
  /** The computer that the session list shows. The sheet selects it when it is online. */
  preferredComputerId: string | null;
  onStarted(session: SessionRef): void;
  /** The sheet also shows the error, but the user can close it before the start ends. */
  onFailed(error: NewSessionError): void;
}

/** The computers that answer now. Null while the account did not answer. */
function onlineComputers(list: ReturnType<typeof useComputers>["state"]) {
  if (list.status === "loading") return null;
  return (list.status === "ready" ? list.snapshots : [])
    .filter(snapshot => deriveComputerStatus(snapshot) === "online")
    .map(({ computer }) => ({ id: computer.id, name: computer.name }));
}

function chooseComputer(computers: readonly { id: string; name: string }[], picked: string | null) {
  return computers.find(({ id }) => id === picked) ?? computers[0] ?? null;
}

/** What each computer and each of its projects offers. */
function useAnswers(sessions: SessionsApi) {
  const [answers, setAnswers] = useState<Record<string, Answer>>({});
  const [projectRefresh, setProjectRefresh] = useState(0);
  const load = useCallback(
    (fromComputer: string, project?: string) => {
      let current = true;
      void sessions
        .options(fromComputer, project)
        .catch(() => "error" as const)
        .then(options => {
          if (!current) return;
          const key = answerKey(fromComputer, project);
          // A failed repeat does not take away the options that the user sees.
          setAnswers(known =>
            options === "error" && known[key] ? known : { ...known, [key]: options }
          );
        });
      return () => {
        current = false;
      };
    },
    [sessions]
  );
  const answerOf = (fromComputer: string | null, project?: string) =>
    fromComputer === null ? undefined : answers[answerKey(fromComputer, project)];
  const forget = useCallback((fromComputer: string, project?: string) => {
    setAnswers(known => ({ ...known, [answerKey(fromComputer, project)]: undefined }));
    // A missing agent or a retry can leave the same project selected.
    if (project) setProjectRefresh(count => count + 1);
  }, []);
  return { answerOf, load, forget, projectRefresh };
}

/**
 * State of the new session sheet. The computer supplies every choice. The last choices on this
 * phone are the defaults, then the defaults of the computer.
 */
export function useNewSession({ preferredComputerId, onStarted, onFailed }: NewSessionOptions) {
  const { sessions, storage } = useDataSource();
  const { state: list } = useComputers();
  const [starter] = useState(
    () => new SessionStarter(sessions, () => Crypto.randomUUID(), createAttemptStorage(storage))
  );
  const [last] = useState(() => createLastChoices(storage));
  const [pickedComputer, setPickedComputer] = useState(
    () => preferredComputerId ?? last.computerId()
  );
  const [pickedProject, setPickedProject] = useState<string | null>(null);
  const [pickedAgent, setPickedAgent] = useState<string | null>(null);
  const starting = useRef(false);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<NewSessionError | null>(null);

  const computers = onlineComputers(list);
  const computer = chooseComputer(computers ?? [], pickedComputer);
  const computerId = computer?.id ?? null;
  const { answerOf, load, forget, projectRefresh } = useAnswers(sessions);

  useEffect(() => {
    if (computerId) return load(computerId);
  }, [computerId, load]);

  const computerAnswer = answerOf(computerId);
  const projects = optionList(computerAnswer, "projects");
  const project = chooseProject(projects, [
    pickedProject,
    computerId === null ? null : last.projectId(computerId),
  ]);
  const projectId = project?.id ?? null;
  const projectAnswer = projectId === null ? undefined : answerOf(computerId, projectId);

  useEffect(() => {
    if (computerId && projectId) return load(computerId, projectId);
  }, [computerId, load, projectId, projectRefresh]);

  // Without a project there is nothing to start, and the global agents of the computer show.
  const agents = optionList(projectId === null ? computerAnswer : projectAnswer, "agents");
  const agent = chooseAgent(agents, [
    pickedAgent,
    computerId && projectId ? last.agentName(computerId, projectId) : null,
  ]);
  const canStart = Boolean(computer && project && agent);

  const start = useCallback(async () => {
    if (!computer || !project || !agent || starting.current) return;
    starting.current = true;
    setCreating(true);
    setError(null);
    await starter
      .start({
        computerId: computer.id,
        projectId: project.id,
        agentName: agent.name,
      })
      .then(session => {
        last.save(computer.id, { projectId: project.id, agentName: agent.name });
        onStarted(session);
      })
      .catch((cause: unknown) => {
        starting.current = false;
        const failure = startSessionError(cause, computer.name);
        setError(failure);
        if (failure?.kind === "choice_gone") {
          forget(computer.id);
          forget(computer.id, project.id);
          void load(computer.id);
        }
        if (failure) onFailed(failure);
      })
      .finally(() => setCreating(false));
  }, [agent, computer, forget, last, load, onFailed, onStarted, project, starter]);

  return {
    computers,
    computerId,
    projects,
    agents,
    projectId,
    agentName: agent?.name ?? null,
    creating,
    error,
    canStart,
    onSelectComputer: (id: string) => {
      // The choices of one computer mean nothing on another one.
      setPickedComputer(id);
      setPickedProject(null);
      setPickedAgent(null);
      setError(null);
    },
    onSelectProject: (id: string) => {
      setError(null);
      setPickedProject(id);
      // The agent stays when the next project has it too.
      if (agent) setPickedAgent(agent.name);
    },
    onSelectAgent: (name: string) => {
      setError(null);
      setPickedAgent(name);
    },
    onRetryOptions: () => {
      if (!computerId) return;
      forget(computerId, projectId ?? undefined);
      if (!projectId) void load(computerId);
    },
    onStart: () => void start(),
  };
}
