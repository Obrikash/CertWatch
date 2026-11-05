#!/usr/bin/env python3
"""Exercise the deployed backend using disposable Docker services and real TLS."""

import contextlib
import http.cookiejar
import json
import os
import re
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


ROOT = Path(__file__).resolve().parents[1]
RESULTS = []


@contextlib.contextmanager
def step(name):
    print(f"\nRUN: {name}", flush=True)
    started = time.monotonic()
    result = {"name": name, "status": "failed"}
    try:
        yield
        result["status"] = "passed"
        print(f"PASS: {name}", flush=True)
    finally:
        result["seconds"] = round(time.monotonic() - started, 2)
        RESULTS.append(result)


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def wait_for(check, description, timeout=45):
    deadline = time.monotonic() + timeout
    last_error = None
    while time.monotonic() < deadline:
        try:
            if check():
                return
        except (AssertionError, OSError, urllib.error.URLError) as error:
            last_error = error
        time.sleep(0.2)
    raise AssertionError(f"Timed out waiting for {description}: {last_error}")


class API:
    def __init__(self, port):
        self.base = f"http://127.0.0.1:{port}"
        self.cookies = http.cookiejar.CookieJar()
        self.client = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(self.cookies)
        )

    def request(self, method, path, data=None, status=200, origin=None):
        headers = {"Content-Type": "application/json"}
        if origin:
            headers["Origin"] = origin
        request = urllib.request.Request(
            self.base + path,
            data=None if data is None else json.dumps(data).encode(),
            headers=headers,
            method=method,
        )
        try:
            response = self.client.open(request, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            raw = response.read()
            require(
                response.status == status,
                f"{method} {path}: expected HTTP {status}, got {response.status}: {raw[:500]!r}",
            )
            return json.loads(raw) if raw else None


def ports():
    # Reserve ports together so the OS cannot return the same port twice.
    with contextlib.ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(4)]
        for sock in sockets:
            sock.bind(("127.0.0.1", 0))
        return [sock.getsockname()[1] for sock in sockets]


