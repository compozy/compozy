# Keyboard shortcuts

Press `?` in the gallery to see the keys for the current page. Select **Edit shortcuts** to
change them. In the web app, open **Account → Shortcuts**. Press `Mod+K` to open the command
palette in either surface.

## Key syntax

| Value                                        | Meaning                                                                                   |
| -------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `"T"`, `"?"`, `"Enter"`                      | One key.                                                                                  |
| `"Mod+K"`, `"Shift+R"`                       | One chord. Press its keys together.                                                       |
| `"Alt+[Slash]"`, `"Mod+Shift+[BracketLeft]"` | A chord with a physical key. The brackets enclose its `KeyboardEvent.code`.               |
| `["G", "O"]`                                 | A sequence of two to four chords. Press each step within one second of the previous step. |
| `null`                                       | Disable the key for that command. The action can still appear in the command palette.     |

Use `+` between modifiers and the key. Modifiers are `Mod`, `Control`, `Alt`, `Shift` and
`Meta`. `Mod` means Command on Apple platforms and Control elsewhere. A chord can contain
up to 64 characters. The recorder uses `[Code]` when a modifier changes the character a
physical key produces.

A character key types a letter, digit, punctuation mark, symbol or Space, with or without
Shift. Every step of a character-key sequence must meet this rule. Turn off **Character-key
shortcuts** to suspend these bindings. Chords with `Mod`, `Control`, `Alt` or `Meta` stay
active. Action keys such as `Enter`, `Escape` and arrows also stay active.

Bindings conflict when they match or one starts with the complete other binding. Gallery
commands conflict in the same scope or when either scope is global. All web app commands
use the global scope. Settings shows each conflict before you assign a key.

## Where Proto stores changes

| Surface                               | Storage                                  |
| ------------------------------------- | ---------------------------------------- |
| Local gallery, standalone or attached | `~/.config/protohq/keymap.json`          |
| Hosted share or static gallery        | `localStorage` at `proto.gallery.keymap` |
| Web app                               | `localStorage` at `proto.app.keymap`     |

The local file applies to all projects, worktrees and gallery ports on the machine for
your user. The gallery reads it on load and again whenever its window gains focus.

Browser storage uses the page's origin. Tabs on the same origin apply changes through the
`storage` event. Saves use the Web Locks lock `proto.keymap`. On an origin without Web Locks,
simultaneous saves in two tabs can lose one change.

## Keymap format

Use the same JSON document in each storage location.

```json
{
  "format": 1,
  "characterKeys": true,
  "overrides": {
    "theme.toggle": "Shift+T",
    "go.drafts": ["G", "X"],
    "frame.reload": null,
    "review.approve": "Mod+Shift+Enter"
  }
}
```

- `format` is required. This version writes `1`.
- `characterKeys` defaults to `true`. Set it to `false` to suspend character-key shortcuts.
- `overrides` defaults to an empty object. Use the command IDs below. Remove an override
  to restore the default. Set it to `null` to remove the key.
- Keep unknown fields and override entries. Proto ignores unknown command IDs and invalid
  key values. Gallery Settings lists them under **Unknown entries**. **Reset all** removes
  overrides with a known ID and a valid value.

Proto uses its defaults when the document is missing. It also uses its defaults if the file
is invalid. An invalid file disables editing until you choose **Reset file**. Proto checks
`format` first. A format above `1` disables editing and keeps the original file read-only.

## Edit a local keymap

### When a gallery runs

Use the local gallery API for a revision check. Make only the requested changes.

1. Run `proto status --json`. Use the project's gallery URL for an attached gallery.
2. Read `__proto/bootstrap.json` at the gallery base. Resolve `keymapUrl` against that base.
3. Send `GET` to `keymapUrl`. Keep the returned `revision` and full `keymap`.
4. Apply the requested changes to that document. Keep every other field and override entry.
5. Send `PUT` to the same URL with the read revision and the complete edited keymap.
6. Read the keymap again to confirm the change. Return focus to the gallery to apply it.

The standalone `keymapUrl` is absolute, for example
`http://127.0.0.1:<port>/__proto/api/keymap`. The attached value is `__proto/api/keymap`,
which resolves under `/p/<label>/`. Hosted shares and static builds omit this field.

`GET` returns `path`, `revision`, `keymap` and `problem`, with `Cache-Control: no-store`.
Use `revision: null` if there is no file. Start the document with `{"format":1,"overrides":{}}`.
An invalid file returns `200`, a `null` keymap and the problem code `keymap_invalid`.
A newer file returns the same fields with `keymap_newer`. Both revisions represent the
current file bytes.

