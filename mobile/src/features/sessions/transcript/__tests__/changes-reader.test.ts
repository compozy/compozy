import { ComputerApiError, SUSPENDED_CODE } from "@/data/api-error";
import { fixtureSessionChanges } from "@/data/fixture-session-details";
import type { SessionChangeFile, SessionChanges } from "@/data/session-actions";

import { ChangesReader } from "../changes/changes-reader";

const REF = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_spei" };
const STALE = new ComputerApiError({ status: 409, code: "changes_stale" });

const file = (path: string, version = 1, more: Partial<SessionChangeFile> = {}) => ({
  path,
  status: "modified",
  additions: 1,
  deletions: 0,
  fingerprint: `${path}@${version}`,
  ...more,
});

const listOf = (revision: string, ...files: SessionChangeFile[]): SessionChanges => ({
  ...fixtureSessionChanges,
  revision,
  files,
});

/** Lets every answer of the computer arrive. */
const settle = () => new Promise(resolve => setTimeout(resolve, 0));

/** A computer with a working copy that the test changes. */
async function setup(first: SessionChanges) {
  const computer = {
    changes: first,
    failure: null as ComputerApiError | null,
    patchFailure: null as ComputerApiError | null,
    /** The working copy moves after each read of the list. */
    busy: false,
    listReads: 0,
    patchReads: [] as string[],
  };
  const reader = new ChangesReader(REF, {
    async changes() {
      computer.listReads += 1;
      if (computer.failure) throw computer.failure;
      return computer.changes;
    },
    async changePatches(_ref, revision, files) {
      computer.patchReads.push(...files.map(({ path }) => path));
      if (computer.patchFailure) throw computer.patchFailure;
      if (computer.busy || revision !== computer.changes.revision) throw STALE;
      return files.map(({ path }) => {
        const { fingerprint } = computer.changes.files.find(item => item.path === path)!;
        return { path, fingerprint, patch: `patch of ${fingerprint}` };
      });
    },
  });
  await reader.refresh();
  const diff = (path: string) => reader.getSnapshot().diffs.get(path);
  return { computer, reader, diff };
}

describe("ChangesReader", () => {
  it("loads the diff of a file when the user opens it, and only once", async () => {
    const { computer, reader, diff } = await setup(listOf("r1", file("a.go"), file("b.go")));
    expect(computer.patchReads).toEqual([]);

    reader.toggle("a.go");
    await settle();
    reader.toggle("a.go");
    reader.toggle("a.go");
    await settle();

    expect(computer.patchReads).toEqual(["a.go"]);
    expect(diff("a.go")).toMatchObject({ status: "ready", patch: { patch: "patch of a.go@1" } });
  });

  it("never asks for the content of a sensitive or binary file", async () => {
    const { computer, reader } = await setup(
      listOf("r1", file(".env", 1, { sensitive: true }), file("logo.png", 1, { binary: true }))
    );

    reader.toggle(".env");
    reader.toggle("logo.png");
    await settle();

    expect(computer.patchReads).toEqual([]);
  });

  it("reads the list again when the working copy moved, and keeps the open files", async () => {
    const { computer, reader, diff } = await setup(
      listOf("r1", file("a.go"), file("gone.go"), file("b.go"))
    );
    reader.toggle("gone.go");
    await settle();
    computer.changes = listOf("r2", file("a.go", 2), file("b.go"));

    reader.toggle("a.go");
    await settle();

    const { changes, open } = reader.getSnapshot();
    expect(computer.listReads).toBe(2);
    expect(changes?.revision).toBe("r2");
    expect([...open]).toEqual(["a.go"]);
    expect(diff("a.go")).toMatchObject({ status: "ready", patch: { patch: "patch of a.go@2" } });
  });

  it("stops after the second change in a row, and a retry loads the diff", async () => {
    const { computer, reader, diff } = await setup(listOf("r1", file("a.go")));
    computer.busy = true;

    reader.toggle("a.go");
    await settle();
    expect(computer.listReads).toBe(2);
    expect(diff("a.go")?.status).toBe("failed");

    computer.busy = false;
    reader.retryDiff("a.go");
    await settle();
    expect(diff("a.go")?.status).toBe("ready");
  });

  it("keeps the diffs that did not change after a refresh, and reads the others", async () => {
    const { computer, reader, diff } = await setup(listOf("r1", file("a.go"), file("b.go")));
    reader.toggle("a.go");
    reader.toggle("b.go");
    await settle();
    computer.patchReads = [];
    computer.changes = listOf("r2", file("a.go"), file("b.go", 2));

    await reader.refresh();
    await settle();

    expect(computer.patchReads).toEqual(["b.go"]);
    expect(diff("b.go")).toMatchObject({ status: "ready", patch: { patch: "patch of b.go@2" } });
  });

  it("keeps the list on the screen when a refresh fails", async () => {
    const { computer, reader } = await setup(listOf("r1", file("a.go")));
    computer.failure = new ComputerApiError({ status: 0 });

    await reader.refresh();
    expect(reader.getSnapshot()).toMatchObject({
      status: "ready",
      changes: { revision: "r1" },
      failure: computer.failure,
    });

    computer.failure = null;
    await reader.refresh();
    expect(reader.getSnapshot().failure).toBeNull();
  });

  it("keeps an open diff loading while the app is away, and reads it after the return", async () => {
    const { computer, reader, diff } = await setup(listOf("r1", file("a.go")));
    const suspended = new ComputerApiError({ status: 0, code: SUSPENDED_CODE });
    computer.patchFailure = suspended;
    reader.toggle("a.go");
    await settle();
    expect(diff("a.go")?.status).toBe("loading");

    computer.failure = suspended;
    await reader.refresh();
    expect(diff("a.go")?.status).toBe("loading");

    computer.failure = null;
    computer.patchFailure = null;
    await reader.refresh();
    await settle();
    expect(diff("a.go")).toMatchObject({ status: "ready", patch: { patch: "patch of a.go@1" } });
  });

  it.each([
    ["not_a_git_repository", 409, "not-git"],
    ["session_not_found", 404, "failed"],
    // The app left the screen. Its return reads again, so this is not a failure.
    [SUSPENDED_CODE, 0, "loading"],
  ])("maps a first read that ends with %s", async (code, status, expected) => {
    const reader = new ChangesReader(REF, {
      changes: () => Promise.reject(new ComputerApiError({ status, code })),
      changePatches: async () => [],
    });

    await reader.refresh();

    expect(reader.getSnapshot().status).toBe(expected);
  });
});
