#!/usr/bin/env python3
"""Proves the browser login import on two signed macOS builds, with synthetic logins only.

Usage: prove.py prepare | run | cleanup. The S1 runbook of the browser login import owns the procedure.
"""

import argparse
import os
import pathlib
import secrets
import shutil
import sqlite3
import sys
import time

from lab import (
    APP, BUILDS, CHROME_APP, CHROME_DIR, ROOT, Home, PromptLog, ProofError, Site,
    ask, chrome_login, click, confirmed, install, run, say, stop_programs, wait_for,
)

REPOSITORY = "compozy/compozy"
TEAM = "B652LX5VLB"
RECORD_KEY_SERVICE = "CompozyOS browser logins"
AGENTS = "compozy_agents"
SYNC_WAIT = 90  # The sync checks Chrome every 30 seconds.
LSREGISTER = (
    "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
)


def prepare(options):
    if ROOT.exists() or CHROME_DIR.exists():
        raise ProofError("an earlier proof exists. Run cleanup first")
    if not CHROME_APP.is_dir():
        raise ProofError("Google Chrome is not in /Applications")
    ROOT.mkdir(mode=0o700)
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
        identity = run("/usr/bin/codesign", "-d", "-r-", "--verbose=2", app / "Contents/Resources/runtime/compozy")
        text = identity.stdout + identity.stderr
        if f"TeamIdentifier={TEAM}" not in text or "Identifier=compozy\n" not in text:
            raise ProofError(f"the daemon of build {build} does not have the CompozyOS signature")
        (target / "version").write_text(versions[build])
        say(f"Build {build}: {versions[build]}, signature and notarization are valid.")
    run("/usr/bin/ditto", "-x", "-k", BUILDS / "a" / "web-dist.zip", ROOT / "web")
    say("Ready. Next: prove.py run")


