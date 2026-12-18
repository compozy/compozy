## 0.8.11 - 2026-12-18

### Bug Fixes

- Keep the label picker next to a regrouped session row (#2338)
- Inject deterministic host load in IT-091 placement test (#2324)
- Stabilize archived session lists and honor label group controls (#2346)
- Finish large session history upgrades at CompozyOS boot (#2334)
- Preserve session messages and report failed Swarm wakes (#2347)
- Recover sign-in after sleep and stabilize Windows providers and sessions (#2351)
- Classify standard extension RPC errors as deterministic tool failures (#2331)
- List checkout rewind recovery in the User-scope migration inventory
- Render each session row once beside the Needs you and Pinned tabs
- Keep rewind file restore and checkpoint search selection usable
- Resume crashed sessions beside unverified checkout writers
- Split the Sessions API reference page under the Vercel size limit
- Keep title children from blocking rewind and restore Needs you root context
- Keep the sessions sheet closed when a window becomes phone width
- Keep a root thread when the Needs you tab shows all its children
- Type the Needs you dedupe test threads as SessionThreadModel

### Features

- Show session labels on the CompozyOS landing page (#2341)
- Group sessions by multiple labels in List and Kanban (#2348)
- Unify always-on agents, scheduled responsibilities, and read-only previews (#2352)
- Add CompozyOS session checkpoint rewind and shadow Git file restore (#2350)
- Answer clarification questions with multiple choices (#2238)
- Simplify the session header (#2353)

### Testing

- Expect unpicked always-on proposals to need the operator
- Keep unrelated IT-006 cases on their own Needs you fixtures
- Wait for the session actions menu to close after an item click
