#!/usr/bin/env python3
"""Proves the browser login import on two signed macOS builds, with synthetic logins only.

Usage: prove.py prepare | run | cleanup. The S1 runbook of the browser login import owns the procedure.
"""

import argparse
import json
import os
import pathlib
import secrets
import shutil
import sqlite3
import sys
import time
import traceback

from lab import (
    APP, AWAY, BUILDS, CHROME, CHROME_APP, CHROME_DIR, ROOT, Home, KitError, PromptLog, ProofError, ProofFailed, Site,
    act, ask, chrome_login, claim, click, confirmed, install, owner, require_owned, run, say, stop_programs, wait_for,
)

REPOSITORY = "compozy/compozy"
TEAM = "B652LX5VLB"
RECORD_KEY_SERVICE = "CompozyOS browser logins"
SYNC_WAIT = 90  # The sync checks Chrome every 30 seconds.
RESULTS = ROOT / "results.md"
GRANT = ROOT / "chrome-key-access"  # One of the two texts below. Without this file, the proof gave no access.
REMOVE_ACCESS = """This proof gave compozy access to the Chrome key. Remove compozy from the access list of the key,
if it is there. The runbook has the steps in After the proof."""
UNKNOWN_ACCESS = """The script does not know if this proof gave compozy access to the Chrome key. Remove that access
only if compozy asked for Chrome Safe Storage in this proof and you selected Always Allow. See After the proof."""
LSREGISTER = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"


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
        identity = run("/usr/bin/codesign", "-d", "-r-", "--verbose=2", app / "Contents/Resources/runtime/compozy")
        text = identity.stdout + identity.stderr
        if f"TeamIdentifier={TEAM}" not in text or "Identifier=compozy\n" not in text:
            raise KitError(f"the daemon of build {build} does not have the CompozyOS signature")
        (target / "version").write_text(versions[build])
        say(f"Build {build}: {versions[build]}, signature and notarization are valid.")
    (BUILDS / "source").write_text(source)
    run("/usr/bin/ditto", "-x", "-k", BUILDS / "a" / "web-dist.zip", ROOT / "web")
    say("Ready. Next: prove.py run")


def discard():
    """Deletes what the last run made: programs, homes, key entry and the Chrome folder. The downloads stay."""
    require_owned()
    if CHROME_DIR.exists():
        stop_programs(CHROME)
    for name in ("update", "clean"):
        if (ROOT / name).is_dir():
            home = Home(name)
            home.quit()
            delete_record_key(home.path / "compozy.db")
    if APP.exists():
        run(LSREGISTER, "-u", APP, check=False)
    for folder in (ROOT / "update", ROOT / "clean", ROOT / "app", ROOT / "copy", AWAY, CHROME_DIR):
        if folder.exists():
            shutil.rmtree(folder)


def delete_record_key(database):
    if not database.exists():
        return
    with sqlite3.connect(database) as connection:
        query = "SELECT value FROM app_metadata WHERE key = 'browser.login.record_key_id'"
        for (account,) in connection.execute(query).fetchall():
            command = ("/usr/bin/security", "delete-generic-password", "-s", RECORD_KEY_SERVICE, "-a", account)
            if run(*command, check=False).returncode not in (0, 44):  # 44 means that the item is not there.
                raise KitError("the key of the proof is still in the login keychain")


