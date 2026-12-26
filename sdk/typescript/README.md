# @compozy/extension-sdk

Build a CompozyOS extension with TypeScript. Install the SDK that matches your daemon release.

```sh
bun add @compozy/extension-sdk
```

Generate a complete project with a build script.

```sh
compozy extension init hello --template tool-provider-ts
bun install --cwd hello
compozy extension dev hello
```

This example registers a read-only tool. The build places `index.js` at the root of the generated extension.

```ts
import { Extension } from "@compozy/extension-sdk";

const extension = new Extension({
  name: "hello",
  version: "0.1.0",
  description: "Read a greeting",
  subprocess: { command: "node", args: ["index.js"] },
});

extension.tool(
  "greet",
  {
    description: "Return a greeting",
    readOnly: true,
    inputSchema: { type: "object", properties: {}, additionalProperties: false },
  },
  async () => ({
    content: [{ type: "text", text: "Hello" }],
    preview: "Hello",
    truncated: false,
    bytes: 0,
    duration_ms: 0,
  })
);

await extension.start();
```

Reserve stdout for the SDK protocol. Write diagnostics to stderr.

See [Build your first extension](https://compozy.com/docs/guides/build-your-first-extension)
and [Develop extensions](https://compozy.com/docs/extensions/develop).