def run():
    docker = shutil.which("docker")
    if not docker:
        candidate = Path.home() / ".docker/bin/docker"
        if candidate.is_file():
            docker = str(candidate)
    go, gofmt = shutil.which("go"), shutil.which("gofmt")
    require(docker and go and gofmt, "Install Docker Desktop, Go, and gofmt first")
    project = f"certmonitor-test-{os.getpid()}-{secrets.token_hex(3)}"
    web_port, api_port, db_port, fixture_port = ports()
    password, db_password = secrets.token_urlsafe(24), secrets.token_urlsafe(24)
    env = os.environ.copy()
    # Docker's credential helper may live beside a CLI omitted from the shell PATH.
    env["PATH"] = str(Path(docker).parent) + os.pathsep + env.get("PATH", "")
    settings = {
        "ADMIN_USERNAME": "compose-admin", "ADMIN_PASSWORD": password,
        "POSTGRES_PASSWORD": db_password, "COOKIE_SECURE": "false",
        "BACKEND_PORT": str(api_port), "TEST_DB_PORT": str(db_port),
        "WEB_PORT": str(web_port),
        "TEST_FIXTURE_PORT": str(fixture_port), "SESSION_TTL": "12h",
        "CHECK_INTERVAL": "2s", "CHECK_TIMEOUT": "2s",
    }
    # Explicit values take precedence over unrelated shell configuration.
    env.update(settings)
    with tempfile.TemporaryDirectory(prefix="certmonitor-compose-") as directory:
        work = Path(directory)
        env_file = work / "test.env"
        env_file.write_text("".join(f"{key}={value}\n" for key, value in settings.items()))
        env_file.chmod(0o600)
        compose = [docker, "compose", "--project-name", project, "--env-file", str(env_file),
                   "-f", str(ROOT / "compose.yaml"), "-f", str(ROOT / "tests/compose.yaml")]

        def command(*args, cwd=ROOT, extra_env=None):
            subprocess.run(args, cwd=cwd, env={**env, **(extra_env or {})}, check=True)

        def dc(*args):
            command(*compose, *args)

        # Exercise all lifecycle requests through the real browser-facing proxy.
        api, fixture = API(web_port), API(fixture_port)
        try:
            with step("Compose configuration, image builds, migrations, and health checks"):
                dc("config", "--quiet")
                dc("up", "--build", "--detach", "--wait", "--wait-timeout", "120")
                api.request("GET", "/healthz")
                api.request("GET", "/readyz")

            with step("Frontend production assets, SPA routing, and same-origin API proxy"):
                with urllib.request.urlopen(api.base, timeout=5) as response:
                    html = response.read().decode()
                    require('CertWatch' in html, "Frontend HTML is missing its title")
                    require('Content-Security-Policy' in response.headers, "Frontend security headers missing")
                assets = re.findall(r'(?:src|href)="(/assets/[^"]+)"', html)
                require(len(assets) >= 2, "Bundled frontend JS/CSS not found")
                for asset in assets:
                    with urllib.request.urlopen(api.base + asset, timeout=5) as response:
                        require(response.status == 200, f"Frontend asset missing: {asset}")
                with urllib.request.urlopen(api.base + '/services/1', timeout=5) as response:
                    require(response.read().decode() == html, "SPA navigation fallback failed")
                API(api_port).request("GET", "/healthz")

            with step("Go formatting, vet, native build, race tests, and PostgreSQL integration"):
                formatted = subprocess.check_output(
                    [gofmt, "-l", "backend", "tests/fixture"], cwd=ROOT, env=env, text=True
                )
                require(not formatted.strip(), f"Unformatted Go files: {formatted}")
                command(go, "vet", "./...", cwd=ROOT / "backend")
                command(go, "build", "-o", str(work / "server"), "./cmd/server", cwd=ROOT / "backend")
                command(go, "test", "-race", "-count=1", "./...", cwd=ROOT / "backend", extra_env={
                    "TEST_DATABASE_URL": f"postgres://certmonitor:{db_password}@127.0.0.1:{db_port}/certmonitor?sslmode=disable"
                })

            with step("Authentication, session cookie flags, and cross-origin protection"):
                api.request("GET", "/api/v1/services", status=401)
                api.request("POST", "/api/v1/auth/login", {"username": "compose-admin", "password": "wrong"}, status=401)
                api.request("POST", "/api/v1/auth/login", {"username": "compose-admin", "password": password}, origin=api.base)
                cookie = next(iter(api.cookies))
                require(cookie.has_nonstandard_attr("HttpOnly"), "Session cookie is not HttpOnly")
                require(cookie.get_nonstandard_attr("SameSite") == "Strict", "Wrong SameSite cookie setting")
                api.request("POST", "/api/v1/services", {}, status=403, origin="https://untrusted.example")

            services = {}
            with step("All certificate validity states, connection failures, filters, and dashboard"):
                states = ["valid", "expiring", "critical", "expired", "not_yet_valid", "rotating", "offline"]
                for i, state in enumerate(states):
                    result = api.request("POST", "/api/v1/services", {
                        "name": f"Fixture {state}", "host": "fixture", "port": 8443+i,
                        "owner": "Compose acceptance test",
                    }, status=201)["service"]
                    expected = {"rotating": "valid", "offline": "unknown"}.get(state, state)
                    require(result["validity"] == expected, f"Wrong certificate state for {state}: {result['validity']}")
                    require(result["check_status"] == ("error" if state == "offline" else "success"), f"Wrong check state for {state}")
                    services[state] = result
                summary = api.request("GET", "/api/v1/dashboard")
                require(summary["total_services"] == 7, "Dashboard total mismatch")
                require(summary["by_validity"] == {"valid": 2, "expiring": 1, "critical": 1, "expired": 1, "not_yet_valid": 1, "unknown": 1}, "Dashboard validity counts mismatch")
                require(summary["by_check_status"]["error"] == 1, "Dashboard error count mismatch")
                require(api.request("GET", "/api/v1/services?q=FIXTURE&validity=expired")["total"] == 1, "Search/filter mismatch")
                api.request("POST", "/api/v1/services", {"name": "Duplicate", "host": "fixture", "port": 8443}, status=409)
                api.request("POST", "/api/v1/services", {"name": "Invalid URL", "host": "https://fixture"}, status=400)

            path = f"/api/v1/services/{services['rotating']['id']}"
            def current():
                return api.request("GET", path)["service"]

            with step("Metadata edits, renewal tracking, scheduled replacement, and history"):
                edited = api.request("PATCH", path, {"name": "Rotating demo", "notes": "Replacement test"})["service"]
                require(edited["name"] == "Rotating demo", "Metadata edit did not persist")
                api.request("PUT", path+"/renewal", {"note": "Replace test certificate"})
                unchanged = api.request("POST", path+"/check")["service"]
                require(unchanged["renewal_in_progress"], "Unchanged certificate cleared renewal work")
                previous = unchanged["current_certificate"]["fingerprint_sha256"]
                fixture.request("POST", "/rotate", status=204)
                wait_for(lambda: current()["current_certificate"]["fingerprint_sha256"] != previous, "scheduled replacement")
                replaced = current()
                require(replaced["last_check"]["source"] == "scheduled", "Replacement was not detected by the scheduler")
                require(replaced["validity"] == "critical", "Replacement incorrectly resolved the expiry warning")
                require(not replaced["renewal_in_progress"] and replaced["renewal_note"] == "", "Replacement did not clear renewal work")
                require(len(api.request("GET", path+"/certificates")["items"]) == 2, "Certificate versions missing")
                events = api.request("GET", path+"/events")["items"]
                replacements = [event for event in events if event["kind"] == "certificate_replaced"]
                require(len(replacements) == 1 and replacements[0]["note"] == "Replace test certificate", "Replacement history lost its note")
                require(api.request("GET", path+"/checks?limit=1")["has_more"], "History pagination failed")

            with step("Failed checks preserve the previous certificate and recovery works"):
                fixture.request("POST", "/fail", status=204)
                before = current()
                failed = api.request("POST", path+"/check")["service"]
                require(failed["check_status"] == "error" and failed["last_check"]["error"], "TLS failure was not recorded")
                require(failed["current_certificate"] == before["current_certificate"], "TLS failure changed certificate data")
                # A successful probe already in flight when /fail was called may
                # finish before this first failed probe obtains the service lock.
                failed_again = api.request("POST", path+"/check")["service"]
                require(failed_again["last_success_at"] == failed["last_success_at"], "TLS failure changed last success time")
                require(failed["validity"] == "critical", "TLS failure hid certificate expiry")
                fixture.request("POST", "/restore", status=204)
                recovered = api.request("POST", path+"/check")["service"]
                require(recovered["check_status"] == "success", "TLS recovery failed")

            with step("Archival stops scheduled checks and retains history"):
                archived = api.request("POST", path+"/archive")["service"]
                api.request("POST", path+"/check", status=409)
                api.request("PATCH", path, {"name": "Blocked"}, status=409)
                require(api.request("GET", "/api/v1/services?archived=true")["total"] == 1, "Archive filter failed")
                require(api.request("GET", "/api/v1/dashboard")["total_services"] == 6, "Archived service still counted as active")
                time.sleep(5)
                require(current()["last_check"]["id"] == archived["last_check"]["id"], "Archived service was checked again")
                archived_events = api.request("GET", path+"/events")["items"]

            with step("Backend restart retains sessions, service records, and history"):
                dc("restart", "backend")
                wait_for(lambda: api.request("GET", "/readyz") is not None, "backend restart")
                api.request("GET", "/api/v1/auth/me")
                require(current() == archived, "Archived service changed across backend restart")
                require(api.request("GET", path+"/events")["items"] == archived_events, "History lost on backend restart")

            with step("Database outage reports unready and recovers without restarting the API"):
                dc("stop", "db")
                api.request("GET", "/readyz", status=503)
                dc("start", "db")
                wait_for(lambda: api.request("GET", "/readyz") is not None, "database recovery")
                api.request("GET", "/api/v1/auth/me")

            with step("Compose down/up preserves database volume, session, and archived history"):
                dc("down")
                dc("up", "--detach", "--wait", "--wait-timeout", "120")
                api.request("GET", "/api/v1/auth/me")
                require(current() == archived, "Archived record was not persistent")
                require(api.request("GET", path+"/events")["items"] == archived_events, "Event history was not persistent")
                require(api.request("GET", "/api/v1/services")["total"] == 6, "Registry was not persistent")
                api.request("POST", "/api/v1/auth/logout", status=204)
                api.request("GET", "/api/v1/services", status=401)
        except BaseException:
            subprocess.run([*compose, "logs", "--no-color", "--tail", "60"], cwd=ROOT, env=env)
            raise
        finally:
            # Unique project name and volume are owned exclusively by this run.
            with step("Remove disposable test containers, network, and database volume"):
                dc("down", "--volumes", "--remove-orphans")


if __name__ == "__main__":
    try:
        run()
        print("\nAll Compose acceptance checks passed.", flush=True)
    finally:
        report = ROOT / "test-results/compose.json"
        report.parent.mkdir(exist_ok=True)
        report.write_text(json.dumps({"steps": RESULTS}, indent=2) + "\n")
        print(f"Report: {report}", flush=True)