class Proof:
    def __init__(self):
        self.site = Site()
        self.prompts = PromptLog()
        self.version = {build: (BUILDS / build / "version").read_text() for build in ("current", "a", "b")}
        self.source = (BUILDS / "source").read_text()
        self.earlier = RESULTS.read_text() + "\n" if RESULTS.exists() else ""
        self.started = time.strftime("%Y-%m-%d %H:%M")
        self.rows = []
        self.home = Home("update")
        self.serial = 0
        self.own = {}

    def value(self):
        """A new synthetic login value, so a login of an earlier step can never pass a later check."""
        self.serial += 1
        return f"v{self.serial}-{secrets.token_hex(8)}"

    def launch(self, home, build):
        home.launch(self.version[build], None if build == "current" else ROOT / "web" / "dist")

    def step(self, number, name, expected, action):
        """Runs one step. The step passes if its checks pass and both prompt counts are as expected."""
        say(f"=== Step {number}. {name}")
        start, problem, kit = self.counted, "", False
        try:
            action(start)
            self.prompts.require_alive()
        except ProofError as error:
            problem, kit = str(error), isinstance(error, KitError)
        except Exception as error:  # An error that nobody expected comes from the kit. It is never a result.
            traceback.print_exc()
            problem, kit = f"{type(error).__name__}: {error}", True
        names = "compozy, CompozyOS or Chromium"
        if self.prompts.unknown(start):
            say("The system log shows a Keychain dialog of a program that ended before the script could see its name.")
            print(f"Count it in the next answer only if the dialog named {names}.", flush=True)
        seen = int(ask(f"How many Keychain dialogs that name {names} did you see in this step?", str.isdigit))
        other = confirmed(f"Did macOS show a different dialog that names {names}, for example for files?")
        self.counted = time.monotonic()
        logged, unknown = len(self.prompts.ours(start)), len(self.prompts.unknown(start))
        privacy = len(self.prompts.since(start, "privacy"))
        if not self.prompts.works:
            logged = unknown = "not available"
        # A dialog too many is a result, also if it stopped the kit. An unknown program alone fails no step.
        finding = ""
        if other:
            finding = "macOS asked for more than the key"
        elif seen > expected and self.prompts.works and (logged, unknown) == (expected, 0):
            # The log has each dialog of the proof, so the additional one is from a different program.
            if not problem:
                problem, kit = "a program outside the proof opened a dialog. Close the CompozyOS app, then repeat", True
        elif seen > expected or self.prompts.works and logged > expected:
            finding = "macOS showed too many prompts"
        elif not problem and (seen < expected or self.prompts.works and logged + unknown < expected):
            finding = "macOS showed too few prompts"
        if finding:
            problem, kit = f"{finding}. {problem}".removesuffix(". "), False
        kind = "KIT ERROR" if kit else "PROOF FAILED"
        result = f"{kind}: {problem}" if problem else "PASS"
        self.rows.append((f"{number}. {name}", expected, logged, unknown, seen, ("no", "yes")[other], privacy, result))
        self.write()
        if problem:
            failure = (KitError if kit else ProofFailed)(problem)
            failure.step = number
            raise failure
        print("PASS", flush=True)

    def write(self):
        lines = [
            f"Run of {self.started}. "
            f"Builds: current {self.version['current']}, A {self.version['a']}, B {self.version['b']}. "
            f"macOS {run('/usr/bin/sw_vers', '-productVersion').stdout.strip()}. {self.source}", "",
            "| Step | Expected prompts | In the system log | Unknown program | Seen | Other dialog "
            "| Privacy, all programs | Result |",
            "| --- | --- | --- | --- | --- | --- | --- | --- |",
        ]
        lines += ["| " + " | ".join(str(cell).replace("|", "/") for cell in row) + " |" for row in self.rows]
        RESULTS.write_text(self.earlier + "\n".join(lines) + "\n")

    # Checks

    def expect(self, condition, message):
        if not condition:
            raise ProofFailed(message)

    def expect_state(self, state, reason=""):
        status = self.home.logins()
        found = (status.get("state"), status.get("paused_reason") or "")
        self.expect(found == (state, reason), f"the state is {found}, expected {(state, reason)}")

    def expect_site_list(self, home):
        sites = home.call("GET", "/api/browser/logins/sites?source_profile=Default")["sites"]
        self.expect(Site.CHROME in [entry["site"] for entry in sites], "the site list misses the synthetic site")

    def has_login(self, value):
        """The page only shows its cookies, so the check cannot make the login that it looks for."""
        return self.home.page(self.site, Site.CHROME).get("proof_keep") == value

    def expect_sync(self, value):
        wait_for("the changed login arrives", lambda: self.has_login(value), SYNC_WAIT, ProofFailed)

    def change_chrome_login(self):
        """Signs in again in Chrome. Returns the value that CompozyOS still has."""
        old, self.chrome = self.chrome, self.value()
        chrome_login(self.site, self.chrome)
        return old

    # Steps

    def clean_launch(self, _):
        home = Home("clean")
        try:
            install("a")
            self.launch(home, "a")
            home.supported()
            self.expect(home.logins()["state"] == "none", "a clean home has an import")
            self.expect_site_list(home)
        finally:
            home.quit()

    def current_release(self, _):
        install("current")
        self.launch(self.home, "current")
        self.home.call("POST", "/api/onboarding/complete")
        # The app reads this state only when it starts. Until then, its first-run setup covers the desktop.
        say("CompozyOS starts again without its first-run setup. Do nothing in the setup.")
        self.home.quit()
        self.launch(self.home, "current")
        self.home.call("POST", "/api/browser-profiles", {"id": "dormant", "name": "Dormant"})
        for profile in ("dormant", "default"):
            self.own[profile] = self.value()
            self.home.page(self.site, Site.OWN, "login", profile, value=self.own[profile])
            # The next start loads this page again. It only shows cookies, so it cannot hide a lost login.
            if self.home.page(self.site, Site.OWN, profile=profile).get("proof_keep") != self.own[profile]:
                raise KitError(f"the current release has no synthetic login ({profile})")
        self.home.close_tab("dormant")
        time.sleep(35)  # Chromium writes its cookies every 30 seconds.
        self.home.quit()
        # Step 3 can then find this login only in the old browser files. The profile default keeps its saved copy.
        self.home.drop_checkpoint("dormant")

    def update(self, _):
        install("a")
        self.launch(self.home, "a")
        say("CompozyOS installs its Chromium for background pages.")
        self.home.install_chromium()
        for profile in ("default", "dormant"):
            cookies = self.home.page(self.site, Site.OWN, profile=profile)
            self.expect(cookies.get("proof_keep") == self.own[profile], f"the update lost a login ({profile})")
        self.home.close_tab("dormant")
        self.home.supported()
        self.expect_state("none")
        self.expect_site_list(self.home)

    def relaunch(self, _):
        self.home.quit()
        self.launch(self.home, "a")
        self.home.supported()
        self.expect_state("none")
        self.expect_site_list(self.home)

    def allow_once(self, _):
        act(
            "1. In CompozyOS, open Settings, Browser. In the row Chrome logins, select Import from Chrome.\n"
            "   Keep the selection Keep in sync.\n"
            "2. In the macOS dialog, type your password and select ALLOW. Do NOT select Always Allow.\n"
            "3. Remember the program name that the dialog shows."
        )
        ended = ("active", "paused", "imported")
        wait_for("the import ends", lambda: self.home.logins()["state"] in ended, 120, ProofFailed)
        if self.home.logins()["state"] == "active":
            if not confirmed("Did macOS show a dialog in which compozy asks for Chrome Safe Storage?"):
                GRANT.unlink()
                raise KitError("compozy had access to the Chrome key before this proof. Do not remove that access")
            GRANT.write_text(REMOVE_ACCESS)
            if confirmed("Did you select Always Allow in that dialog?"):
                raise KitError("this proof gave compozy lasting access, but this step needs a key without it")
            raise ProofFailed("Allow gave compozy lasting access")
        self.expect_state("paused", "key_access")
        self.program = ask("Which program name did the dialog show?", bool)
        cookies = self.home.page(self.site, Site.CHROME)
        self.expect(cookies.get("proof_keep") == self.chrome, "the imported login does not work in Default")
        self.expect(cookies.get("proof_session") == self.chrome, "the session cookie did not arrive")
        old = self.change_chrome_login()
        # A paused sync does not read the key. This switch makes one silent read, and the state proves it.
        self.home.sync(False)
        self.expect_state("imported")
        say("CompozyOS now reads the Chrome key without access. No dialog may open. Wait 40 seconds.")
        self.home.sync(True)
        time.sleep(40)
        self.expect_state("paused", "key_access")
        self.expect(self.has_login(old), "the login changed without access to the Chrome key")

    def expect_open_dialog(self):
        """The other work tests something only while the operation waits for the answer of the operator."""
        if self.home.logins()["state"] == "importing":
            return
        if confirmed("Is the macOS dialog still open?"):
            raise ProofFailed("the operation ended while its dialog was open")
        raise KitError("the dialog got an answer before the script asked for it")

    def confirm_dialog(self):
        """The log does not name the item of a dialog, so only the operator can say that it is the correct one."""
        if not confirmed("Is the macOS dialog in which compozy asks for Chrome Safe Storage open now?"):
            raise KitError("the dialog for the Chrome key is not open, so this step proves nothing")

    def open_prompt(self, start):
        self.change_chrome_login()
        click(
            "1. In CompozyOS, open Settings, Browser. In the row Chrome logins, select Allow sync.\n"
            "2. LEAVE the macOS dialog open. This script tells you when to answer."
        )
        wait_for("you select Allow sync", lambda: self.home.logins()["state"] == "importing", 600, show=True)
        if self.prompts.works:
            shown = lambda: self.prompts.ours(start) or self.prompts.unknown(start)
            wait_for("macOS shows the dialog", shown, 60, ProofFailed)
        say("Wait until you see the macOS dialog. Leave it open. Then answer this question.")
        self.confirm_dialog()
        self.expect_open_dialog()
        say("The dialog is open. A status, a site list and a background page must not open a second one. Wait.")
        self.expect_site_list(self.home)
        _, tab = self.home.background_page(self.site, Site.CHROME)
        self.home.close(tab)
        for _ in range(40):
            self.expect_open_dialog()
            time.sleep(1)
        self.confirm_dialog()
        self.expect(len(self.prompts.ours(start)) < 2, "a second dialog opened")
        act("Now type your password in the macOS dialog, and select ALWAYS ALLOW.")
        wait_for("the sync is active", lambda: self.home.logins()["state"] == "active", 120, ProofFailed)
        GRANT.write_text(REMOVE_ACCESS)
        self.expect_sync(self.chrome)

    def always_allow(self, _):
        self.change_chrome_login()
        self.expect_sync(self.chrome)
        self.expect_state("active")

    def locked_keychain(self, _):
        keychain = run("/usr/bin/security", "login-keychain").stdout.strip().strip('"')
        self.home.sync(False)
        self.expect_state("imported")
        old = self.change_chrome_login()
        self.expect(self.has_login(old), "the login changed while the sync was off")
        synced = self.home.logins()["last_synced_at"]
        input("The script locks your login keychain for one minute. Other programs can ask for it. Press Enter. ")
        locked = time.monotonic()
        # The proof changes only the lock. It reads no item of the operator.
        run("/usr/bin/security", "lock-keychain", keychain)
        try:
            self.home.sync(True)
            time.sleep(60)
            # These facts come from the time of the lock. After the unlock, the sync copies the login at once.
            prompts, status = self.prompts.ours(locked), self.home.logins()
            kept = self.has_login(old)
        finally:
            click("Type your password here in Terminal to unlock the login keychain.")
            while os.spawnl(os.P_WAIT, "/usr/bin/security", "security", "unlock-keychain", keychain) != 0:
                print("Try again.", flush=True)
        self.expect(not prompts, "a silent read opened a dialog with a locked keychain")
        self.expect(status["last_synced_at"] == synced, "a sync succeeded with a locked keychain")
        self.expect(status.get("paused_reason") != "key_access", "a locked keychain removed the access to the key")
        self.expect(kept, "the login changed with a locked keychain")
        self.expect_sync(self.chrome)
        self.expect_state("active")

    def second_version(self, _):
        self.home.quit()
        install("b")
        self.launch(self.home, "b")
        # Version A stored the state, so only a login that arrives now proves the access of version B.
        self.change_chrome_login()
        self.expect_sync(self.chrome)
        self.expect_state("active")
        self.expect(not self.home.logins()["needs_macos_prompt"], "the new version needs a new prompt")

    def headless_files(self, _):
        cookies, tab = self.home.background_page(self.site, Site.CHROME)
        self.expect(cookies.get("proof_keep") == self.chrome, "Agents does not have the login")
        self.expect(cookies.get("proof_session") == self.chrome, "Agents does not have the session cookie")
        time.sleep(35)
        for name in ("proof_keep", "proof_session"):
            self.expect(self.home.headless_rows(name) == 0, f"{name} is in a headless file while the page is open")
        renewed = self.value()
        _, second = self.home.background_page(self.site, Site.CHROME, "renew", value=renewed)
        # Without this row, the last check proves nothing.
        wait_for("Chromium writes the renewed cookie", lambda: self.home.headless_rows("proof_keep") == 1, 60)
        self.home.close(tab)
        self.home.close(second)
        wait_for("the renewed cookie leaves", lambda: self.home.headless_rows("proof_keep") == 0, 90, ProofFailed)
        self.expect(self.home.headless_rows("proof_session") == 0, "proof_session is in a headless file at the end")
        cookies, tab = self.home.background_page(self.site, Site.CHROME)
        self.home.close(tab)
        self.expect(cookies.get("proof_keep") == renewed, "the renewed login is lost")

    def run(self):
        try:
            self.prompts.control()
            if not self.prompts.works:
                say("The system log does not show prompts on this macOS version. Your own count decides each step.")
            self.counted = time.monotonic()
            GRANT.write_text(UNKNOWN_ACCESS)  # From here, a stop at any time leaves the correct text for cleanup.
            self.chrome = self.value()
            chrome_login(self.site, self.chrome)
            steps = (
                ("Clean launch, first status and site list", 0, self.clean_launch),
                ("Current release with two synthetic logins", 0, self.current_release),
                ("Update from the current release, old logins, status and site list", 0, self.update),
                ("Relaunch", 0, self.relaunch),
                ("Import with Allow, then a silent read without access", 1, self.allow_once),
                ("Allow sync, other work during the open prompt, Always Allow", 1, self.open_prompt),
                ("Sync with the access", 0, self.always_allow),
                ("Locked keychain", 0, self.locked_keychain),
                ("Update to the second signed version", 0, self.second_version),
                ("Headless files", 0, self.headless_files),
            )
            for number, (name, expected, action) in enumerate(steps, 1):
                self.step(number, name, expected, action)
            say(f"PROOF PASSED. The dialog named the program: {self.program}. Next: After the proof, in the runbook.")
        finally:
            self.prompts.stop()
            if self.rows:
                say(f"Results: {RESULTS}")


