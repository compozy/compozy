# SC-007 triage comparison

Use this procedure during S23 release verification. Each comparison makes 80 billable calls. Use only an authorized provider account.

1. Create two isolated workspaces with the same profile, agent model, provider, and account.
2. Start one active instance in each workspace. Enable the background role in both.
3. Set `roles.background.model` to the agent model in the first workspace.
4. Leave the background provider and model unset in the second workspace.
5. Read the lower-priced candidate from the live account catalog with `modelcatalog.EconomyModel`.
6. In the daemon release harness, pass the real runner and the two instance IDs to the comparison.

```go
report, err := triagescore.Measure(ctx, state.backgroundModel, triagescore.Pair{
    Provider: provider, Agent: agentModel, Economy: candidate,
    AgentInstance: baselineID, EconomyInstance: candidateID,
})
```

Save the report with the release commit and date. Save no raw replies or account identifiers.
The fixture contains 40 synthetic check-ins. Ten contain active incidents. The runner receives observations without the answer key.
A proposal must cite the incident key and pass the production triage parser.
A valid escalation also counts. Review false positives and unnecessary escalations separately.

Require a nil error, 40 completed calls per model and all ten incidents found or escalated by the candidate.
For each failed or incomplete pair, keep the agent model as the default before release.
Use the provider and model IDs in the report to exclude that pair from automatic triage selection.
The comparison does not change production configuration. Repeat the comparison for each provider and candidate.
