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
    await writeFile(
      source,
      [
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
      ].join("\n")
    );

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
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});
