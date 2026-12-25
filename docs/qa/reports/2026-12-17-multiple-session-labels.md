# Multiple session labels in List and Kanban

On 2026-12-17, Lea organized a release review by Needs me in the [session labels journey](../scenarios/ET-session-labels.md#multiple-groups-in-list-and-kanban).
The isolated daemon and Vite app used the multi-label branch and five seeded roots. No agent turn was required.

## Results

| Journey | Observed result | Verdict |
| --- | --- | --- |
| Group and page | At limit one, the CLI returned five threads and six memberships. Approve and Decide each counted two. | PASS |
| List | Attention first retained both copies. Selecting Decide left Approve clear. No Needs me held only the unassigned root. | PASS |
| Status swimlanes | Selecting Decide left Approve clear. A keyboard move to Feedback transferred focus. Dragging back retained Approve. | PASS |
| Label columns | Each card selected independently. All five moves returned HTTP 200 and retained Focus. | PASS |

The five column moves covered removing one of two labels, replacing a label, dropping on an assigned value, removing the last value and adding from none.
The initial drag crossed the viewport during horizontal scrolling. The repeat used a wide window with all five columns visible.
In the 390-pixel layout, the List shortens titles and the board scrolls horizontally.

## Evidence

- [List sections by Needs me, desktop light](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/01-list-desktop-light.png)
- [List sections by Needs me, desktop dark](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/02-list-desktop-dark.png)
- [List sections by Needs me, mobile light](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/03-list-mobile-light.png)
- [List sections by Needs me, mobile dark](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/04-list-mobile-dark.png)
- [Kanban columns by Needs me, desktop light](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/05-board-desktop-light.png)
- [Kanban columns by Needs me, desktop dark](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/06-board-desktop-dark.png)
- [Kanban columns by Needs me, mobile light](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/07-board-mobile-light.png)
- [Kanban columns by Needs me, mobile dark](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/compozy/compozy/multi-label-group-by/d270448-72a3fe1c/08-board-mobile-dark.png)

## Final status

PASS for four targeted journeys. The strict evidence audit found no blockers or warnings. No new product defect remained in this walk. The lab used one computer and one profile.
The browser suites and component tests cover additional cases. Automated gates run in [PR 2348](https://github.com/compozy/compozy/pull/2348).
