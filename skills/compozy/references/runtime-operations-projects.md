# Runtime Operations: Projects, User Scope And Pages

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## User scope and All projects

The **User scope** holds work that belongs to no project. There is one per profile; it is never a
row in `workspaces`, and the operator home and `COMPOZY_HOME` can never be registered as projects
(`workspace_home_forbidden`). User work runs in `[user_scope] work_dir` (default `~`) and loads
Bundled, Marketplace, User, Profile, and Agent-local configuration only; workspace layers never
apply. It has no worktrees.

    compozy session new --user --agent general -o json
    compozy session new --workspace @user --agent general -o json
    compozy session list --workspace @user -o json
    compozy loop runs --workspace @user -o json

- `--user` is shorthand for `--workspace @user` and conflicts with `--workspace`, `--cwd`,
  `--worktree`, and `--new-worktree`. The CLI forwards `@user` verbatim; it never resolves it as a
  name or path.
- HTTP/UDS: `POST /api/sessions` with `{"scope":"user","agent_name":"general"}`. `scope:"user"` plus
  `workspace`, `workspace_path`, `worktree`, or `new_worktree` fails with
  `400 session_create_scope_conflict`. Workspace-path routes accept `@user`
  (`/api/workspaces/@user/sessions/<id>/prompt`, loop runs, loop requests, loops, loop nodes,
  terminals, window manager) and behave as on a project. Query selectors accept
  `workspace_id=@user` or `workspace=@user`.
- Session payloads carry `scope` (`"workspace"` or `"user"`) and `effective_workspace_access`. User
  items have `workspace_id` absent or empty; test for both. Automation `scope` values stay
  `"global"` for User rows. Their scope inputs additionally accept `"user"` and `"@user"`;
  updates keep scope immutable. Stored and emitted `"global"` values keep their meaning.
- `@user` resolves to the User scope of the request's profile (`profile=` or the acting profile).
  `all_profiles=true` (operator or granted reads only) returns the User rows of every profile,
  owner-labeled. Mutations through `@user` need exactly one profile. An empty workspace value never
  means User and never means "all".
- Errors, in precedence order: `session_create_scope_conflict`; `user_scope_worktree_unsupported`
  (worktree routes or parameters with `@user`); `user_scope_unsupported` (other routes with no User
  meaning, such as workspace settings or delete). An invalid work directory fails User starts with
  `user_scope_work_dir_invalid`; existing User work stays listed.
- The work directory is not a sandbox: provider filesystem tools can reach beyond it. Access from a
  User session to any registered project, and from a project session to User, is cross-scope and
  follows the permission mode, consent, or the unrestricted grant
  (`references/native-tools-workspaces.md`, Workspace Boundary).

**All projects** is the Web's breadth mode (the topbar globe): every registered project plus User,
within the profile lens. Agents and scripts read the same aggregates with `--all-workspaces` or
`all_workspaces=true`; agent identities need the unrestricted grant or a permission mode that
reaches All projects for reads (`approve-all`, or `approve-reads` with a session answer), and are
otherwise denied (`agent_scope_denied`). The route
matrix, `workspace_ids` filter, cursors, and per-route rules are in
`references/native-tools-workspaces.md` (All-Projects Aggregates). Session lists take `--all-workspaces` and, over HTTP/UDS,
`workspace_ids` (`@user` selects User rows); facets add `by_profile`.

Upgrading to v0.4.0 migrates the former `COMPOZY_HOME` pseudo-project into the User scope of each
owning profile. A pseudo-project that has worktrees or is the target of a Loop-targeting automation
stays an ordinary project (`keep_project`, logged). Rows that cannot move are kept in
`user_scope_migration_archive`; progress is recorded in `user_scope_migrations`. See
`references/configuration.md` (User-scope execution directory) before diagnosing a migration.

## Archived projects

`compozy workspace archive <name-or-id>` hides a project from default navigation and
All projects catalogs while preserving its ID, sessions, history, desktops, layouts,
worktrees and config. `workspace list --archived` lists only archived projects;
`workspace unarchive <name-or-id>` restores visibility without preconditions.
Archive returns `workspace_busy` with blockers while any session is non-stopped, any
Loop is nonterminal, or any effectively enabled automation belongs to or targets the
project. Stop or disable those blockers first; archive never does so implicitly.

An explicit new session or Loop, resumed session, or enabled automation targeting an
archived project is refused with `workspace_archived`. Read retained history by explicit
project identity. Existing bound windows retain their binding and can read history;
starting execution from them follows the same refusal. Explicit `workspace_ids` filters
may include archived projects for historical aggregate reads.

## HTML pages for the operator

The Web Files app runs an HTML file of the project as a live, isolated page. Follow these rules when
you write a page, such as a report or a prototype, for the operator:

- Use relative URLs. A root-absolute URL such as `/app.css` does not load.
- Put data files, such as `.json` or `.csv`, in the page's folder or below it. `fetch()` reads no data
  file above that folder. Scripts, styles, fonts, images and media can be anywhere in the root.
