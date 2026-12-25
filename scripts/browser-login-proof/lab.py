"""Isolated parts of the login import proof: synthetic sites, prompt detection, CompozyOS and Chrome.

Everything lives in ROOT and CHROME_DIR. Nothing here opens the Chrome profile, the CompozyOS home or the app
of the operator.
"""

import html
import http.client
import http.server
import itertools
import json
import os
import pathlib
import re
import secrets
import shutil
import socket
import sqlite3
import subprocess
import threading
import time
import urllib.parse

# macOS limits a socket path to 104 bytes, so the root is short.
ROOT = pathlib.Path("/private/tmp/compozy-login-proof")
APP = ROOT / "app" / "CompozyOS.app"
BUILDS = ROOT / "builds"
CHROME_APP = pathlib.Path("/Applications/Google Chrome.app")
# The folder is beside the real one, so the same parent folders apply.
CHROME_DIR = pathlib.Path.home() / "Library/Application Support/Google/CompozyOS Login Proof"
# Only the disposable Chrome. The second argument ends the folder name, so a folder with a longer name does not match.
CHROME = f"{CHROME_APP}/Contents/MacOS/Google Chrome --user-data-dir={CHROME_DIR} --no-first-run"
AGENTS = "compozy_agents"
BROWSERS = "/api/workspaces/@user/browsers"
AWAY = ROOT / "chrome-away"  # The disposable folder is here for a moment, while the script tests the daemon.
MARK = "compozy-login-proof-owner"  # The proof writes this file in each folder that it makes.


class ProofError(Exception):
    """The run stops here."""

    step = None


class KitError(ProofError):
    """The kit could not do its work. It says nothing about CompozyOS."""


class ProofFailed(ProofError):
    """CompozyOS did not do what the proof expects."""


def run(*command, check=True, **options):
    result = subprocess.run([str(part) for part in command], capture_output=True, text=True, **options)
    if check and result.returncode != 0:
        raise KitError(f"{command[0]} failed with status {result.returncode}: {result.stderr.strip()[-400:]}")
    return result


def wait_for(description, probe, timeout, error=KitError, show=False):
    """Repeats the probe until it returns a true value. With show, the operator sees the seconds."""
    start = time.monotonic()
    try:
        while time.monotonic() - start < timeout:
            value = probe()
            if value:
                return value
            if show:
                print(f"\r  Waiting: {int(time.monotonic() - start)} s of {timeout} s ", end="", flush=True)
            time.sleep(1)
    finally:
        if show:
            print(flush=True)
    raise error(f"timed out after {timeout} s: {description}")


def owner(folder):
    """Returns the ID of the proof that made the folder."""
    mark = folder / MARK
    return mark.read_text() if mark.is_file() and not folder.is_symlink() else None


def claim(folder, mark):
    folder.mkdir(mode=0o700, parents=True)
    (folder / MARK).write_text(mark)


def require_owned():
    """Stops before each deletion if a folder exists that this proof did not make."""
    found = {folder: owner(folder) for folder in (ROOT, CHROME_DIR) if folder.exists() or folder.is_symlink()}
    if None in found.values() or len(set(found.values())) > 1:
        names = " and ".join(str(folder) for folder in found)
        raise KitError(f"this proof did not make {names}. Nothing was changed. Look at the content first")


def say(text):
    print(f"\n{text}", flush=True)


def click(text):
    print(f"\n🔴 YOUR ATTENTION IS REQUIRED\n{text}", flush=True)


def act(text):
    """Asks for an action of the operator, and waits until it is done."""
    click(text)
    input("Press Enter after you did this. ")


def ask(question, valid):
    """Repeats the question until the answer is valid. An empty answer never counts as a result."""
    while True:
        answer = input(f"{question} ").strip().lower()
        if valid(answer):
            return answer


def confirmed(question):
    return ask(f"{question} [y/n]", lambda answer: answer in ("y", "n")) == "y"


# --- Synthetic site -------------------------------------------------------------------------------


