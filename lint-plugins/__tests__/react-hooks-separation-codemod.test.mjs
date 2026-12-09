// Suite: React hooks separation codemod
// Invariant: Extracting a co-located hook preserves the component and its public exports.
// Boundary IN: The codemod CLI, Oxlint import fixes and Oxfmt on temporary files.

import { execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, it } from "vitest";

const CODEMOD = fileURLToPath(new URL("../react-hooks-separation-codemod.mjs", import.meta.url));

it("Should extract a co-located hook, preserve its export and clean only touched imports", async () => {
  const root = await mkdtemp(join(tmpdir(), "compozy-hooks-codemod-"));
  try {
    const source = join(root, "web/src/components/counter.tsx");
    const hookPath = join(root, "web/src/hooks/use-counter.ts");
    const untouchedPath = join(root, "web/src/components/labels.ts");
    const untouchedSource =
      'import { unused } from "other-module";\nexport const label = "Count";\n';
    await mkdir(dirname(source), { recursive: true });
    await writeFile(untouchedPath, untouchedSource);
    const original = [
      '"use client";',
      'import { useState } from "react";',
      'import { label } from "./labels";',
      'import { unused } from "other-module";',
      "",
      "type Count = number;",
      "export const useCounter = (initial: Count) => {",
      "  const unchanged = label;",
      "  return useState(initial + label.length);",
      "};",
      "",
      "export function Counter() {",
      "  const [count] = useCounter(0);",
      "  return <span>{count}</span>;",
      "}",
      "",
    ].join("\n");
    await writeFile(source, original);

    const output = execFileSync(process.execPath, [CODEMOD, "--write", "--path", dirname(source)], {
      encoding: "utf8",
    });
    const component = await readFile(source, "utf8");
    const hook = await readFile(hookPath, "utf8");

    expect(output).toContain("Transformed 1 file(s), created 1 new hook file(s)");
    expect(component).toMatch(/^"use client";/);
    expect(component).toContain('import { useCounter } from "../hooks/use-counter";');
    expect(component).toContain('export { useCounter } from "../hooks/use-counter";');
    expect(component).toContain("const [count] = useCounter(0);");
    expect(component).not.toMatch(/useState|labels|other-module|const useCounter/);
    expect(hook).toContain('import { useState } from "react";');
    expect(hook).toContain('import { label } from "../components/labels";');
    expect(hook).toContain("type Count = number;");
    expect(hook).toContain("export const useCounter = (initial: Count) => {");
    expect(hook).toContain("const unchanged = label;");
    expect(hook).not.toContain("other-module");
    expect(await readFile(untouchedPath, "utf8")).toBe(untouchedSource);

    await writeFile(source, original);
    const retry = execFileSync(process.execPath, [CODEMOD, "--write", source], {
      encoding: "utf8",
    });
    expect(retry).toContain("Transformed 1 file(s), created 0 new hook file(s)");
    expect(await readFile(source, "utf8")).toBe(component);
    expect(await readFile(hookPath, "utf8")).toBe(hook);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it("Should preserve JSX bindings and relative specifiers when moving a hook", async () => {
  const root = await mkdtemp(join(tmpdir(), "compozy-hooks-jsx-"));
  try {
    const source = join(root, "components", "badge.tsx");
    await mkdir(dirname(source));
    await writeFile(
      source,
      [
        'import { text } from "../hooks/.shared";',
        'import { suffix } from "./messages/";',
        'const specifier = "other-module";',
        'const ready = "outside the hook";',
        "const _Badge = ({ label }: { label: string }) => <span>{label}</span>;",
        "",
        "export function useBadge() {",
        "  enum Status { ready = 1 }",
        "  void import(specifier);",
        "  return <_Badge label={text + suffix + Status.ready} />;",
        "}",
        "",
        "export function Badge() { return useBadge(); }",
        "",
      ].join("\n")
    );

    execFileSync(process.execPath, [CODEMOD, "--write", source]);
    const hook = await readFile(join(root, "hooks", "use-badge.tsx"), "utf8");
    expect(hook).toContain('import { text } from "./.shared";');
    expect(hook).toContain('import { suffix } from "../components/messages/";');
    expect(hook).toContain("import { _Badge, specifier }");
    expect(hook).toContain("void import(specifier);");
    expect(hook).toContain("<_Badge label=");
    expect(await readFile(source, "utf8")).toContain('const ready = "outside the hook";');
    expect(await readFile(source, "utf8")).not.toContain("export const ready");
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it("Should skip overloads and transitive dependents of a conflicting hook destination", async () => {
  const root = await mkdtemp(join(tmpdir(), "compozy-hooks-collision-"));
  try {
    const source = join(root, "components", "counter.tsx");
    const occupied = join(root, "hooks", "use-leaf.ts");
    const original = [
      "export function useOverloaded(value: string): string;",
      "export function useOverloaded(value: number): number;",
      "export function useOverloaded(value: string | number) { return value; }",
      "",
      "function useLeaf() { return 1; }",
      "function useBranch() { return useLeaf(); }",
      "function useRoot() { return useBranch(); }",
      "export function Counter() { return <span>{useRoot()}</span>; }",
      "",
    ].join("\n");
    const occupiedSource = "export function useLeaf() { return 2; }\n";
    await mkdir(dirname(source));
    await mkdir(dirname(occupied));
    await writeFile(source, original);
    await writeFile(occupied, occupiedSource);

    const output = execFileSync(process.execPath, [CODEMOD, "--write", source], {
      encoding: "utf8",
    });
    expect(output).toContain("Transformed 0 file(s), created 0 new hook file(s)");
    expect(await readFile(source, "utf8")).toBe(original);
    expect(await readFile(occupied, "utf8")).toBe(occupiedSource);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it("Should leave earlier components intact when a later file cannot be parsed", async () => {
  const root = await mkdtemp(join(tmpdir(), "compozy-hooks-invalid-"));
  try {
    const components = join(root, "components");
    const source = join(components, "counter.tsx");
    const original =
      "function useCounter() { return 0; }\nexport function Counter() { return useCounter(); }\n";
    await mkdir(components);
    await writeFile(source, original);
    await writeFile(join(components, "unfinished.ts"), "export function unfinished(");

    expect(() => execFileSync(process.execPath, [CODEMOD, "--write", components])).toThrow(
      /Cannot parse .*unfinished\.ts/
    );
    expect(await readFile(source, "utf8")).toBe(original);
    await expect(readFile(join(root, "hooks", "use-counter.ts"), "utf8")).rejects.toMatchObject({
      code: "ENOENT",
    });
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
