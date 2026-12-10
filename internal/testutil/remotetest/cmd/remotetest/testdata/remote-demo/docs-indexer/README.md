# Docs indexer

This worker builds the search catalog from the Markdown files in `guides/`.
Run `node index.mjs` to build the current snapshot.
Run `node index.mjs --next` to wait for the terminal guide and rebuild.
Publish the incoming guide by moving a complete copy into `guides/terminal-sessions.md`.

The worker writes `search-index.json` and `reports/index-summary.md`.
