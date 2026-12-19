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

  it("Should detect uppercase actions, hyphenated labels and interpolated placeholders", () => {
    const source = [
      'const a = <button title="Sign-in">SAVE</button>;',
      "const b = <Input aria-placeholder={`Search ${scope}`} placeholder={`${count} results`} />;",
      'const c = <span>{`Hello ${user.name}${busy ? " (busy)" : ""}`}</span>;',
      'const d = <span>{"Owner: " + user.name}</span>;',
    ].join("\n");
    expect(
      inspect(source)
        .map(row => row.text)
        .sort()
    ).toEqual(["SAVE", "Sign-in", "Search", "results", "Hello", "(busy)", "Owner:"].sort());
  });

  it("Should detect toast options and static navigation descriptors", () => {
    const source = [
      "toast.error(m.failed(), { description: `Retry in ${delay} seconds` });",
      'toast({ title: "Deleted", description: "File removed" });',
      'const items = [{ href: "/home", label: "Home" }, { id: "history", title: "Recent chats" }];',
    ].join("\n");
    expect(
      inspect(source)
        .map(row => row.text)
        .sort()
    ).toEqual(["Retry in", "seconds", "Deleted", "File removed", "Home", "Recent chats"].sort());
  });

  it("Should preserve protocol values, paths, internal IDs and user content", () => {
    const source = [
      'const item = { id: "Sign-in", href: "/workspaces/new", label: user.name, title: m.title() };',
      'const x = <><button data-testid="SAVE" title="MCP">{user.text}</button><p>JSON-RPC</p></>;',
      'const y = <span title="compozy__tool_search">{`${user.name}`}</span>;',
      "toast.error(response.error, { description: response.message });",
      'const path = <span title="/tmp/project-ref">{"/users/example/workspace"}</span>;',
    ].join("\n");
    expect(inspect(source)).toEqual([]);
  });

  it("Should reject added occurrences while accepting line moves", () => {
    const previous = inspect("const x = <p>Save</p>;");
    const current = inspect("\nconst x = <><p>Save</p><p>Save</p></>;");
    expect(additions(previous, current)).toEqual([
      { path: "web/src/example.tsx", line: 2, kind: "text", text: "Save" },
    ]);
  });
});
