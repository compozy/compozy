import { describe, expect, it } from "vitest";
import { additions, copyFindings } from "../localized-copy.mjs";

const inspect = source => copyFindings("web/src/example.tsx", source);

describe("User-visible literals", () => {
  it("Should find JSX, accessible names, conditional placeholders and notifications", () => {
    const source = [
      'const editor = <button aria-label="Send message" placeholder={busy ? "Waiting" : label}>Save</button>;',
      'toast.error("Cannot open file");',
    ].join("\n");
    expect(
      inspect(source)
        .map(row => row.text)
        .sort()
    ).toEqual(["Cannot open file", "Save", "Send message", "Waiting"]);
  });

  it("Should retain technical strings, examples, names with a reason and dynamic values", () => {
    expect(
      inspect(
        'const x = <><code>Show help</code><button id="save" title={m.save()}>{user.name}</button><span title={/* i18n-keep: provider name */ "Example Inc"} /></>;'
      )
    ).toEqual([]);
    expect(copyFindings("web/src/view.stories.tsx", "const x = <p>Sample text</p>;")).toEqual([]);
  });

  it("Should reject added occurrences while accepting line moves", () => {
    const previous = inspect("const x = <p>Save</p>;");
    const current = inspect("\nconst x = <><p>Save</p><p>Save</p></>;");
    expect(additions(previous, current)).toEqual([
      { path: "web/src/example.tsx", line: 2, kind: "text", text: "Save" },
    ]);
  });
});