class Site:
    """Serves two synthetic sites and remembers which cookies each visit brought."""

    OWN = "proof-own.localhost"  # The login that the operator made in CompozyOS.
    CHROME = "proof-chrome.localhost"  # The login that comes from Chrome.

    def __init__(self):
        self.visits = {}
        site = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                url = urllib.parse.urlsplit(self.path)
                query = dict(urllib.parse.parse_qsl(url.query))
                if url.path not in ("/login", "/show", "/renew"):
                    self.send_error(404)
                    return
                pairs = (part.strip().partition("=") for part in self.headers.get("Cookie", "").split(";"))
                cookies = {name: value for name, _, value in pairs if name.startswith("proof_")}
                self.send_response(200)
                if url.path != "/show":
                    self.cookie("proof_keep", query["value"], "; Max-Age=2592000")
                if url.path == "/login":
                    self.cookie("proof_session", query["value"], "")
                title = html.escape(query.get("tab", "CompozyOS login proof"))
                body = f"<!doctype html><title>{title}</title><p>Recorded. You can continue.".encode()
                self.send_header("Content-Type", "text/html; charset=utf-8")
                self.send_header("Cache-Control", "no-store")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                site.visits[query.get("tag", "")] = cookies

            def cookie(self, name, value, lifetime):
                self.send_header("Set-Cookie", f"{name}={value}; Path=/; HttpOnly; SameSite=Lax{lifetime}")

            def log_message(self, *_):
                pass

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def url(self, host, path, **query):
        port = self.server.server_address[1]
        return f"http://{host}:{port}/{path}?{urllib.parse.urlencode(query)}"


# --- Prompt detection -----------------------------------------------------------------------------


class PromptLog:
    """Counts macOS dialogs from the system log. It keeps no log text, because it can name other programs."""

    # Sources: securityd/src/acl_keychain.cpp and agentquery.cpp in apple-oss-distributions/Security.
    KEYCHAIN = "displaying keychain prompt for"
    AGENT = "new SecurityAgentXPCQuery"
    PRIVACY = "AUTHREQ_PROMPTING"

    def __init__(self):
        self.events = []
        self.works = False
        predicate = (
            f'(process == "securityd" AND (eventMessage CONTAINS "{self.KEYCHAIN}"'
            f' OR eventMessage CONTAINS "{self.AGENT}"))'
            f' OR (process == "tccd" AND eventMessage CONTAINS "{self.PRIVACY}")'
        )
        self.process = subprocess.Popen(
            ["/usr/bin/log", "stream", "--level", "info", "--style", "ndjson", "--predicate", predicate],
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            text=True,
        )
        threading.Thread(target=self.read, daemon=True).start()
        time.sleep(3)
        self.require_alive()

    def control(self):
        """Opens one prompt for a synthetic item. If the log does not show it, only the operator can count."""
        name = f"CompozyOS login proof control {secrets.token_hex(4)}"
        item = ("-s", name, "-a", name)  # No other item can have this service and account.
        run("/usr/bin/security", "add-generic-password", *item, "-w", "synthetic", "-T", "")
        try:
            click(f"A macOS dialog for \"{name}\" opens now. Select DENY.\nDo not count this dialog in any step.")
            start = time.monotonic()
            run("/usr/bin/security", "find-generic-password", *item, "-w", check=False)
            time.sleep(2)
            self.works = bool(self.since(start, "keychain"))
        finally:
            run("/usr/bin/security", "delete-generic-password", *item)

    def require_alive(self):
        if self.process.poll() is not None:
            raise KitError("the system log stream stopped, so prompts cannot be counted")

    def stop(self):
        self.process.terminate()

    def read(self):
        for line in self.process.stdout:
            if not line.startswith("{"):
                continue
            message = json.loads(line).get("eventMessage", "")
            now = time.monotonic()
            if self.KEYCHAIN in message:
                match = re.search(r"\((\d+)\)", message.split(self.KEYCHAIN, 1)[1])
                pid = int(match.group(1)) if match else 0
                # securityd writes two lines for one prompt.
                if not any(e[1] == "keychain" and e[2] == pid and now - e[0] < 1 for e in self.events):
                    self.events.append((now, "keychain", pid, program_of(pid)))
            elif self.AGENT in message:
                self.events.append((now, "agent", 0, ""))
            elif self.PRIVACY in message:
                self.events.append((now, "privacy", 0, ""))

    def since(self, start, kind):
        return [event for event in list(self.events) if event[0] >= start and event[1] == kind]

    def ours(self, start):
        """Prompts of the programs of the proof."""
        return [e for e in self.since(start, "keychain") if e[3].startswith(f"{ROOT}/")]

    def unknown(self, start):
        """Prompts of a program that ended before the script could read its name."""
        return [e for e in self.since(start, "keychain") if not e[3]]


