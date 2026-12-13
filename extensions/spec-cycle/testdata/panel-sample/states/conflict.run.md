# Run

- Owner: sess-conductor
- Integration: worktree .compozy/worktrees/billing-export, branch feat/billing-export
- Plan: accepted
- Budget tokens: 3000000
- S1 | sess-builder-s1 | worktree .compozy/worktrees/s1 | source a1b2c31 | integrated e4f5a61
- S2 | sess-builder-s2 | worktree .compozy/worktrees/s2 | source a1b2c32 | integrated e4f5a62
- S3 | sess-builder-s3 | worktree .compozy/worktrees/s3 | source a1b2c33 | integrated e4f5a63
- S4 | sess-builder-s4 | worktree .compozy/worktrees/s4 | source a1b2c34 | integrated e4f5a64
- S5 | sess-builder-s5 | worktree .compozy/worktrees/s5 | source a1b2c35 | integrating
- S6 | sess-builder-s6 | worktree .compozy/worktrees/s6 | running
- S8 | sess-builder-s8 | worktree .compozy/worktrees/s8 | running
- Repair: combine | S5 | 2026-12-10T17:41:00Z | Polling routes changed in two parts
- Overlap: internal/billing/export_routes.go | S4 | 88-114 | open
- Overlap: internal/billing/export_routes.go | S5 | 92-120 | open
- Overlap: internal/billing/export_queue.go | S5 | 12-30 | resolved
