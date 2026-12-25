import * as Crypto from "expo-crypto";
import { useCallback, useEffect, useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionOptions, SessionRef, SessionsApi } from "@/data/sessions";

import { deriveComputerStatus } from "../../computers/computer-status";
import { useComputers } from "../../computers/use-computers";
import { createNewSessionDraft } from "../composer/draft-storage";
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
  const load = useCallback(
    (fromComputer: string, project?: string) =>
      sessions
        .options(fromComputer, project)
        .catch(() => "error" as const)
        .then(options => {
          const key = answerKey(fromComputer, project);
          // A failed repeat does not take away the options that the user sees.
          setAnswers(known =>
            options === "error" && known[key] ? known : { ...known, [key]: options }
          );
        }),
    [sessions]
  );
  const answerOf = (fromComputer: string | null, project?: string) =>
    fromComputer === null ? undefined : answers[answerKey(fromComputer, project)];
  const forget = (fromComputer: string, project?: string) =>
    setAnswers(known => ({ ...known, [answerKey(fromComputer, project)]: undefined }));
  return { answerOf, load, forget };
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
  const [draft] = useState(() => createNewSessionDraft(storage));
  const [prompt, setPrompt] = useState(() => draft.read());
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<NewSessionError | null>(null);

  const computers = onlineComputers(list);
  const computer = chooseComputer(computers ?? [], pickedComputer);
  const computerId = computer?.id ?? null;
  const { answerOf, load, forget } = useAnswers(sessions);

  useEffect(() => {
    if (computerId) void load(computerId);
  }, [computerId, load]);

  const computerAnswer = answerOf(computerId);
  const projects = optionList(computerAnswer, "projects");
  const project = chooseProject(projects, [
    pickedProject,
    computerId === null ? null : last.projectId(computerId),
  ]);
  const projectId = project?.id ?? null;

  useEffect(() => {
    if (computerId && projectId) void load(computerId, projectId);
  }, [computerId, load, projectId]);

  // Without a project there is nothing to start, and the global agents of the computer show.
  const agents = optionList(
    projectId === null ? computerAnswer : answerOf(computerId, projectId),
    "agents"
  );
  const agent = chooseAgent(agents, [
    pickedAgent,
    computerId && projectId ? last.agentName(computerId, projectId) : null,
  ]);
  const canStart = Boolean(computer && project && agent && prompt.trim());

  const start = useCallback(async () => {
    if (!computer || !project || !agent) return;
    setCreating(true);
    setError(null);
    await starter
      .start({
        computerId: computer.id,
        projectId: project.id,
        agentName: agent.name,
        prompt,
      })
      .then(session => {
        last.save(computer.id, { projectId: project.id, agentName: agent.name });
        // A new text can be in the store when the user opened the sheet again.
        if (draft.read() === prompt) draft.write("");
        onStarted(session);
      })
      .catch((cause: unknown) => {
        const failure = startSessionError(cause, computer.name);
        setError(failure);
        if (failure) onFailed(failure);
      })
      .finally(() => setCreating(false));
  }, [agent, computer, draft, last, onFailed, onStarted, project, prompt, starter]);

  return {
    computers,
    computerId,
    projects,
    agents,
    projectId,
    agentName: agent?.name ?? null,
    prompt,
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
      setPickedProject(id);
      // The agent stays when the next project has it too.
      if (agent) setPickedAgent(agent.name);
    },
    onSelectAgent: setPickedAgent,
    onChangePrompt: (text: string) => {
      setPrompt(text);
      draft.write(text);
    },
    onRetryOptions: () => {
      if (!computerId) return;
      const failed = projects.status === "error" ? undefined : (projectId ?? undefined);
      forget(computerId, failed);
      void load(computerId, failed);
    },
    onStart: () => void start(),
  };
}
