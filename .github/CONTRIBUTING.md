# Contributing to CompozyOS

Thanks for helping build CompozyOS. This guide covers the basics — open an issue when something here is unclear.

## Before you build anything big

For new features, open an issue describing what you want to build **before** writing code. CompozyOS changes fast. Agree on the direction first to avoid work that you need to repeat. Bug fixes and small improvements can go straight to a pull request.

## Dev setup

You need Go 1.27.5+ (see `go.mod`) and Bun 1.4.0 (pinned in `.bun-version`).

```bash
bun install     # install JS workspace dependencies
make build      # compile the compozy binary
make test       # Go unit tests (race detector on)
make web-dev    # run the web UI locally
```

### Building from source

To compile a local `compozy` binary directly from a checkout:

```bash
git clone https://github.com/compozy/compozy
cd compozy
go build -o ./bin/compozy .
export PATH="$PWD/bin:$PATH"
```

Source builds are **development builds** with optional sign-in. The mandatory sign-in gate applies
to official releases. In a source build, run `compozy account login` to use Compozy Cloud features.
The daemon connects to `https://cloud.compozy.com` by default. To use staging, set
`COMPOZY_CLOUD_URL=https://staging.cloud.compozy.com` in the daemon's environment.

Official end-user install methods (desktop app, verified installer, Homebrew, npm, and Linux packages) are
documented at [compozy.com/download](https://compozy.com/download).

## Quality gates

CI runs the checks for the areas that your pull request changes.
Fix each failure before requesting a merge. Include the verification results and any limitations in your pull request.

CI compares a PR merge commit with its first parent.
Adding `ci:full` requests a repeat of the latest CI run after it finishes.
The label workflow has no write permissions, including on forks.
The default branch checks the open PR, source repository, branch, commit and label before and after the wait.
It uses GitHub metadata only. It never executes PR code.
Remove `ci:full` before the run ends to withdraw the request.
Other labels neither restart CI nor cancel the request.
Production module changes run the complete prototype check.
A separate Browser stream report runs nightly, on request, and for Browser backend changes.
Review the report artifacts for regressions. The report does not gate merges.

See [verification and merge policy](../docs/runbooks/pull-request-verification.md) for the checks and merge queue.

## Commit messages

Format: `<type>: <description>` — type is one of `feat`, `fix`, `refactor`, `perf`, `docs`, `test`, `build`, `ci`. Don't use `chore` or `style`. A commit hook checks the format, and scopes are rejected — write `fix: …`, never `fix(web): …`.

```
fix: drop stale session sockets on daemon restart
docs: document workspace scoping for native tools
```

### Credit trailers

Commit trailers credit people who help without writing code. The GitHub contributors list and the README image count only commit authors. A trailer keeps the credit in Git history.

| Trailer           | Use it for                                                                                                                       |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `Reported-by:`    | The person who reported the bug or problem that the commit fixes. Use it also for a reproduction or diagnosis that the fix used. |
| `Suggested-by:`   | The person who proposed the idea, design or approach that the commit implements.                                                 |
| `Co-authored-by:` | A person or agent who wrote part of the change.                                                                                  |

- Write one person on each line, as `Name <email>`. If you do not know the email, use the GitHub noreply address `<id>+<login>@users.noreply.github.com`. `gh api users/<login> --jq .id` shows the ID.
- Put the trailers in the last paragraph of the commit message, after an empty line, with `Co-authored-by:`.
- Add the trailers to the commit that contains the fix or the feature.
- Do not add a trailer for the commit author.

```
fix: drop stale session sockets on daemon restart

Reported-by: Ana Silva <ana@example.com>
Suggested-by: Bruno Lima <bruno@example.com>
Co-authored-by: Carla Souza <carla@example.com>
```

Pull requests merge as one squash commit. That squash commit must keep every credit line. The default squash message of this repository includes the message of each branch commit, so the credit lines stay. GitHub moves only `Co-authored-by:` into the last paragraph. The other credit lines can stay in the message body, where Git does not read them as trailers. `git log --grep` still finds them there. If you edit the squash message or squash commits locally, put every credit trailer in the last paragraph of the final message.

No release tool reads these trailers. To find the credits, search the history: `git log -i --grep='^Reported-by:'`.

## Pull requests

- Keep each pull request focused on one change.
- Fill in the pull request template — especially how you verified the change.
- Behavior changes need tests. Changes to public behavior usually also need a docs update in `packages/site`.

## Reporting bugs

Use the bug report form. `compozy version` prints the version line, and `compozy support bundle --yes` produces a secret-redacted diagnostics archive you can attach. Never paste unredacted logs or API keys.

## Security

Report vulnerabilities privately — see [SECURITY.md](../SECURITY.md).

## Cloud source license

`cmd/compozy-cloud/`, `internal/cloud/` and `infra/cloud-edge/` use FSL-1.1-MIT. Add its SPDX identifier to new source files in those directories. Keep released migrations byte-for-byte intact. SQLC stamps the generated Postgres Go code during `make codegen`. The daemon, app, shared protocol and integration harness use MIT. Cloud runtime imports stay within the cloud binary and its integration harness. [Repository license](../LICENSE) · [Cloud license](../internal/cloud/LICENSE)
