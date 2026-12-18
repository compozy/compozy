# Integrated Browser review map

Operators control a tab, explain a change, and retrieve evidence. Viewers observe the session with read-only controls.

| Surface        | Question                             | Presentation and reference                                                                                                     |
| -------------- | ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------ |
| S1 · Desktop   | Which tab needs me?                  | `os/components/os-dock` puts the live count after Terminal. The bell shows login requests.                                     |
| S2 · Start     | Where can I start?                   | `ListingRow` separates live tabs, processes, and history. The empty state follows `terminal/components/terminal-empty-states`. |
| S2 · Tab       | Who controls this page?              | `OsWindowSurface` hosts the address field and a control banner. The viewport keeps page content separate from the controls.    |
| S3 · Devices   | Does the page fit?                   | The window toolbar shows a preset, dimensions, and scale. Drag the edges to resize the page.                                   |
| S4 · Annotate  | What must change?                    | The page shows the selection and style preview. A floating composer names the destination session.                             |
| S5 · Journal   | What happened before the tab closed? | `ResizableDrawer` hosts tab logs. The workspace uses a timeline with tab, actor, session, and time filters.                    |
| S6 · Session   | What will the agent receive?         | The session head opens a split. `InputGroup` shows each annotation and its image beside the draft.                             |
| S7 · Needs you | Why did the agent stop?              | `os/components/os-menubar` anchors the request to its bell. The session retains the outcome after dismissal.                   |
| S8 · Settings  | Where do sign-ins go?                | `settings/components/setting-row` pairs each choice with its effect. Consent shows the source and the complete destination.    |
| S9 · Vault     | Which sites can use this secret?     | `vault/components/vault-secrets-list` shows references. The editor links to origin policies.                                   |

Each path starts in `web/src/systems/`. The gallery uses local fixtures. It never opens a site, reads a cookie, or saves a credential.