Send a JSON body up to 64 KiB with `Content-Type: application/json`. Set `Origin` to the
canonical gallery origin, including the port. The header contains the origin only. Use the
canonical host for writes. Hosts in `dev.allowedHosts` have read access.

```json
{
  "revision": null,
  "keymap": {
    "format": 1,
    "overrides": { "theme.toggle": "Shift+T" }
  }
}
```

This example creates a keymap when the file is absent. For an existing file, send its
opaque `sha256:…` revision instead. A successful `PUT` returns the same fields as `GET`
with the new revision.

| Result                    | Action                                                                                                           |
| ------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `400 keymap_invalid`      | Correct the request. Use the schema path in the error message.                                                   |
| `403 origin_not_allowed`  | Use the canonical gallery host and its exact origin.                                                             |
| `409 keymap_stale`        | Read the latest document. Apply your change to that document and retry.                                          |
| `409 keymap_file_invalid` | Keep the original file. Use `replaceInvalid: true` with its revision only for an explicit **Reset file** action. |
| `409 keymap_newer`        | Keep the original file. Update Proto before editing.                                                             |
| `500 keymap_write_failed` | Use the error message to identify the write failure.                                                             |
| `503 keymap_busy`         | Another save holds the lock. Retry after it finishes.                                                            |

### When no gallery runs

1. Read `~/.config/protohq/keymap.json` if it exists.
2. Edit only the requested entries. Keep every other field and entry.
3. Create `~/.config/protohq/` if it is absent.
4. Write two-space JSON to a temporary file in that directory with mode `0600`.
5. Rename the temporary file over `keymap.json`.
6. Read the file again to confirm the change.

Keep newer formats read-only. Replace invalid JSON only when the person requests a reset.
A gallery that starts and saves during a direct edit can lose its change.

## Gallery command defaults

The command palette shows actions available on the current page. Use the sheet to see which
bindings apply. A preview can run eligible navigation and view commands from its frame.
Run actions such as approval, copying a link and reloading the frame from the gallery shell.

While reviewing a round or one screen, use `J` and `K` for the previous and next request.
`C` toggles **Markers** without closing the discussion. Live review starts with markers
visible. Comparison starts with them hidden and keeps its own setting for both images.
With matching captures, press `B` to open comparison on After. Hold `B` for Before and
release it to restore After. Choose **Live preview** to interact with the result again.
Outside review, `C` starts a comment. Remap `round.markers` and `comment.toggle` separately.

| Command ID             | Default      | Action                                                        |
| ---------------------- | ------------ | ------------------------------------------------------------- |
| palette.open           | `Mod+K`      | Open the command palette                                      |
| palette.openQuick      | `/`          | Open the command palette                                      |
| help.shortcuts         | `?`          | Show keyboard shortcuts                                       |
| theme.toggle           | `T`          | Toggle theme                                                  |
| settings.shortcuts     | `null`       | Edit shortcuts                                                |
| characterKeys.toggle   | `null`       | Toggle character-key shortcuts                                |
| go.overview            | `["G", "O"]` | Go to Overview                                                |
| go.flows               | `["G", "F"]` | Go to Flows                                                   |
| go.screens             | `["G", "S"]` | Go to Screens                                                 |
| go.components          | `["G", "C"]` | Go to Components                                              |
| go.drafts              | `["G", "D"]` | Go to Drafts                                                  |
| go.refs                | `["G", "R"]` | Go to References                                              |
| go.comments            | `["G", "I"]` | Go to Comments                                                |
| go.settings            | `["G", ","]` | Go to Settings                                                |
| go.health              | `null`       | Open Health in Settings                                       |
| share.copyLink         | `Y`          | Copy link                                                     |
| round.before           | `B`          | Open comparison or hold to see Before                         |
| round.markers          | `C`          | Toggle review pins and outlines                               |
| item.previous          | `J`          | Select the previous state, story, flow step or review request |
| item.next              | `K`          | Select the next state, story, flow step or review request     |
| prototype.previous     | `[`          | Previous prototype                                            |
| prototype.next         | `]`          | Next prototype                                                |
| view.flow              | `1`          | Show Flow                                                     |
| view.screens           | `2`          | Show Screens                                                  |
| view.compare           | `3`          | Compare light and dark                                        |
| inspector.toggle       | `I`          | Show or hide the inspector                                    |
| inspector.tab.state    | `null`       | Open the State tab                                            |
| inspector.tab.comments | `null`       | Open the Comments tab                                         |
| inspector.tab.history  | `null`       | Open the History tab                                          |
| inspector.tab.source   | `null`       | Open the Source tab                                           |
| viewport.cycle         | `W`          | Next viewport width                                           |
| viewport.fit           | `null`       | Fit the viewport                                              |
| viewport.desktop       | `null`       | Set the viewport to 1440 px                                   |
| viewport.tablet        | `null`       | Set the viewport to 834 px                                    |
| viewport.mobile        | `null`       | Set the viewport to 390 px                                    |
| role.next              | `null`       | Next role                                                     |
| frame.reload           | `Shift+R`    | Reload the frame or replay the story                          |
| frame.openPreview      | `null`       | Open preview in new tab                                       |
| source.copyPath        | `null`       | Copy source path                                              |
| comment.toggle         | `C`          | Comment mode                                                  |
| canvas.fit             | `F`          | Fit view                                                      |
| canvas.zoomIn          | `=`          | Zoom in                                                       |
| canvas.zoomOut         | `-`          | Zoom out                                                      |
| canvas.panTool         | `H`          | Pan tool                                                      |
| canvas.selectTool      | `V`          | Select tool                                                   |
| step.open              | `O`          | Open the selected step’s screen or URL                        |
| thread.next            | `N`          | Next comment                                                  |
| thread.previous        | `P`          | Previous comment                                              |
| thread.reply           | `R`          | Reply to comment                                              |
| thread.toggleResolved  | `E`          | Resolve or reopen comment                                     |
| thread.delete          | `null`       | Delete comment                                                |
| threads.toggleScope    | `null`       | Switch comment scope                                          |
| threads.showResolved   | `null`       | Show open or resolved                                         |
| review.approve         | `null`       | Open the approval confirmation                                |
| review.reopen          | `null`       | Reopen approval                                               |
| inbox.next             | `J`          | Next inbox row                                                |
| inbox.previous         | `K`          | Previous inbox row                                            |
| inbox.open             | `Enter`      | Open the selected comment in context                          |