class Proof:
    def __init__(self):
        self.site = Site()
        self.prompts = PromptLog()
        self.version = {build: (BUILDS / build / "version").read_text() for build in ("current", "a", "b")}
        self.rows = []
        self.home = Home("update")
        self.serial = 0

    def value(self):
        """A new synthetic login value."""
        self.serial += 1
        return f"v{self.serial}-{secrets.token_hex(8)}"

    def launch(self, home, build):
        home.launch(self.version[build], None if build == "current" else ROOT / "web" / "dist")

    def step(self, name, expected, action):
        """Runs one step. The step passes if its checks pass and both prompt counts are as expected."""
        say(f"=== {name}")
        start, failure = time.monotonic(), ""
        try:
            action(start)
        except (ProofError, OSError, KeyError, ValueError, sqlite3.Error) as error:
            failure = f"{type(error).__name__}: {error}"
        self.prompts.require_alive()
        logged = len(self.prompts.ours(start)) if self.prompts.works else None
        privacy = len(self.prompts.since(start, "privacy"))
        names = "compozy, CompozyOS or Chromium"
        seen = int(ask(f"How many Keychain dialogs that name {names} did you see in this step?", str.isdigit))
        if not failure and (seen != expected or logged not in (None, expected)):
            failure = "the number of prompts is wrong"
        other = confirmed(f"Did macOS show a different dialog that names {names}, for example for files?")
        if not failure and other:
            failure = "macOS asked for more than the key"
        logged = "not available" if logged is None else logged
        result = f"FAIL: {failure}" if failure else "PASS"
        self.rows.append((name, expected, logged, seen, "yes" if other else "no", privacy, result))
        self.write()
        print(self.rows[-1][-1], flush=True)
        if failure:
            raise ProofError(f"stop at the first failure: {name}")

    def write(self):
        lines = [
            f"Builds: current {self.version['current']}, A {self.version['a']}, B {self.version['b']}. "
            f"macOS {run('/usr/bin/sw_vers', '-productVersion').stdout.strip()}.", "",
            "| Step | Expected prompts | In the system log | Seen | Other dialog | Privacy, all programs | Result |",
            "| --- | --- | --- | --- | --- | --- | --- |",
        ]
        lines += ["| " + " | ".join(str(cell).replace("|", "/") for cell in row) + " |" for row in self.rows]
        (ROOT / "results.md").write_text("\n".join(lines) + "\n")

    # Checks

    def expect(self, condition, message):
        if not condition:
            raise ProofError(message)

    def expect_state(self, state, reason=""):
        status = self.home.logins()
        found = (status.get("state"), status.get("paused_reason") or "")
        self.expect(found == (state, reason), f"the state is {found}, expected {(state, reason)}")

    def has_login(self, value, cookie="proof_keep", profile="default", runtime="desktop"):
        cookies, tab = self.home.visit(
            self.site, self.site.url(Site.CHROME, "show", tag="check"), "check", profile, runtime
        )
        self.home.close(tab)
        return cookies.get(cookie) == value

    def wait_for_dialog(self, start):
        if self.prompts.works:
            wait_for("the dialog opens", lambda: self.prompts.ours(start), 600)
        else:
            input("Press Enter when the macOS dialog is open. ")

    def expect_sync(self, value):
        """A changed login of Chrome arrives without a click."""
        wait_for("the changed login arrives", lambda: self.has_login(value), SYNC_WAIT)

    # Steps

    def clean_launch(self, _):
        home = Home("clean")
        try:
            install("a")
            self.launch(home, "a")
            home.supported()
            self.expect(home.logins()["state"] == "none", "a clean home has an import")
        finally:
            home.quit()

    def current_release(self, _):
        install("current")
        self.launch(self.home, "current")
        self.home.call("POST", "/api/onboarding/complete")
        self.home.call("POST", "/api/browser-profiles", {"id": "dormant", "name": "Dormant"})
        self.own = {"default": self.value(), "dormant": self.value()}
        for profile, value in self.own.items():
            url = self.site.url(Site.OWN, "login", value=value, tag=profile)
            _, tab = self.home.visit(self.site, url, profile, profile)
            if profile == "dormant":
                self.home.close(tab)
        time.sleep(35)  # Chromium writes its cookies every 30 seconds.
        self.home.quit()

    def update(self, _):
        self.chrome = self.value()
        chrome_login(self.site, self.chrome)
        install("a")
        self.launch(self.home, "a")
        say("CompozyOS downloads its Chromium for background pages.")
        self.home.call("POST", "/api/browser/engine/install", {}, timeout=420)
        for profile, value in self.own.items():
            url = self.site.url(Site.OWN, "show", tag="own")
            cookies, _ = self.home.visit(self.site, url, "own", profile)
            self.expect(cookies.get("proof_keep") == value, f"the update lost a login ({profile})")
        self.home.supported()
        self.expect_state("none")
        sites = self.home.call("GET", "/api/browser/logins/sites?source_profile=Default")["sites"]
        self.expect(Site.CHROME in [entry["site"] for entry in sites], "the site list misses the synthetic site")

    def relaunch(self, _):
        self.home.quit()
        self.launch(self.home, "a")
        self.expect_state("none")

    def allow_once(self, start):
        click(
            "1. In CompozyOS, open Settings, Browser. In the row Chrome logins, select Import from Chrome.\n"
            "   Keep the selection Keep in sync.\n"
            "2. In the macOS dialog, type your password and select ALLOW. Do NOT select Always Allow.\n"
            "3. Remember the program name that the dialog shows."
        )
        wait_for("the import ends", lambda: self.home.logins()["state"] in ("active", "paused", "imported"), 900)
        if self.prompts.works and not self.prompts.ours(start):
            raise ProofError("no prompt. An older grant exists. Remove it, as the runbook says, and start again")
        self.program = ask("Which program name did the dialog show?", bool)
        self.expect_state("paused", "key_access")
        self.expect(self.has_login(self.chrome), "the imported login does not work in Default")
        self.expect(self.has_login(self.chrome, "proof_session"), "the session cookie did not arrive")
        chrome_login(self.site, self.value())
        say("The sync now runs without a grant for 90 seconds. No dialog may open.")
        time.sleep(SYNC_WAIT)
        self.expect_state("paused", "key_access")

    def open_prompt(self, start):
        self.chrome = self.value()
        chrome_login(self.site, self.chrome)
        click(
            "1. In CompozyOS, open Settings, Browser. In the row Chrome logins, select Allow sync.\n"
            "2. LEAVE the macOS dialog open. This script tells you when to answer."
        )
        self.wait_for_dialog(start)
        say("The dialog is open. A status, a background page and the sync must not open a second one. Wait 40 seconds.")
        self.home.logins()
        _, tab = self.home.visit(self.site, self.site.url(Site.CHROME, "show", tag="wait"), "wait", AGENTS, "headless")
        self.home.close(tab)
        time.sleep(40)
        self.expect(not self.prompts.works or len(self.prompts.ours(start)) == 1, "a second dialog opened")
        click("Now type your password and select ALWAYS ALLOW.")
        wait_for("the sync is active", lambda: self.home.logins()["state"] == "active", 600)
        self.expect_sync(self.chrome)

    def always_allow(self, _):
        self.chrome = self.value()
        chrome_login(self.site, self.chrome)
        self.expect_sync(self.chrome)
        self.expect_state("active")

    def locked_keychain(self, _):
        keychain = run("/usr/bin/security", "login-keychain").stdout.strip().strip('"')
        old, self.chrome = self.chrome, self.value()
        self.home.sync(False)
        chrome_login(self.site, self.chrome)
        input("The script locks your login keychain for one minute. Other programs can ask for it. Press Enter. ")
        locked = time.monotonic()
        # The proof changes only the lock. It reads no item of the operator.
        run("/usr/bin/security", "lock-keychain", keychain)
        try:
            self.home.sync(True)
            time.sleep(60)
            own = self.prompts.ours(locked)
        finally:
            click("Type your password here in Terminal to unlock the login keychain.")
            while os.spawnl(os.P_WAIT, "/usr/bin/security", "security", "unlock-keychain", keychain) != 0:
                print("Try again.", flush=True)
        self.expect(not own, "a silent read opened a dialog with a locked keychain")
        self.expect(not self.has_login(self.chrome), "the login changed with a locked keychain")
        self.expect(self.has_login(old), "the locked keychain removed a login")
        self.expect_sync(self.chrome)

    def second_version(self, _):
        self.home.quit()
        install("b")
        self.launch(self.home, "b")
        self.expect_state("active")
        self.expect(not self.home.logins().get("needs_macos_prompt"), "the new version needs a new prompt")
        self.chrome = self.value()
        chrome_login(self.site, self.chrome)
        self.expect_sync(self.chrome)

    def headless_files(self, _):
        url = self.site.url(Site.CHROME, "show", tag="open")
        cookies, tab = self.home.visit(self.site, url, "open", AGENTS, "headless")
        self.expect(cookies.get("proof_keep") == self.chrome, "Agents does not have the login")
        self.expect("proof_session" in cookies, "Agents does not have the session cookie")
        time.sleep(35)
        for name in ("proof_keep", "proof_session"):
            self.expect(self.home.headless_rows(name) == 0, f"{name} is in a headless file while the page is open")
        renewed = self.value()
        _, second = self.home.visit(
            self.site, self.site.url(Site.CHROME, "renew", value=renewed, tag="renew"), "renew", AGENTS, "headless"
        )
        # Without this row the last check would prove nothing.
        wait_for("Chromium writes the renewed cookie", lambda: self.home.headless_rows("proof_keep") == 1, 60)
        self.home.close(tab)
        self.home.close(second)
        wait_for("the renewed cookie leaves the live rows", lambda: self.home.headless_rows("proof_keep") == 0, 90)
        self.expect(self.has_login(renewed, profile=AGENTS, runtime="headless"), "the renewed login is lost")

    def run(self):
        self.prompts.control()
        if not self.prompts.works:
            say("The system log does not show prompts on this macOS version. Your own count decides each step.")
        try:
            self.step("1. Clean launch and first status", 0, self.clean_launch)
            self.step("2. Current release with two synthetic logins", 0, self.current_release)
            self.step("3. Update from the current release, old logins, status and site list", 0, self.update)
            self.step("4. Relaunch", 0, self.relaunch)
            self.step("5. Import with Allow, then silent reads without a grant", 1, self.allow_once)
            self.step("6. Allow sync, silent reads during the open prompt, Always Allow", 1, self.open_prompt)
            self.step("7. Sync with the grant", 0, self.always_allow)
            self.step("8. Locked keychain", 0, self.locked_keychain)
            self.step("9. Update to the second signed version", 0, self.second_version)
            self.step("10. Headless files", 0, self.headless_files)
            say(f"All steps passed. The dialog named the program: {self.program}")
        finally:
            say(f"Results: {ROOT / 'results.md'}")
            say("Next: prove.py cleanup, then the manual steps of the runbook.")


