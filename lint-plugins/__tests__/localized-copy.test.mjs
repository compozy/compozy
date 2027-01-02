import { localeFindings, projectFindings } from "../reactive-locale.mjs";
import { describe, expect, it } from "vitest";
import { messageUsage } from "../message-usage.mjs";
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

  it("Should inspect notification messages and only the fallback arguments of error helpers", () => {
    const source = [
      'notifyUser({ message: failed ? "Upload failed" : copy.done(), tone: "info" });',
      'normalizeError("Transport detail", "Cannot send input");',
      'defaultApiErrorMessage("Cannot start session", response, "Daemon detail");',
      'notifyUser({ "message": payload.message });',
      "normalizeError(error, copy.failed());",
      "defaultApiErrorMessage(fallback, response, error);",
      'function kind() { return "trigger"; }',
      'const payload = { message: "Transport detail" };',
    ].join("\n");
    expect(inspect(source).map(row => row.text)).toEqual([
      "Upload failed",
      "Cannot send input",
      "Cannot start session",
    ]);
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

  it("Should find the text of React Native props, screen options and alerts", () => {
    const source = [
      'const a = <Pressable accessibilityLabel="Close" accessibilityHint={open ? "Hides it" : hint}><Text>Done</Text></Pressable>;',
      'const b = <Stack.Screen options={{ title: "Request", headerBackTitle: "Session", animation: "fade", headerSearchBarOptions: { placeholder: "Search", cancelButtonText: "Cancel" } }} />;',
      'const c = { accessibilityLabel: "Open menu", testID: "open-menu", text: "string" };',
      'Alert.alert("Stop?", `It stops ${name}`, [{ text: "Keep", style: "cancel" }, { text: m.stop() }]);',
    ].join("\n");
    expect(
      copyFindings("mobile/src/app/request.tsx", source)
        .map(row => row.text)
        .sort()
    ).toEqual(
      [
        "Close",
        "Hides it",
        "Done",
        "Request",
        "Session",
        "Search",
        "Cancel",
        "Open menu",
        "Stop?",
        "It stops",
        "Keep",
      ].sort()
    );
  });

  it("Should skip only the sample data and the gallery of the phone", () => {
    const source = "const x = <Text>Sample text</Text>;";
    for (const file of [
      "data/fixture-sessions.tsx",
      "data/needs-you-fixtures.tsx",
      "data/fixtures.tsx",
      "features/needs-you/story-entries.tsx",
      "gallery/theme-switch.tsx",
    ]) {
      expect(copyFindings("mobile/src/" + file, source)).toEqual([]);
    }
    for (const file of ["mobile/src/features/history-view.tsx", "web/src/gallery/view.tsx"]) {
      expect(copyFindings(file, source)).toHaveLength(1);
    }
  });

  it("Should reject added occurrences while accepting line moves", () => {
    const previous = inspect("const x = <p>Save</p>;");
    const current = inspect("\nconst x = <><p>Save</p><p>Save</p></>;");
    expect(additions(previous, current)).toEqual([
      { path: "web/src/example.tsx", line: 2, kind: "text", text: "Save" },
    ]);
  });
});

describe("Locale dependencies", () => {
  const imports = [
    'import * as copy from "@compozy/i18n/messages/example";',
    'import { save as label } from "@compozy/i18n/messages/example";',
    'import { getLocale as current } from "@compozy/i18n";',
    'import { useMemo as memoize } from "react";',
  ].join("\n");
  const findings = source =>
    localeFindings("web/src/example.tsx", imports + "\n" + source).map(row => row.kind);

  it("Should require a locale in the options of named and namespace calls", () => {
    expect(
      findings(`function help(locale) {
      label(); copy.title({ locale }); copy["text"]({}, { mode: 1 });
      copy.save({}, { locale }); label({}, { locale: "en" });
    }`)
    ).toEqual(["missing locale", "missing locale", "missing locale"]);
  });

  it("Should accept the options of a constant with a locale and reject every other name", () => {
    expect(
      findings(`function show(locale) {
        const options = { locale };
        return done ? copy.done({}, options) : [1].map(() => copy.open({}, options));
      }
      function pass(options) { return copy.title({}, options); }
      function empty() { const options = {}; return copy.empty({}, options); }
      function change(locale) { let options = { locale }; return copy.change({}, options); }`)
    ).toEqual(["missing locale", "missing locale", "missing locale"]);
  });

  it("Should reject device reads in render, hook, memo and JSX expressions", () => {
    expect(
      findings(`
      const Panel = () => current();
      function useName() { return memoize(() => current(), []); }
      function useDevice() { return current(); }
      function renderTitle() { return <p>{current()}</p>; }
      function Info() { return React.useMemo(() => current(), []); }
    `)
    ).toEqual(Array(5).fill("render getter"));
  });

  it("Should reject import-time copy even when its locale is explicit", () => {
    expect(findings('const first = [copy.save({}, { locale: "en" }), current()];')).toEqual([
      "module scope",
      "module scope",
    ]);
  });

  it("Should allow device reads in effects, event handlers, callbacks and imperative modules", () => {
    expect(
      findings(`function Panel() {
      useEffect(() => current(), []);
      const click = () => current();
      return <button onClick={() => current()} />;
    }`)
    ).toEqual([]);
    expect(
      localeFindings(
        "desktop/src/menu.ts",
        'import { getLocale } from "@compozy/i18n"; function Menu() { return getLocale(); }'
      )
    ).toEqual([]);
  });

  it("Should skip fixtures, prototypes, tests, stories, drafts and generated output", () => {
    for (const file of [
      "fixtures/item.ts",
      "item.proto.tsx",
      "item.test.ts",
      "item.stories.tsx",
      "drafts/view.tsx",
      "generated/view.ts",
      "view.gen.ts",
    ]) {
      expect(localeFindings("web/src/" + file, imports + "\nlabel();")).toEqual([]);
    }
  });
});

