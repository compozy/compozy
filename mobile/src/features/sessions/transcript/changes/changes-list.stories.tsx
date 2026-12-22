import type { Meta, StoryObj } from "@storybook/react-native";
import { useEffect, useState, useSyncExternalStore } from "react";

import { ComputerApiError } from "@/data/api-error";
import { fixtureChangePatches, fixtureSessionChanges } from "@/data/fixture-session-details";
import type { SessionChangePatch, SessionChanges } from "@/data/session-actions";
import { StackScreenFrame } from "@/gallery/screen-frames";

import { ChangesList } from "./changes-list";
import { ChangesReader } from "./changes-reader";

const SESSION = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_spei" };
const REFUND = "services/payments/refund_mx.go";
const NO_ANSWER = new ComputerApiError({ status: 0 });

interface Args {
  /** The answer of the computer. An error is a failed read, and null is a read without an answer. */
  changes: SessionChanges | Error | null;
  patches: readonly SessionChangePatch[] | Error | null;
  /** Files that are open from the start. */
  open: readonly string[];
  /** The first read works, and the next ones fail. */
  refreshFails: boolean;
}

function answer<Value>(value: Value | Error | null): Promise<Value> {
  if (value === null) return new Promise(() => undefined);
  return value instanceof Error ? Promise.reject(value) : Promise.resolve(value);
}

/** The screen over a computer in memory. */
function Changes({ changes, patches, open, refreshFails }: Args) {
  const [reader] = useState(() => {
    let reads = 0;
    return new ChangesReader(SESSION, {
      changes: () => {
        reads += 1;
        return refreshFails && reads > 1 ? Promise.reject(NO_ANSWER) : answer(changes);
      },
      changePatches: async (_ref, _revision, files) => {
        const paths = new Set(files.map(({ path }) => path));
        return (await answer(patches)).filter(({ path }) => paths.has(path));
      },
    });
  });
  const state = useSyncExternalStore(reader.subscribe, reader.getSnapshot);

  useEffect(() => {
    void reader.refresh().then(() => {
      for (const path of open) if (!reader.getSnapshot().open.has(path)) reader.toggle(path);
      if (refreshFails) void reader.refresh();
    });
  }, [reader, open, refreshFails]);

  return (
    <StackScreenFrame title="Changes" back="Session">
      <ChangesList
        state={state}
        onRefresh={() => void reader.refresh()}
        onToggle={reader.toggle}
        onRetryDiff={reader.retryDiff}
      />
    </StackScreenFrame>
  );
}

const file = (path: string, status: string, more: object = {}) => ({
  path,
  status,
  additions: 4,
  deletions: 0,
  fingerprint: `fp:${path}`,
  ...more,
});

/** One file of every status, and every reason to show no lines. */
const EVERY_STATUS: SessionChanges = {
  ...fixtureSessionChanges,
  scope: "uncommitted",
  totals: { files: 9, additions: 4_218, deletions: 1_207, partial: true },
  files: [
    ...fixtureSessionChanges.files,
    file("services/payments/partial_refund_policy.go", "added", { additions: 64 }),
    file("services/payments/refund_legacy.go", "deleted", { additions: 0, deletions: 212 }),
    file("internal/partners/import.go", "conflicted", { additions: 12, deletions: 9 }),
    file("bun.lock", "modified", { additions: 4_120, deletions: 984, generated: true }),
    file("docs/assets/refund-flow.png", "untracked", { additions: 0, binary: true }),
    file("scripts/reindex.sh", "type_changed", { additions: 0 }),
  ],
};

const EVERY_PATCH: SessionChangePatch[] = [
  ...fixtureChangePatches,
  { path: "bun.lock", fingerprint: "fp:bun.lock", too_large: true },
  { path: "scripts/reindex.sh", fingerprint: "fp:scripts/reindex.sh", patch: "" },
];

const meta = {
  title: "Screens/Session changes",
  component: Changes,
  args: {
    changes: fixtureSessionChanges,
    patches: fixtureChangePatches,
    open: [],
    refreshFails: false,
  },
  parameters: { gallery: "screen" },
} satisfies Meta<typeof Changes>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Files: Story = {};

export const FileOpen: Story = { args: { open: [REFUND] } };

/** Every status, generated and secret files, and totals that are a lower bound. */
export const EveryStatus: Story = {
  args: {
    changes: EVERY_STATUS,
    patches: EVERY_PATCH,
    open: [".env.local", "bun.lock", "docs/assets/refund-flow.png", "scripts/reindex.sh"],
  },
};

export const ManyFiles: Story = {
  args: {
    changes: {
      ...fixtureSessionChanges,
      truncated: true,
      totals: { files: 2_480, additions: 38_112, deletions: 12_004 },
      files: Array.from({ length: 400 }, (_, index) =>
        file(`services/partners/generated/client/partner_${index + 1}/refund_events.go`, "modified")
      ),
    },
  },
};

export const LoadingFile: Story = { args: { patches: null, open: [REFUND] } };

export const FileFailed: Story = { args: { patches: NO_ANSWER, open: [REFUND] } };

export const RefreshFailed: Story = { args: { refreshFails: true } };

export const NoChanges: Story = {
  args: {
    changes: {
      ...fixtureSessionChanges,
      files: [],
      totals: { files: 0, additions: 0, deletions: 0 },
    },
  },
};

export const Loading: Story = { args: { changes: null } };

export const NotAGitRepository: Story = {
  args: { changes: new ComputerApiError({ status: 409, code: "not_a_git_repository" }) },
};

export const ComputerDoesNotAnswer: Story = { args: { changes: NO_ANSWER } };