## Web app command defaults

Workspace commands follow the account's permissions. Dialogs and the legal step suspend
shell commands.

| Command ID           | Default      | Action                                 |
| -------------------- | ------------ | -------------------------------------- |
| palette.open         | `Mod+K`      | Open the command palette               |
| help.shortcuts       | `?`          | Show keyboard shortcuts                |
| theme.toggle         | `T`          | Toggle theme                           |
| characterKeys.toggle | `null`       | Turn character-key shortcuts on or off |
| go.home              | `["G", "H"]` | Go to Home                             |
| go.shares            | `["G", "S"]` | Go to Shares                           |
| go.inbox             | `["G", "I"]` | Go to Inbox                            |
| go.members           | `["G", "M"]` | Go to Members                          |
| go.billing           | `["G", "B"]` | Go to Billing                          |
| go.settings          | `["G", ","]` | Go to Settings                         |
| go.account           | `null`       | Go to account                          |
| go.shortcuts         | `null`       | Go to shortcut settings                |
| shares.copyCommand   | `null`       | Copy the share command                 |
| members.invite       | `null`       | Invite people                          |
| agent.connect        | `null`       | Connect an agent                       |
| workspace.switch     | `null`       | Switch workspace                       |

## Fixed keys

The gallery sheet lists fixed keys under **Always** and **References**. Settings edits
command bindings only.

- `Escape` closes or cancels. `Mod+Enter` submits a comment.
- The focused palette, tree or segmented control handles its navigation keys.
- The picker handles arrows, Shift with arrows, `Enter` and `Escape`.
- `Tab` and `Shift+Tab` move focus. `Enter` and Space activate the focused control.

During a local References review, the active review or lightbox handles these keys before
gallery commands that share them. A navigation sequence already in progress has priority.
The character-key switch applies to the References keys that type characters.

| Keys            | Action                                | Where                               |
| --------------- | ------------------------------------- | ----------------------------------- |
| `Y`, `S`        | Answer Yes                            | Single review and lightbox          |
| `M`, `T`        | Answer or toggle Maybe                | Single review, lightbox and compare |
| `N`             | Answer No                             | Single review and lightbox          |
| Left, Right     | Browse references                     | Single review and lightbox          |
| Arrow keys      | Move focus                            | Compare grid                        |
| `Backspace`     | Undo the last answer                  | Single review                       |
| Space           | Open the lightbox                     | Single review and compare           |
| `C`             | Write a note                          | Single review                       |
| `Z`, `0`        | Fit the image or zoom to 100%         | Lightbox                            |
| `1` through `9` | Toggle the candidate at that position | Compare and compare lightbox        |
| `A`             | Keep all candidates                   | Compare with multiple picks         |
| `X`             | Clear the selection                   | Compare                             |
| `Enter`         | Open the focused item or confirm      | Compare                             |
| `Escape`        | Close the note, lightbox or review    | References                          |