it("Should resolve omitted helper locales across aliases, barrels and local scopes", () => {
  const files = new Map([
    [
      "web/src/copy.ts",
      `import { getLocale } from "@compozy/i18n";
      export function title(value, locale = getLocale()) { return value; }`,
    ],
    ["web/src/index.ts", 'export { title as name } from "./copy";'],
    [
      "web/src/panel.tsx",
      `import { name as label } from "@/index";
      import { getLocale } from "@compozy/i18n";
      const local = (locale = getLocale()) => locale;
      function Panel({ locale }) {
        const a = label(1);
        const b = label(2, locale);
        const c = local(undefined);
        return <button onClick={() => label(3)}>{a}{b}{c}</button>;
      }`,
    ],
    [
      "web/src/other.tsx",
      `import { title } from "./copy";
      export function Other() { return <p>{title(4)}</p>; }`,
    ],
  ]);
  expect(
    projectFindings(files)
      .map(row => row.name)
      .sort()
  ).toEqual(["label", "local", "title"]);
});

it("Should resolve the source alias inside the phone application", () => {
  const helper = `import { getLocale } from "@compozy/i18n";
    export function title(value, locale = getLocale()) { return value; }`;
  const files = new Map([
    ["mobile/src/lib/copy.ts", helper],
    [
      "mobile/src/app/index.tsx",
      `import { title } from "@/lib/copy";
      export function Home() { return <Text>{title(1)}</Text>; }`,
    ],
  ]);
  expect(projectFindings(files)).toEqual([
    { path: "mobile/src/app/index.tsx", line: 2, name: "title", kind: "defaulted helper" },
  ]);
});

describe("Hooks in directly called helpers", () => {
  it("Should reject a hook in a conditional helper call inside JSX", () => {
    const path = "web/src/report.tsx";
    const source = `import { useLocale } from "@compozy/i18n/react";
      const MAYBE_NOT_RECEIVED = (label: string) => {
        const locale = useLocale();
        return label + locale;
      };
      function Report({ show }) {
        return <p>{show ? MAYBE_NOT_RECEIVED("name") : null}</p>;
      }`;
    expect(localeFindings(path, source)).toEqual([
      { path, line: 3, name: "MAYBE_NOT_RECEIVED", kind: "direct hook helper" },
    ]);
  });

  it("Should resolve direct calls across imports and identify each hook in the helper", () => {
    const path = "web/src/title.tsx";
    const files = new Map([
      [
        path,
        `import React, { useId as readId } from "react";
        export function Title() {
          const id = readId();
          const ref = React.useRef(null);
          return <h1 id={id} ref={ref} />;
        }`,
      ],
      [
        "web/src/panel.tsx",
        `import { Title as heading } from "./title";
        export function Panel() { return (heading)(); }`,
      ],
    ]);
    expect(projectFindings(files)).toEqual([
      { path, line: 3, name: "Title", kind: "direct hook helper" },
      { path, line: 4, name: "Title", kind: "direct hook helper" },
    ]);
  });

  it("Should distinguish JSX, callbacks, nested hooks and shadowed names from direct calls", () => {
    const source = `import { useId } from "react";
      function Title() { return <h1 id={useId()} />; }
      const Wrapper = () => {
        function Child() { return <p id={useId()} />; }
        return <Child />;
      };
      function render(Title) { return Title(); }
      const registered = register(Title);
      function Panel() { return <><Title />{Wrapper()}</>; }`;
    expect(localeFindings("web/src/example.tsx", source)).toEqual([]);
  });
});