- Keep the HTML file at 1 MB or less. A larger file shows its source.
- Do not depend on `localStorage` or `sessionStorage`. The values last only until the page reloads.
- The page cannot call the CompozyOS API and gets no credential.
- Use links, not `window.open()`, which returns `null` in the app. A clicked link to another site opens
  in the operator's browser. The app can ask the operator first. A link to another page of the preview
  opens in place.
- On a remote computer, scripts do not run. Put the main content in the markup.

An open page loads again at the end of your turn when you changed a file that it uses. There is no CLI
verb and no native tool for the preview. Its HTTP route is for a browser on the operator's computer.
Give the operator the path of the file, such as `docs/report/index.html`, and the path opens it.

## Workspace Folders And Order

Workspace (project) folders are one level of root folders that group workspaces in All projects.
They and the manual workspace order belong to the caller's profile, are shared by every client, and
hold workspaces only; a project's own sessions stay in that project. The User scope is addressed as
`@user`. `compozy__workspace_folder_list` returns `{folders, placements}`: folders in order with
`workspace_count`, then placements by container (folders first, root last). Workspaces without a
placement follow the placed root workspaces in name order. `compozy__workspace_folder_create` adds a
folder at the top; `_rename` and `_reorder` (every folder id exactly once) edit them;
`compozy__workspace_folder_delete` returns its workspaces to the root and never touches a workspace or
session. `compozy__workspace_move` moves one workspace (default: the caller's) to the end of a folder,
or to the end of the root when `folder_id` is omitted (one already there keeps its position).
`compozy__workspace_reorder` pins the listed
`workspace_ids`, in order, at the head of a folder or of the root. These tools span every workspace,
so they require the operator or an agent with the `workspace_access: unrestricted` grant; other agents
get `denied`. HTTP/UDS: `/api/workspace-folders` and `/api/workspace-order/{folders,workspaces,move}`
(app tokens are denied). CLI fallbacks: `compozy workspace folder list|create|rename|delete|reorder`,
`compozy workspace move <ref> [--folder <id>]`, and `compozy workspace reorder <ref>... [--folder <id>]`.

## MCP Serve

Use `compozy mcp serve` to expose the approved Host API subset to a trusted external MCP client over
stdio. It infers the workspace through the shared context chain; pass
`--workspace <id|name|path>` only when the client's launch directory is not the intended workspace.
The command is a foreground relay to the running daemon; it does not start another daemon or open
stores directly. Published names use `compozy_host__<family>__<verb>`, not the native `compozy__*`
namespace. Sessions and resources are included; retired `tasks/*` methods (`host_api_retired`) and
unrelated Host API families (including `loops/executions/*`) are excluded from MCP projection.

The resolved workspace binding is injected into every call. Conflicting caller workspace fields are
rejected, so a relay bound to one workspace cannot read another workspace's data. Stdio has no
separate authentication exchange: the spawning process receives operator authority for the
published methods in that workspace.

Each connected MCP client receives an independent principal and resource-source lifetime. Closing
one client removes only that client's authority and resources; closing the relay removes all
remaining client-scoped registrations.

For a local client that cannot spawn stdio, use authenticated loopback HTTP:

    export COMPOZY_MCP_SERVE_TOKEN='replace-with-a-high-entropy-token'
    compozy mcp serve --workspace <workspace> --transport http --listen 127.0.0.1:3210

Connect to `http://127.0.0.1:3210/mcp` with `Authorization: Bearer <token>`. HTTP refuses non-loopback
listeners, an empty token environment variable, and unauthenticated requests. `--token-env` selects
an alternate environment-variable name. There is no bearer-token CLI value or `config.toml` key.
Stop the foreground relay when the client no longer needs authority.

## Onboarding State

First-run onboarding completion is a global instance flag (stored in the `app_metadata` table, not per-workspace). Inspect or manage it through the CLI or the HTTP/UDS `/api/onboarding` endpoints:

    compozy onboarding status -o json
    compozy onboarding complete    # mark first-run onboarding as done
    compozy onboarding reset       # clear the flag so the web wizard runs again

The web first-run wizard blocks the dashboard until this flag is set. Resetting it surfaces the wizard again on next load. Fresh daemon boot does not register a workspace automatically. Project folders are optional: finishing or choosing Skip without a project focuses **User** without registering the operator `$HOME`.

## Automation Suggestions

List one workspace's pending Job proposals with
`compozy automation suggestions --workspace <workspace> -o json` or
`compozy__automation_suggestions_list`. A list first seeds the fixed starter catalog idempotently; no
Job exists until acceptance. Use `compozy automation suggestions accept <id> --workspace <workspace>
-o json` to create the validated Job, or `dismiss` to durably latch that proposal away. Accept and
dismiss are compare-and-swap resolutions. On a conflict, list again instead of retrying the stale
action. Never move a suggestion id between workspaces; every read and mutation requires the exact
owner `workspace_id`. The workspace pending queue defaults to five entries. Change the positive,
restart-required limit with `compozy config set automation.suggestions.pending_cap <value>`; the store
applies that configured cap inside the serialized insert transaction.
