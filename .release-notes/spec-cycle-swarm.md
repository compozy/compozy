---
title: Follow spec delivery in Swarm
type: feature
---

The spec conductor now leads one Swarm for implementation and review. Enable Swarm before you start delivery.
Open **Swarm** in the conductor session to follow assignments, questions and results.

This replaces the experimental Spec Cycle panel and removes its attach and panel read tools.
Spec authoring and the approval page remain available without Swarm.

Back up the complete CompozyOS home before the upgrade. The first write upgrades each Swarm store to schema 26.
A schema 24 binary cannot open that store after migration 25 commits.
Use a schema 26 binary to recover the current store. An earlier backup lacks later worktree selections and pending stops.
