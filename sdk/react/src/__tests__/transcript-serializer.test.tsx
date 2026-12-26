import type { ViewFrame } from "@compozy/extension-sdk";
import { describe, expect, it, vi } from "vitest";

import { useComponentProps } from "../hooks/use-component-props.js";
import { ComponentPropsContext } from "../transcript/component-props-context.js";
import { TRANSCRIPT_FRAME_FORMAT } from "../transcript/frame-format.js";
import { Action, Actions, Card, Progress, Text } from "../transcript/host-components.js";
import { renderTranscriptSnapshot } from "../transcript/snapshot.js";
import { ViewRenderer } from "../view-renderer.js";

describe("transcript serializer", () => {
  it("serializes a live card with one registered handler action [UT-036]", async () => {
    const rerun = vi.fn();
    const renderer = createRenderer();

    const frame = renderer.open(
      <Card title="CI #1">
        <Progress value={0.5} />
        <Actions>
          <Action onAction={rerun} title="Re-run" />
        </Actions>
      </Card>
    );

    const handler = frame.handlers[0];
    expect(frame.handlers).toEqual([expect.stringMatching(/^handler_/)]);
    expect(frame.payload).toBeUndefined();
    expect(frame.block).toEqual({
      block: "v1",
      root: {
        type: "card",
        props: { title: "CI #1" },
        children: [
          { type: "progress", props: { value: 0.5 } },
          {
            type: "actions",
            props: {
              items: [{ id: "action_1", title: "Re-run", kind: "handler", handler }],
            },
          },
        ],
      },
    });
    await renderer.event(handler!, [], 1, 1, new AbortController().signal);
    expect(rerun).toHaveBeenCalledTimes(1);
    renderer.close();
  });

  it("reports a failed component to the caller and still renders another snapshot", () => {
    function Broken(): never {
      throw new Error("broken card");
    }
    expect(() => renderTranscriptSnapshot(<Broken />)).toThrow("broken card");
    expect(
      renderTranscriptSnapshot(
        <Card title="Still here">
          <Text>ok</Text>
        </Card>
      ).root.type
    ).toBe("card");
  });

  it("renders the snapshot from component props and leaves handler actions out", () => {
    const block = renderTranscriptSnapshot(
      <ComponentPropsContext value={{ run_id: "42" }}>
        <RunCard />
      </ComponentPropsContext>
    );

    expect(block).toEqual({
      block: "v1",
      root: {
        type: "card",
        props: { title: "Run 42" },
        children: [
          { type: "text", props: { content: "2/4 jobs", tone: "muted" } },
          {
            type: "actions",
            props: {
              items: [
                {
                  id: "action_2",
                  title: "Open run",
                  kind: "url",
                  url: "https://ci.example/runs/42",
                },
              ],
            },
          },
        ],
      },
    });
  });

  it("gives a declarative action the same default id in the snapshot and in a live frame", () => {
    const tree = (
      <Card title="Run 7">
        <Actions>
          <Action onAction={noop} title="Re-run" />
          <Action.Open title="Open run" url="https://ci.example/runs/7" />
        </Actions>
      </Card>
    );
    const renderer = createRenderer();

    const frame = renderer.open(tree);
    const snapshot = renderTranscriptSnapshot(tree);

    expect(actionIds(frame.block)).toEqual({ "Re-run": "action_1", "Open run": "action_2" });
    expect(actionIds(snapshot)).toEqual({ "Open run": "action_2" });
    renderer.close();
  });
});

/** The action ids of a single-card block, keyed by action title. */
function actionIds(block: unknown): Record<string, string> {
  const root = block as { root: { children?: { type: string; props: { items?: unknown[] } }[] } };
  const ids: Record<string, string> = {};
  for (const child of root.root.children ?? []) {
    if (child.type !== "actions") continue;
    for (const item of (child.props.items ?? []) as { id: string; title: string }[]) {
      ids[item.title] = item.id;
    }
  }
  return ids;
}

function RunCard() {
  const { run_id } = useComponentProps<{ run_id: string }>();
  return (
    <Card title={`Run ${run_id}`}>
      <Text tone="muted">{`${2}/${4} jobs`}</Text>
      <Actions>
        <Action onAction={noop} title="Re-run" />
        <Action.Open title="Open run" url={`https://ci.example/runs/${run_id}`} />
      </Actions>
    </Card>
  );
}

function noop(): void {}

function createRenderer(): ViewRenderer {
  return new ViewRenderer({
    viewSession: "vs_1",
    viewID: "ci_run",
    signal: new AbortController().signal,
    format: TRANSCRIPT_FRAME_FORMAT,
    publish: (_frame: ViewFrame) => undefined,
    scheduleFrame: () => undefined,
  });
}