describe("Indirect locale dependencies", () => {
  const messages = 'import * as m from "@compozy/i18n/messages/example";';
  const missing = source =>
    localeFindings("web/src/example.tsx", messages + "\n" + source).map(row => [
      row.name,
      row.kind,
    ]);

  it("Should follow widened records and nested fields across a barrel", () => {
    const files = new Map([
      [
        "web/src/labels.ts",
        messages +
          `
        export const verbs: Record<string, () => string> = { from: m.from };
        export const copy = { ok: { text: m.ok, action: () => true } };`,
      ],
      ["web/src/index.ts", 'export { verbs as labels, copy } from "./labels";'],
      [
        "web/src/read.ts",
        `import { labels as words, copy } from "@/index";
        function render(key, locale) {
          const { text: title, action } = copy[key];
          action();
          title({}, { locale });
          return words[key]() + title();
        }`,
      ],
    ]);
    expect(projectFindings(files)).toEqual([
      { path: "web/src/read.ts", line: 6, name: "words[key]", kind: "indirect message" },
      { path: "web/src/read.ts", line: 6, name: "title", kind: "indirect message" },
    ]);
  });

  it("Should distinguish message slots from ordinary functions in tuples, arrays and maps", () => {
    expect(
      missing(`
      const list = [{ title: m.save, click: () => {} }];
      const pair = [m.save, () => true] as const;
      const labels = new Map([["ok", m.ok]]);
      function read(key, locale) {
        const [save, check] = pair;
        list.map(({ title, click }) => click() || title());
        pair[1](); check(); save();
        labels.get(key)?.({}, { locale });
        return labels.get(key)?.();
      }`)
    ).toEqual([
      ["title", "indirect message"],
      ["save", "indirect message"],
      ["labels.get(key)", "indirect message"],
    ]);
  });

  it("Should follow type queries, aliases, arguments and conditional choices in callbacks", () => {
    expect(
      missing(`
      import { save as saveMessage } from "@compozy/i18n/messages/example";
      type Label = typeof m.title;
      const choices = { first: m.title };
      function invoke(label: () => string) { return label(); }
      function Panel(text: Label, typed: (typeof choices)[keyof typeof choices]) {
        const alias = saveMessage;
        useEffect(() => { text(); typed(); invoke(m.save); }, []);
        return <button onClick={() => (ok ? alias : m.cancel)({ locale })}/>;
      }`)
    ).toEqual([
      ["label", "indirect message"],
      ["text", "indirect message"],
      ["typed", "indirect message"],
      ["(ok ? alias : m.cancel)", "indirect message"],
    ]);
  });

  it("Should respect shadowing, explicit options, and messages that already returned text", () => {
    expect(
      missing(`
      const label = m.open;
      function read(label) { return label(); }
      function show(locale) {
        const copy = { label };
        const text = copy.label({}, { locale });
        return <button onClick={() => label({}, { locale: getLocale() })}>{text}</button>;
      }`)
    ).toEqual([]);
  });
});

describe("Message callers", () => {
  const labels = keys => JSON.stringify(Object.fromEntries(keys.map(key => [key, "Label"])));
  const use = 'import * as m from "@compozy/i18n/messages/shell";';
  const stable = (path, text) => ({ path, previous: text, current: text });

  it("Should report existing debt and reject unused additions and the loss of the last caller", () => {
    const previous = ["shell_orphan", "shell_removed", "shell_kept", "shell_deleted"];
    const current = ["shell_orphan", "shell_removed", "shell_kept", "shell_new"];
    const result = messageUsage([
      {
        path: "packages/i18n/messages/shell/en.json",
        previous: labels(previous),
        current: labels(current),
      },
      {
        path: "web/src/removed.tsx",
        previous: use + "m.shell_removed();m.shell_kept();",
        current: "",
      },
      stable("web/src/other.tsx", use + "m.shell_kept(); // m.shell_new()"),
      stable("mobile/src/__tests__/sample.test.tsx", use + "m.shell_removed()"),
      stable("desktop/src/generated/catalog.ts", use + "m.shell_new()"),
    ]);
    expect(result.unused.map(entry => entry.key)).toEqual([
      "shell_orphan",
      "shell_removed",
      "shell_new",
    ]);
    expect(result.added.map(entry => entry.key)).toEqual(["shell_removed", "shell_new"]);
  });

  it("Should keep named imports, native and extension callers and report computed access separately", () => {
    const result = messageUsage([
      {
        path: "packages/i18n/messages/shell/en.json",
        current: labels(["shell_menu", "shell_state_open"]),
      },
      {
        path: "packages/i18n/messages/native_cloud/en.json",
        current: labels(["native_cloud_title"]),
      },
      { path: "extensions/swarm/messages/swarm/en.json", current: labels(["swarm_title"]) },
      {
        path: "packages/i18n/messages/mobile_notifications/en.json",
        current: labels([
          "mobile_notifications_channel_notice",
          "mobile_notifications_alert_notice",
        ]),
      },
      stable(
        "mobile/modules/compozy-bridge/android/src/main/java/com/compozy/bridge/AlertText.kt",
        'words.getString("channel_notice"); words.getString("alert_$kind")'
      ),
      stable(
        "desktop/src/menu.ts",
        'import {shell_menu as menu} from "@compozy/i18n/messages/shell";menu();'
      ),
      stable("mobile/src/shell.ts", use + "m[`shell_state_${state}`]();"),
      stable("internal/cloud/site.html", '{{ .Locale.Text "native_cloud_title" }}'),
      stable("extensions/swarm/panel.go", 'package swarm\nvar title = locale.text("swarm_title")'),
    ]);
    expect(result.messages).toBe(6);
    expect(result.computed.map(entry => entry.key)).toEqual([
      "shell_state_open",
      "mobile_notifications_alert_notice",
    ]);
    expect(result.added).toEqual([]);
    expect(result.unused).toEqual([]);
  });
});