def program_of(pid):
    return run("/bin/ps", "-p", pid, "-o", "comm=", check=False).stdout.strip() if pid else ""


# --- CompozyOS ------------------------------------------------------------------------------------


class UnixConnection(http.client.HTTPConnection):
    def __init__(self, path, timeout):
        super().__init__("localhost", timeout=timeout)
        self.path = path

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(self.timeout)
        self.sock.connect(self.path)


class Home:
    """One isolated CompozyOS home."""

    def __init__(self, name):
        self.path = ROOT / name
        self.socket = self.path / "daemon.sock"  # Release 0.8.16 finds the daemon only at this name.
        self.tabs = {}  # One app tab for each browser profile.
        self.selections = 0
        self.tags = itertools.count(1)
        if self.path.exists():
            return
        self.path.mkdir(mode=0o700)
        with socket.socket() as probe:
            probe.bind(("127.0.0.1", 0))
            port = probe.getsockname()[1]
        (self.path / "config.toml").write_text(
            f'[http]\nhost = "127.0.0.1"\nport = {port}\n\n[daemon]\nsocket = "{self.socket}"\n'
        )

    def call(self, method, path, body=None, timeout=60):
        connection = UnixConnection(str(self.socket), timeout)
        try:
            payload = None if body is None else json.dumps(body)
            connection.request(method, path, payload, {"Content-Type": "application/json"})
            response = connection.getresponse()
            data = response.read()
        except http.client.HTTPException as error:
            raise KitError(f"{method} {path.split('?')[0]}: no valid answer") from error
        finally:
            connection.close()
        if response.status >= 300:
            code = re.search(rb'"code":\s*"([a-z_]+)"', data)
            raise KitError(f"{method} {path.split('?')[0]}: HTTP {response.status} {code and code[1].decode()}")
        return json.loads(data) if data else {}

    def ready(self, version):
        try:
            status = self.call("GET", "/api/status")
        except (OSError, ProofError):
            return False
        return status["daemon"]["version"].removeprefix("v") == version

    def launch(self, version, web=None):
        """Starts the app through LaunchServices. A direct start would give it the privacy rights of Terminal."""
        environment = {
            "COMPOZY_HOME": self.path,
            "COMPOZY_ACCOUNT_TOKEN": os.environ["COMPOZY_ACCOUNT_TOKEN"],
            "COMPOZY_BROWSER_CHROME_USER_DATA_DIR": CHROME_DIR,
        }
        if web:
            environment["COMPOZY_WEB_DIST_DIR"] = web
        flags = [part for name, value in environment.items() for part in ("--env", f"{name}={value}")]
        run("/usr/bin/open", "-n", *flags, APP)
        wait_for(f"CompozyOS {version} is ready", lambda: self.ready(version), 240)
        time.sleep(15)  # Late work of the start can also open a dialog.

    def quit(self):
        stop_programs(f"{APP}/Contents/MacOS/CompozyOS")
        runtime = self.path / "bin" / "compozy"
        if runtime.exists():
            environment = {k: v for k, v in os.environ.items() if not k.startswith("COMPOZY_")}
            environment["COMPOZY_HOME"] = str(self.path)
            run(runtime, "daemon", "stop", check=False, env=environment)
            stop_programs(str(runtime))

    def logins(self):
        return self.call("GET", "/api/browser/logins")

    def supported(self):
        """Waits for the first connection of the app, and proves that the daemon uses the disposable folder."""
        try:
            wait_for("the import is supported", lambda: self.logins()["supported"], 60, ProofFailed)
        except ProofFailed as error:
            raise ProofFailed(f"not supported: {self.logins().get('unsupported_reason')}") from error
        # Without its folder, the daemon does not support the import. A daemon with the folder of the operator does.
        # The status opens no file of Chrome, so this test reads no profile.
        CHROME_DIR.rename(AWAY)
        try:
            if self.logins()["supported"]:
                raise KitError("the daemon does not use the disposable Chrome folder. The script asked for no site")
        finally:
            AWAY.rename(CHROME_DIR)

    def drop_checkpoint(self, profile):
        """Deletes the saved copy of the cookies of one browser profile, so CompozyOS cannot restore them."""
        with sqlite3.connect(self.path / "compozy.db") as database:
            query = "UPDATE browser_profiles SET cookie_sync_blob = NULL, cookie_synced_at = NULL WHERE id = ?"
            if database.execute(query, (profile,)).rowcount != 1:
                raise KitError(f"the database does not have the browser profile {profile}")

    def sync(self, on):
        self.call("PATCH", "/api/browser/logins", {"keep_in_sync": on})

    def install_chromium(self, limit=600):
        """The request answers after 45 seconds, also if the download continues. A daemon stop would cancel it."""
        deadline, problem = time.monotonic() + limit, ""
        while time.monotonic() < deadline:
            try:
                self.call("POST", "/api/browser/engine/install", {}, timeout=90)
            except KitError as error:
                problem = f" Last error: {error}."
            engine = self.call("GET", "/api/browser/engine")["engine"]
            if engine["state"] == "installed":
                return
            loaded, total = (engine[key] // 1_000_000 for key in ("bytes_downloaded", "bytes_total"))
            print(f"  Chromium: {engine['state']}, {loaded} of {total} MB", flush=True)
            time.sleep(2)
        raise KitError(f"Chromium is not installed after {limit} s. Check the network connection.{problem}")

    def awake(self, tab):
        """Says if a window shows the tab. The list does not wake a sleeping tab, but a request for the tab does."""
        tabs = self.call("GET", f"{BROWSERS}?limit=100")["tabs"]
        return any(entry["tab_id"] == tab and entry.get("state") == "ready" for entry in tabs)

    def tab(self, site, profile):
        """Returns the one app tab of a browser profile. A page in the app loads only after a window shows its tab."""
        name = f"proof-tab-{profile}"
        if profile in self.tabs:
            # After a start, the window opens its last tab again.
            try:
                wait_for(f"the app shows {name}", lambda: self.awake(self.tabs[profile]), 20)
                return self.tabs[profile]
            except KitError:
                pass
        else:
            wait_for("the app connects", lambda: self.call("GET", "/api/browser/engine")["desktop_bridge"], 60)
            url = site.url(f"{name}.localhost", "show", tag=name, tab=name)
            body = {"url": url, "browser_profile": profile, "runtime": "desktop", "background": True}
            self.tabs[profile] = self.call("POST", BROWSERS, body)["tab_id"]
        self.selections += 1
        click(
            f"Tab selection {self.selections}. In CompozyOS, open the Browser app and select the tab {name}.\n"
            "Do not click in the page. The script continues when the page is open."
        )
        wait_for(f"the operator selects {name}", lambda: self.awake(self.tabs[profile]), 300, show=True)
        return self.tabs[profile]

    def page(self, site, host, path="show", profile="default", **query):
        """Loads a page in the app tab of a browser profile, and returns the cookies that the site received."""
        tab, tag = self.tab(site, profile), f"page-{next(self.tags)}"
        url = site.url(host, path, tag=tag, tab=f"proof-tab-{profile}", **query)
        self.call("POST", f"{BROWSERS}/{tab}/navigate", {"url": url})
        wait_for("the page loads", lambda: tag in site.visits, 30)
        return site.visits[tag]

    def close_tab(self, profile):
        self.close(self.tabs.pop(profile))

    def background_page(self, site, host, path="show", **query):
        """Opens a page of the Agents profile without a window. Returns its cookies and its tab."""
        tag = f"page-{next(self.tags)}"
        body = {"url": site.url(host, path, tag=tag, **query), "browser_profile": AGENTS, "runtime": "headless"}
        answer = self.call("POST", BROWSERS, body, timeout=120)
        if "tab_id" not in answer:
            raise KitError(f"no background page opened: {answer.get('code')}")
        wait_for("the background page loads", lambda: tag in site.visits, 30)
        return site.visits[tag], answer["tab_id"]

    def close(self, tab):
        self.call("DELETE", f"{BROWSERS}/{tab}")

    def headless_rows(self, name):
        """Counts the rows of one synthetic cookie in all headless cookie files of this home."""
        sources = list((self.path / "browser" / "profiles-v2").rglob("Cookies"))
        if not sources:
            raise KitError("this home has no headless cookie file, so zero rows prove nothing")
        return sum(cookie_names(source).count(name) for source in sources)


def cookie_names(source, changed=None):
    """Returns the name of each cookie of the Chrome site, or only of those that changed after a time.

    It reads a copy, because a browser can hold the file open. It reads no value.
    """
    if not source.is_file():
        raise KitError(f"the cookie file does not exist: {source}")
    work = ROOT / "copy"
    if work.exists():
        shutil.rmtree(work)
    work.mkdir()
    for suffix in ("", "-journal", "-wal"):
        if source.with_name("Cookies" + suffix).exists():
            shutil.copy(source.with_name("Cookies" + suffix), work)
    # Chromium counts microseconds from the year 1601.
    since = int((changed + 11_644_473_600) * 1_000_000) if changed else 0
    with sqlite3.connect(work / "Cookies") as database:
        query = "SELECT name FROM cookies WHERE host_key = ? AND last_update_utc >= ? ORDER BY name"
        return [name for (name,) in database.execute(query, (Site.CHROME, since))]


def stop_programs(path):
    """Stops the programs whose command line is this text, or starts with this text and a space."""
    pattern = "^" + re.sub(r"([^\w/ =-])", r"\\\1", str(path)) + "( |$)"
    run("/usr/bin/pkill", "-TERM", "-f", pattern, check=False)
    wait_for("the program stops", lambda: run("/usr/bin/pgrep", "-f", pattern, check=False).returncode != 0, 90)


def install(build):
    if APP.exists():
        shutil.rmtree(APP)
    APP.parent.mkdir(exist_ok=True)
    run("/usr/bin/ditto", next((BUILDS / build).glob("*.app")), APP)


def chrome_login(site, value):
    """Signs in to the synthetic site in the disposable Chrome, and closes it so that it writes its store."""
    tag, started = f"chrome-{value}", time.time()
    run(
        "/usr/bin/open", "-n", "-a", CHROME_APP, "--args", f"--user-data-dir={CHROME_DIR}", "--no-first-run",
        # Without this flag, Chrome 159 uses a different cookie format in a folder that is not its default one.
        "--no-default-browser-check", "--disable-features=KeychainKeyProviderUserDataDirProtection",
        site.url(Site.CHROME, "login", value=value, tag=tag),
    )
    wait_for("Chrome signs in to the synthetic site", lambda: tag in site.visits, 90)
    time.sleep(3)
    stop_programs(CHROME)

    def saved():
        moved = CHROME_DIR / "Default" / "Network"
        store = moved if (moved / "NetworkDataMigrated").exists() else moved.parent
        try:
            return cookie_names(store / "Cookies", started) == ["proof_keep", "proof_session"]
        except (KitError, sqlite3.Error):  # The file can be absent or incomplete at this moment.
            return False

    # A visit does not prove that Chrome saved the cookies. A helper of Chrome can write after the main program stops.
    wait_for("Chrome saves the two new synthetic cookies", saved, 15)
    query = "SELECT DISTINCT CAST(substr(encrypted_value, 1, 3) AS TEXT) FROM cookies WHERE host_key = ?"
    with sqlite3.connect(ROOT / "copy" / "Cookies") as database:  # The copy that the last check made.
        if (formats := database.execute(query, (Site.CHROME,)).fetchall()) != [("v10",)]:
            raise KitError(f"the cookies of the disposable Chrome folder have the format {formats}, not v10")
