"""Downloads the three signed builds of the login import proof, and checks their source and their signature."""

import json
import secrets
from pathlib import Path

from lab import BUILDS, CHROME_APP, CHROME_DIR, ROOT, KitError, claim, require_owned, run, say

REPOSITORY = "compozy/compozy"
DAEMON_REQUIREMENT = Path(__file__).resolve().parents[2] / "internal/macsec/daemon.requirement"


def source_of_builds(options):
    """Step 9 proves something only with two builds of one commit that have different versions."""
    runs = (options.run_a, options.run_b)
    if runs[0] == runs[1] or len({options.current, options.version_a, options.version_b}) != 3:
        raise KitError("the two run IDs and the three versions must be different")
    view = ("gh", "run", "view", "--repo", REPOSITORY, "--json", "headSha,conclusion")
    facts = [json.loads(run(*view, number).stdout) for number in runs]
    if any(fact["conclusion"] != "success" for fact in facts):
        raise KitError("the two runs must be complete and green")
    if facts[0]["headSha"] != facts[1]["headSha"]:
        raise KitError("the two runs have different commits")
    return f"Commit of A and B: {facts[0]['headSha']}, from the runs {runs[0]} and {runs[1]}."


def prepare(options):
    require_owned()
    if ROOT.exists() or CHROME_DIR.exists():
        raise KitError("an earlier proof exists. Run cleanup first")
    if not CHROME_APP.is_dir():
        raise KitError("Google Chrome is not in /Applications")
    requirement = DAEMON_REQUIREMENT.read_text(encoding="utf-8").strip()
    if not requirement:
        raise KitError("The daemon signature requirement is empty.")
    source = source_of_builds(options)
    mark = secrets.token_hex(16)
    for folder in (ROOT, CHROME_DIR):
        claim(folder, mark)
    current = f"CompozyOS-{options.current}-mac-arm64.zip"
    downloads = {
        "current": ("release", "download", f"v{options.current}", "--pattern", current),
        "a": ("run", "download", options.run_a, "--name", f"macos-signing-check-{options.version_a}"),
        "b": ("run", "download", options.run_b, "--name", f"macos-signing-check-{options.version_b}"),
    }
    versions = {"current": options.current, "a": options.version_a, "b": options.version_b}
    for build, command in downloads.items():
        target = BUILDS / build
        target.mkdir(parents=True)
        run("gh", *command, "--repo", REPOSITORY, "--dir", target)
        run("/usr/bin/ditto", "-x", "-k", target / f"CompozyOS-{versions[build]}-mac-arm64.zip", target)
        app = next(target.glob("*.app"))
        run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
        run("/usr/sbin/spctl", "--assess", "--type", "execute", app)
        run("/usr/bin/codesign", "--verify", "--strict", f"-R={requirement}", app / "Contents/Resources/runtime/compozy")
        (target / "version").write_text(versions[build])
        say(f"Build {build}: {versions[build]}, signature and notarization are valid.")
    (BUILDS / "source").write_text(source)
    run("/usr/bin/ditto", "-x", "-k", BUILDS / "a" / "web-dist.zip", ROOT / "web")
    say("Ready. Next: prove.py run")
