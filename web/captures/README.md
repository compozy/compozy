# Browser captures

This branch is a throwaway. A push builds Storybook and the prototype gallery, and captures the
screens in `shots.json`. Each member has an artifact, `captures-<member>`,
with the PNG files, the sheets and `report.json`. The prefix of a name selects the member.

An entry of `shots.json`:

- `name`: the prefix of the file names. It is unique.
- `story`: optional, the Storybook story id.
- `proto`: optional, `{ "slug", "state" }`. The run captures this prototype screen also, and makes
  one sheet for each width with the prototype above the story.
- `height`: optional, the height of the viewport. The default is 900.
- `themes`, `widths`, `locales`: optional. The defaults are `["dark", "light"]`,
  `[390, 1396, 2221]` and `["en"]`. The prototypes have English text only.
- `ready`: optional, a CSS selector that must be visible before the capture.
