# @compozy/extension-react

Build command palette views and live transcript components for CompozyOS extensions.

Install the packages for the daemon release that you use. React must satisfy the peer dependency.

```sh
bun add @compozy/extension-sdk @compozy/extension-react react@^19.3.0
```

Use the template to create a complete view.

```sh
compozy extension init notes --template view-provider-ts
bun install --cwd notes
compozy extension dev notes
```

Declare `view/patch` in `permissions.requires` if the view sends updates between events.
A data hook can send these updates. Use `useViewSignal()` to cancel work when the view closes.

See the [command palette guide](https://compozy.com/docs/extensions/cmd-palette) and
[transcript components](https://compozy.com/docs/extensions/transcript-components).
