# Dependency maintenance

Maintainers start updates for the Bun workspace, Go modules, adapter locks and GitHub Actions.
Keep automatic version pull requests disabled.
Review each lockfile change and the CI results for the pull request.
Keep adapter package versions in sync with the daemon.
Update each third-party action by commit and keep its release tag in the adjacent comment.

## Versions that need an upstream release

Review these constraints on 2027-01-08 and after each upstream release.
The table records package constraints. It does not suppress alerts.

| Owner | Constraint | Review before merging |
| --- | --- | --- |
| Electron Builder and Electron Updater | The packages constrain tar and semver to older ranges. | Build the desktop installers and exercise an update. |
| Velite | The site generator needs sharp 0.34.x. | Build the site and inspect generated images. |
| Mobile | The phone dependencies constrain css-select. | Run both native builds. |
| Hey API | The generator pins js-yaml, cross-spawn, and semver. | Regenerate the client and inspect the contract diff. |
| Remotion | The renderer pins semver. | Exercise the video render. |

Upgrade each owner when it accepts the newer dependency.
Keep unrelated major versions separate.
