# References

A board contains numbered rounds for one subject. A round asks one question. Each candidate
links one image reference and has a number and a rationale. Proto keeps those numbers and
rationales fixed after publication.

## Curate a round

1. Agree on the visual strategy and the round question with the person before you search.
2. Write one visual test that you can apply by looking at each image. List what to avoid.
3. Inspect each image against the test and the avoid list. Aim for 15 to 30 candidates in the
   first round. Use fewer when the later question needs a smaller set.
4. Write a rationale for every candidate. Name the visible trait that helps answer the question.
5. Record the actual credit and how you found or made the image. Use `unknown` if you cannot
   confirm the credit. Give the source page URL for a `found` reference.
6. Limit the longest side of each staged image to 2,000 px. Resize large images before you stage
   them.

## Stage the manifest and images

1. Create `proto/refs/.staging/` in the app root.
2. Before you copy the first image, create `proto/refs/.staging/.gitignore` with the single line `*`.
3. Save the manifest as `proto/refs/.staging/brand-logo-r1/manifest.json` for the example below.
   Put `basecamp.png` beside the manifest.

Proto keeps board records and answers in `proto/refs/<board>.json`. Commit those files to Git.
Proto stores the image bytes in `~/.config/protohq/refs/blobs/`. Worktrees on the same machine
share the bytes. On another machine, the gallery can show provenance when the image is missing.

Keep staged files and image bytes out of Git and build output. Never list `proto`, `proto/refs`,
or a path that overlaps `proto/refs` in Storybook `staticDirs`. The Proto build checks Vite
`publicDir` and Proto story mounts for overlaps. `protoPresentation()` checks only `publicDir`
for this purpose. Storybook copies `staticDirs` independently.

## Manifest

Save valid JSON. This example uses a staged image and an existing reference. Replace the example
reference ID with one from `proto refs list`.

```json
{
  "board": "brand-logo",
  "title": "Logo symbol",
  "round": {
    "question": "Which symbol reads clearly at small sizes?",
    "test": "Can you identify the shape at 16 px?",
    "avoid": "Thin strokes and fine details",
    "report": "Searched product sites for simple silhouettes.",
    "mode": "single",
    "pick": "many"
  },
  "candidates": [
    {
      "file": "basecamp.png",
      "origin": "found",
      "title": "Basecamp symbol",
      "credit": "37signals",
      "via": "Site",
      "source": "https://basecamp.com/",
      "family": "Filled silhouette",
      "tags": ["symbol"],
      "capturedAt": "2026-12-02",
      "rationale": "The filled silhouette stays clear at 16 px."
    },
    {
      "ref": "r-77d0a1f3b5c9",
      "rationale": "The wide gap keeps the two shapes distinct at 16 px."
    }
  ]
}
```

| Field                                           | Rule                                                                                                                                                                        |
| ----------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `board`                                         | Use 1 to 63 lowercase letters, digits or hyphens. Start with a letter or digit. Avoid reference IDs and Windows reserved names such as `con` or `com1`.                     |
| `title`                                         | Set the title on the first push. Later pushes keep that title.                                                                                                              |
| `spec`                                          | Optional. Use a key from `specs` in `proto.config.ts`. Set it on the first push. Omit it or use `null` on later pushes to keep the board's spec.                            |
| `round.question`                                | Required. Use at most 300 characters.                                                                                                                                       |
| `round.test`, `round.avoid`, `round.report`     | Optional. Use at most 2,000 characters for each. Use `report` to record what you searched and any limits you reached.                                                       |
| `round.mode`, `round.pick`                      | The defaults are `single` and `many`. Use `compare` for a numbered comparison. Use `one` only with `compare`.                                                               |
| `candidates`                                    | Proto accepts 1 to 60 distinct references per round. The manifest order sets the candidate numbers. Use exactly one of `file` or `ref` for each candidate.                  |
| `candidates[].file`                             | Use a path relative to the manifest. Keep the file inside `.staging/` and omit `..` path components. Proto checks the bytes for PNG, JPEG, GIF or WebP. The limit is 10 MB. |
| `candidates[].ref`                              | Use an existing reference ID in this project. Supply only the ID and the rationale. Proto keeps the existing provenance.                                                    |
| `candidates[].origin`, `title`, `credit`, `via` | Required with `file`. Use `found` for a source image and `made` for an image made for the project. Use `via` for the site, service or tool you used.                        |
| `candidates[].source`                           | Required for `found`. Optional for `made`. Use an `http` or `https` URL.                                                                                                    |
| `candidates[].family`, `tags`, `capturedAt`     | Optional with `file`. Proto groups the answer tally by `family`. Use `YYYY-MM-DD` for `capturedAt`. The default is the push date.                                           |
| `candidates[].rationale`                        | Required for every candidate. Use at most 500 characters.                                                                                                                   |

## Publish and read answers

1. Start the local gallery with `proto dev` if the project is offline.
2. Run `proto refs push proto/refs/.staging/brand-logo-r1/manifest.json --json`.
3. Give the person the `url` from the result. **Never answer for the person.** Ask them to record
   their answers in the gallery, including when they give a preference in chat.
4. Run `proto refs answers brand-logo/1 --json`. Read the notes, the `alive` candidate numbers
   and the `pending` candidate numbers. Keep pending candidates separate from No.
5. Include Yes and Maybe candidates in the next round by `ref`. Add new candidates only when
   they help answer the next question. Use [Compare kept](#compare-for-a-final-pick) if the person
   wants to narrow the same set in the gallery.
6. Cite `board/round #n` in the spec, for example `brand-logo/3 #2`. State the decision in the
   spec. A Yes records a preference for the round's question.

Use `proto refs list` to find earlier references. Use `proto refs show <reference-or-board>`
to read history before reuse. An earlier answer provides context. The new candidate starts
pending. Never edit board JSON or submit answers through the gallery API.

Use `--dry-run` to check a manifest without writing a board or an image. A dry run and a failed
manifest check each use an agent operation after Proto admits the command. For flags and result
fields, see the [CLI reference](cli.md#reference-commands).

## Compare for a final pick

Use `mode: "compare"` for a numbered comparison. With `pick: "many"`, the person can mark kept
candidates Maybe. **Done** records kept candidates as Yes or Maybe and the rest as implicit No.
Use `pick: "one"` for a final pick. The person can keep one candidate or choose **Keep none**.

The person can use **Compare kept** when at least two candidates have Yes or Maybe answers.
Proto creates a new comparison round and assigns new numbers in the original candidate order.
If the latest round already matches this action, Proto opens that round again.
Use the new round number and candidate number when you cite the choice.