def prove():
    if not os.environ.get("COMPOZY_ACCOUNT_TOKEN"):
        raise KitError("set COMPOZY_ACCOUNT_TOKEN. The runbook has the command")
    if not (ROOT / "web").is_dir():  # This is the last work of prepare.
        raise KitError("the downloads are not complete. Run cleanup, then prepare")
    act("Close the window of your installed CompozyOS app. Its dialogs look the same. Do not stop its daemon.")
    discard()
    claim(CHROME_DIR, owner(ROOT))
    if GRANT.exists():
        click(GRANT.read_text())
        if not confirmed("Is the Chrome key now without access from this proof?"):
            raise KitError("the proof needs a Chrome key without access from an earlier run")
        GRANT.unlink()
    Proof().run()


def cleanup():
    """Deletes only what the proof made. The access to the Chrome key needs a manual step."""
    discard()
    if not ROOT.exists():
        raise KitError("the proof folder and its record of the access do not exist. See After the proof in the runbook")
    text = GRANT.read_text() if GRANT.exists() else "The proof got no access to the Chrome key. Do not change it."
    if RESULTS.exists():
        name = time.strftime("compozy-login-proof-results-%Y-%m-%d-%H%M%S.md")
        with open(pathlib.Path.home() / "Desktop" / name, "x") as kept:  # This never replaces a file.
            kept.write(RESULTS.read_text())
        say(f"The results are in {kept.name}")
    shutil.rmtree(ROOT)
    click(f"{text}\nThen revoke the account token. The runbook has the command.")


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
            raise KitError("the proof needs a Mac with Apple silicon")
        {"prepare": lambda: prepare(options), "run": prove, "cleanup": cleanup}[options.command]()
    except ProofError as error:
        place = f" in step {error.step}" if error.step else ""
        if isinstance(error, ProofFailed):
            print(f"\n❌ PROOF FAILED{place}: {error}\nStop here. Send the results to the lead.", file=sys.stderr)
            return 1
        print(f"\n🔧 KIT ERROR{place}: {error}\nThis is not a result of the proof.", file=sys.stderr)
        if options.command == "run":
            print("Send this text to the lead. Then you can use run again, without a new download.", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