def cleanup():
    """Deletes only what the proof made. The grant in the Keychain needs a manual step."""
    stop_programs(f"{CHROME_APP}/Contents/MacOS/Google Chrome --user-data-dir={CHROME_DIR}")
    for name in ("update", "clean"):
        if not (ROOT / name).is_dir():
            continue
        home = Home(name)
        home.quit()
        database = home.path / "compozy.db"
        if database.exists():
            with sqlite3.connect(database) as connection:
                query = "SELECT value FROM app_metadata WHERE key = 'browser.login.record_key_id'"
                for (account,) in connection.execute(query).fetchall():
                    command = ("/usr/bin/security", "delete-generic-password", "-s", RECORD_KEY_SERVICE, "-a", account)
                    if run(*command, check=False).returncode not in (0, 44):  # 44 means that the item is not there.
                        raise ProofError("the key of the proof is still in the login keychain")
    if APP.exists():
        run(LSREGISTER, "-u", APP, check=False)
    results = ROOT / "results.md"
    if results.exists():
        kept = pathlib.Path.home() / "Desktop" / "compozy-login-proof-results.md"
        shutil.copy(results, kept)
        say(f"The results are in {kept}")
    for folder in (ROOT, CHROME_DIR):
        if folder.exists():
            shutil.rmtree(folder)
    click("Remove the Keychain grant and revoke the account token. The runbook has both steps.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    download = commands.add_parser("prepare", help="download and check the three signed builds")
    download.add_argument("--current", required=True, help="version of the current release, without v")
    for build in ("a", "b"):
        download.add_argument(f"--run-{build}", required=True, help="ID of the signing check run")
        download.add_argument(f"--version-{build}", required=True, help="version of that run")
    commands.add_parser("run", help="run the proof")
    commands.add_parser("cleanup", help="delete everything that the proof made")
    options = parser.parse_args()
    try:
        if sys.platform != "darwin" or os.uname().machine != "arm64":
            raise ProofError("the proof needs a Mac with Apple silicon")
        if options.command == "prepare":
            prepare(options)
        elif options.command == "cleanup":
            cleanup()
        else:
            if not os.environ.get("COMPOZY_ACCOUNT_TOKEN"):
                raise ProofError("set COMPOZY_ACCOUNT_TOKEN. The runbook has the command")
            if not BUILDS.exists():
                raise ProofError("run prepare first")
            Proof().run()
    except ProofError as error:
        print(f"error: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
