// The live fixture of the transcript components browser suite (E2E-004). `get_run` binds the
// live `run` component. A live session pushes progress frames until the card reaches 5/10, and
// its "Pause updates" handler never answers inside the acknowledgement budget, so three clicks
// break the circuit.
import { Extension } from "__SDK_ROOT__/index.ts";
import { actions, card, progress } from "__SDK_ROOT__/transcript/index.ts";
import { registerViewProvider } from "__SDK_ROOT__/view-provider.ts";

const TOTAL_JOBS = 10;
const LAST_PUSHED_JOB = 5;
const PUSH_INTERVAL_MS = 400;
const HANDLER_DELAY_MS = 10_000;
const PAUSE_HANDLER = "handler_1";

type RunProps = { run_id?: string };

const extension = new Extension({
  name: "fixture",
  version: "0.1.0",
  description: "Live transcript components browser fixture",
  capabilities: { provides: ["view.provider"] },
  permissions: { requires: ["view/patch"] },
  subprocess: { command: "node", args: ["index.cjs"] },
  resources: {
    transcript: {
      components: [
        {
          id: "run",
          name: "Run",
          title: "Fixture run",
          live: true,
          description: "A CI run with its job progress",
          args: ["run_id"],
          props_schema: { type: "object", properties: { run_id: { type: "string" } } },
        },
      ],
    },
  },
});

function runProgress(done: number) {
  return progress({ value: done / TOTAL_JOBS, label: `${done}/${TOTAL_JOBS} jobs` });
}

function runTitle(props: RunProps): string {
  return `Fixture run ${props.run_id ?? "unknown"}`;
}

extension.tool(
  "get_run",
  {
    description: "Fetch a CI run",
    readOnly: true,
    inputSchema: { type: "object", properties: {} },
    resultComponent: "run",
  },
  () => ({
    content: [{ type: "text" as const, text: "run started" }],
    structured: { run_id: "42" },
    truncated: false,
    bytes: 0,
    duration_ms: 0,
  })
);

extension.component<RunProps>("run", props => card({ title: runTitle(props) }, [runProgress(0)]));

interface LiveRun {
  done: number;
  revision: number;
  timer: ReturnType<typeof setInterval> | undefined;
}

const runs = new Map<string, LiveRun>();

function stopPushing(run: LiveRun | undefined): void {
  if (run?.timer !== undefined) clearInterval(run.timer);
  if (run) run.timer = undefined;
}

registerViewProvider(extension, {
  open: (context, request) => {
    const title = runTitle((request.props ?? {}) as RunProps);
    const run: LiveRun = { done: 1, revision: 1, timer: undefined };
    runs.set(request.view_session, run);
    run.timer = setInterval(() => {
      if (run.done >= LAST_PUSHED_JOB) {
        stopPushing(run);
        return;
      }
      const from = `vr_${run.revision}`;
      run.done += 1;
      run.revision += 1;
      const to = `vr_${run.revision}`;
      void context.host
        .request("view/patch", {
          view_session: request.view_session,
          revision: to,
          generation: 0,
          patch: {
            view_id: request.view,
            from,
            to,
            ops: [{ op: "replace", path: "/root/children/0", value: runProgress(run.done) }],
          },
          handlers: [PAUSE_HANDLER],
        })
        .catch(() => stopPushing(run));
    }, PUSH_INTERVAL_MS);
    return {
      view_session: request.view_session,
      revision: "vr_1",
      generation: 0,
      block: {
        block: "v1",
        root: card({ title }, [
          runProgress(run.done),
          actions([
            { id: "pause", title: "Pause updates", kind: "handler", handler: PAUSE_HANDLER },
          ]),
        ]),
      },
      handlers: [PAUSE_HANDLER],
    };
  },
  event: async (_context, request) => {
    stopPushing(runs.get(request.view_session));
    // Answer long after the 3 s acknowledgement budget, so every click counts as a miss.
    await new Promise(resolve => setTimeout(resolve, HANDLER_DELAY_MS));
  },
  close: (_context, request) => {
    stopPushing(runs.get(request.view_session));
    runs.delete(request.view_session);
  },
});

void extension.start();
