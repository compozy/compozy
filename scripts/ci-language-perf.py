#!/usr/bin/env python3
"""Summarize the independent language samples from the existing performance lane."""
import json
import os
from pathlib import Path
from statistics import median

output = Path('.tmp/playwright')
samples = [json.loads(path.read_text()) for path in
           sorted((output / 'test-results').glob('*/language-performance.json'))]
summary = ['### Language performance', '| Language | Stage | Metric | Median |', '| --- | --- | --- | --- |']
for locale in ('en', 'pt-BR'):
    selected = [entry for entry in samples if entry['locale'] == locale]
    if sorted(entry['sample'] for entry in selected) != list(range(5)):
        raise RuntimeError(f'Expected five independent language samples for {locale}.')
    for stage in ('cold', 'warm', 'change'):
        for metric in selected[0][stage]:
            value = median(entry[stage][metric] for entry in selected)
            summary.append(f'| {locale} | {stage} | {metric} | {value:.2f} |')
(output / 'language-samples.json').write_text(json.dumps(samples, indent=2))
report = '\n'.join(summary) + '\n'
print(report)
if os.environ.get('GITHUB_STEP_SUMMARY'):
    with open(os.environ['GITHUB_STEP_SUMMARY'], 'a') as target:
        target.write(report)
