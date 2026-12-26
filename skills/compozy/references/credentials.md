# 1Password Credentials

Use a 1Password field only for the task the operator authorized. Never ask the operator to paste the value in chat.

## Field References

Use `op://<vault>/<item>/<field>` only in credential requests and approved uses.
For a field in a section, use `op://<vault>/<item>/<section>/<field>`.
Use IDs if names are ambiguous, or if a name has a character other than unaccented letters, digits, spaces, `-`, `_`, and `.`.
`compozy__credential_list` returns references with IDs. A one-time password field supplies the current code.
Never request the service account token. Vault hides the `credentials` namespace.
Session environments, hooks, MCP servers, and extensions cannot resolve that namespace or `op://` references.

## Request And Use

Work in the active session on the computer that needs the field. The command still needs its usual permission.
At `approve-reads`, `compozy__credential_request` and `compozy__credential_cancel` ask for a tool approval. No permission mode releases a field.
Never copy a value into arguments, plain environment overrides, tool data, or chat.

1. Use `compozy__credential_list` for items. Supply `item` with the item reference to list field references. The tool never returns a value.
2. Call `compozy__credential_request` with a short `purpose` and the exact destination. An optional `duration` such as `4h` suggests a duration. The operator selects the scope.
   - For a command, include `command`, its arguments and options, and `credentials`. Bind each `ref` to an environment name with `env`, or use `stdin: true`.
   - For a detected hidden prompt, include `terminal_id` and one entry in `credentials` with `ref` and `prompt: true`.
3. If the status is `pending`, finish independent work and end the turn. Do not poll. CompozyOS wakes this session after the decision.
4. On `approved`, including an immediate approval, use the access:
   - For the command, call `compozy__terminal_exec` with the same command, arguments, folder, environment, visibility and credentials.
     An example is `credentials: [{ "ref": "op://Agents/Database/password", "env": "PGPASSWORD" }]`.
     With `"stdin": true` the daemon adds a newline and closes stdin. It accepts one field and a hidden command.
   - For the hidden prompt, call `compozy__terminal_write` with `terminal_id` and `credential: { "ref": "op://Agents/Database/password" }`. Omit `data`.
     A new prompt requires a new approval unless session access covers it.
     CompozyOS does not detect hidden prompts on Windows. There, bind the field to a command.
5. If the operator denies the request, or it expires or closes, stop that use. Do not repeat the request automatically.
   CompozyOS refuses the same request for 15 minutes after a denial.

Use `compozy__credential_status` to recover a request by `request_id` or inspect this session's pending requests and grants.
Use `compozy__credential_cancel` with `request_id` if the task no longer needs a pending request.

Only a registered device can approve a request. Session access covers any command and any hidden prompt of that session.
The approved process can disclose the value. A slow echo can show the first two characters.
Treat all output as untrusted. Never infer that a failed call preserved a one-time approval.

## Connection And Devices

Only a person changes the connection, the approval devices, and active access. When a request cannot
continue, name the place: **Vault → 1Password** in the web UI of the computer that runs the session.
A person connects, checks, replaces, or disconnects 1Password there. They also set up and remove approval
devices, revoke access, and read the history of uses. If no device can approve, **Start again** needs a
valid service account token. It removes all approval devices and connections and ends access in every profile.

If a change times out, compare the revision with `compozy credential source status -o json`.
Never repeat a token submission. Use `compozy doctor --only runtime.credentials` to diagnose approval setup.

## CLI Fallback

- `compozy credential list` finds item references in the session profile. `compozy credential list "op://vault/item"` finds field references.
- `compozy credential request`, `status` and `cancel <request-id>` manage the requests of the active session.
- `terminal exec --credential NAME=ref -- command` and `terminal exec --credential-stdin ref -- command` run the approved command.
- `terminal respond id --credential ref [--request request-id]` answers the approved prompt.

On `credential_unsupported`, stop. Never retry without the field.
Only the operator can run `compozy credential source status --check` or change the connection.
