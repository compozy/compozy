"""Isolated parts of the login import proof: synthetic sites, prompt detection, CompozyOS and Chrome.

Everything lives in ROOT and CHROME_DIR. Nothing here opens the Chrome profile, the CompozyOS home or the app
of the operator.
"""

import http.client
import http.server
import json
import os
import pathlib
import re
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


class ProofError(Exception):
    """A step cannot continue."""


def run(*command, check=True, **options):
    result = subprocess.run([str(part) for part in command], capture_output=True, text=True, **options)
    if check and result.returncode != 0:
        raise ProofError(f"{command[0]} failed with status {result.returncode}: {result.stderr.strip()[-400:]}")
    return result


def wait_for(description, probe, timeout):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = probe()
        if value:
            return value
        time.sleep(1)
    raise ProofError(f"timed out after {timeout} s: {description}")


def say(text):
    print(f"\n{text}", flush=True)


def click(text):
    print(f"\n🔴 YOUR ATTENTION IS REQUIRED\n{text}", flush=True)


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
                body = b"<!doctype html><title>CompozyOS login proof</title><p>Recorded. You can continue."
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
    CONTROL = "CompozyOS login proof control"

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
        run("/usr/bin/security", "add-generic-password", "-s", self.CONTROL, "-a", "proof", "-w", "synthetic", "-T", "")
        try:
            click("A macOS dialog for \"CompozyOS login proof control\" opens now. Select DENY.")
            start = time.monotonic()
            run("/usr/bin/security", "find-generic-password", "-s", self.CONTROL, "-w", check=False)
            time.sleep(2)
            self.works = bool(self.since(start, "keychain"))
        finally:
            run("/usr/bin/security", "delete-generic-password", "-s", self.CONTROL)

    def require_alive(self):
        if self.process.poll() is not None:
            raise ProofError("the system log stream stopped, so prompts cannot be counted")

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
        """Prompts of the proof, and prompts of a program that already ended."""
        return [e for e in self.since(start, "keychain") if not e[3] or e[3].startswith(str(ROOT))]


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
        self.socket = self.path / "d.sock"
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
            raise ProofError(f"{method} {path.split('?')[0]}: no valid answer") from error
        finally:
            connection.close()
        if response.status >= 300:
            code = re.search(rb'"code":\s*"([a-z_]+)"', data)
            raise ProofError(f"{method} {path.split('?')[0]}: HTTP {response.status} {code and code[1].decode()}")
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
        """The daemon waits for the first connection of the app before it supports the import."""
        try:
            wait_for("the import is supported", lambda: self.logins()["supported"], 60)
        except ProofError as error:
            raise ProofError(f"not supported: {self.logins().get('unsupported_reason')}") from error

    def sync(self, on):
        self.call("PATCH", "/api/browser/logins", {"keep_in_sync": on})

    def visit(self, site, url, tag, profile="default", runtime="desktop"):
        """Opens a page, waits for its request, and returns its cookies and its tab."""
        site.visits.pop(tag, None)
        body = {"url": url, "browser_profile": profile, "runtime": runtime, "reveal": runtime == "desktop"}
        tab = self.call("POST", "/api/workspaces/@user/browsers", body)["tab_id"]
        try:
            wait_for("the page loads", lambda: tag in site.visits, 45)
        except ProofError:
            click(f"The page did not open on its own. Open the Browser app and select its tab ({profile}).")
            wait_for("the page loads", lambda: tag in site.visits, 300)
        return site.visits[tag], tab

    def close(self, tab):
        self.call("DELETE", f"/api/workspaces/@user/browsers/{tab}")

    def headless_rows(self, name):
        """Counts the rows of one synthetic cookie in all headless cookie files of this home."""
        count = 0
        for source in (self.path / "browser" / "profiles-v2").rglob("Cookies"):
            work = ROOT / "copy"
            if work.exists():
                shutil.rmtree(work)
            work.mkdir()
            for suffix in ("", "-journal", "-wal"):
                if source.with_name("Cookies" + suffix).exists():
                    shutil.copy(source.with_name("Cookies" + suffix), work)
            with sqlite3.connect(work / "Cookies") as database:
                query = "SELECT count(*) FROM cookies WHERE host_key = ? AND name = ?"
                count += database.execute(query, (Site.CHROME, name)).fetchone()[0]
        return count


def stop_programs(path):
    pattern = "^" + path
    run("/usr/bin/pkill", "-TERM", "-f", pattern, check=False)
    wait_for(
        "the program stops",
        lambda: run("/usr/bin/pgrep", "-f", pattern, check=False).returncode != 0,
        90,
    )


def install(build):
    if APP.exists():
        shutil.rmtree(APP)
    APP.parent.mkdir(exist_ok=True)
    run("/usr/bin/ditto", next((BUILDS / build).glob("*.app")), APP)


def chrome_login(site, value):
    """Signs in to the synthetic site in the disposable Chrome, and closes it so that it writes its store."""
    tag = f"chrome-{value}"
    run(
        "/usr/bin/open", "-n", "-a", CHROME_APP, "--args", f"--user-data-dir={CHROME_DIR}", "--no-first-run",
        "--no-default-browser-check", site.url(Site.CHROME, "login", value=value, tag=tag),
    )
    wait_for("Chrome signs in to the synthetic site", lambda: tag in site.visits, 90)
    time.sleep(3)
    stop_programs(f"{CHROME_APP}/Contents/MacOS/Google Chrome --user-data-dir={CHROME_DIR}")
