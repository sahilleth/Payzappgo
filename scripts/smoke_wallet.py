"""Run compiled binaries only against a disposable PostgreSQL 17 container."""
import http.client
import json
import os
import secrets
import signal
import socket
import subprocess
import tempfile
import time
import uuid
from contextlib import contextmanager

IMAGE = "postgres:17-alpine@sha256:af0fdbc877fc571fd90e131fc083cd84b6ab35e2123a34192592c016cffb8428"
OWNER = str(uuid.uuid4())
PASSWORD = secrets.token_hex(32)


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return str(sock.getsockname()[1])


def docker(*args):
    return subprocess.check_output(
        ["docker", *args], text=True,
        env=dict(os.environ, POSTGRES_PASSWORD=PASSWORD)
    ).strip()


def wait_until(probe):
    for _ in range(80):
        try:
            if probe():
                return
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(0.25)
    raise RuntimeError("probe did not recover")


@contextmanager
def wallet(env):
    with tempfile.TemporaryFile(mode="w+") as logs:
        proc = subprocess.Popen(["./bin/wallet"], env=env, stdout=logs, stderr=logs)
        try:
            wait_until(lambda: call("/healthz", quiet=True)[0] == 200)
            assert proc.poll() is None
            yield
        finally:
            if proc.poll() is None:
                proc.send_signal(signal.SIGTERM)
            try:
                status = proc.wait(timeout=15)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
            logs.seek(0)
            text = logs.read()
            assert status == 0 and "server stopped" in text
            assert all(x not in text for x in (OWNER, PASSWORD, "private-note", "smoke-ref"))
            assert any(json.loads(line).get("request_id") == "probe-smoke" for line in text.splitlines())
            print("SIGTERM, log correlation and redaction passed")


def call(path, body=None, owner=OWNER, quiet=False, expect=None):
    method = "GET" if body is None else "POST"
    headers = {"Content-Type": "application/json", "X-Request-ID": "probe-smoke"}
    if owner:
        headers["X-Dev-Owner-ID"] = owner
    conn = http.client.HTTPConnection("127.0.0.1", int(HTTP_PORT), timeout=5)
    try:
        conn.request(method, path, body if isinstance(body, str) or body is None else json.dumps(body), headers)
        response = conn.getresponse()
        data = json.loads(response.read())
        assert response.getheader("X-Request-ID") == "probe-smoke"
        if not quiet:
            print(method, path.split("?")[0], response.status)
        if expect is not None:
            assert response.status == expect, (path, response.status, expect)
        if "error" in data:
            assert data["error"]["request_id"] == "probe-smoke"
        return response.status, data
    finally:
        conn.close()


def smoke(cid, env):
    def sql(statement):
        return docker("exec", cid, "psql", "-U", "postgres", "-At", "-v", "ON_ERROR_STOP=1", "-c", statement)

    def running():
        return subprocess.run(["docker", "exec", cid, "pg_isready", "-h", "127.0.0.1", "-U", "postgres"],
                              stdout=subprocess.DEVNULL).returncode == 0

    wait_until(running)
    subprocess.run(["./bin/migrate", "up"], env=env, check=True)
    base = "/v1/wallets"
    with wallet(dict(env, DEV_WALLET_API="false", SANDBOX_FUNDING="false")):
        call(base, expect=404)
    bad = subprocess.run(["./bin/wallet"], env=dict(env, APP_ENV="production", DB_SSLMODE="verify-full"),
                         capture_output=True, timeout=5)
    assert bad.returncode != 0 and b"DEV_WALLET_API" in bad.stderr
    print("production startup refused")
    with wallet(env):
        call("/healthz", expect=200)
        call("/readyz", expect=200)
        call(base, owner=None, expect=403)
        call(base, "{", expect=400)
        payload = {"name": "private-note", "currency": "INR"}
        _, created = call(base, payload, expect=201)
        assert created["owner_id"] == OWNER
        call(base, payload, expect=409)
        path = base + "/" + created["id"]
        assert call(path, expect=200)[1] == created
        assert call(base, expect=200)[1]["wallets"] == [created]
        other = str(uuid.uuid4())
        assert call(base, owner=other, expect=200)[1]["wallets"] == []
        call(path, owner=other, expect=404)
        assert call(path + "/balance", expect=200)[1]["balance"] == 0
        system = sql("SELECT id FROM accounts WHERE owner_id IS NULL AND currency='INR'")
        call(base + "/" + system, expect=404)
        dep = path + "/deposits"
        request = {"amount": 10000, "currency": "INR", "reference": "smoke-ref1"}
        call(dep, request, owner=other, expect=404)
        call(dep, dict(request, amount=0), expect=422)
        call(dep, dict(request, currency="USD"), expect=422)
        call(dep, '{"amount":1,"amount":2}', expect=400)
        first = call(dep, request, expect=201)[1]
        call(dep, request, expect=409)
        assert call(path + "/balance", expect=200)[1]["balance"] == 10000
        second = call(dep, dict(request, amount=250, reference="smoke-ref2"), expect=201)[1]
        assert call(path + "/balance", expect=200)[1]["balance"] == 10250
        history = path + "/transactions"
        page = call(history + "?limit=1", expect=200)[1]
        assert page["transactions"] == [second]
        tail = call(history + "?limit=1&cursor=" + page["next_cursor"], expect=200)[1]
        assert tail == {"transactions": [first]}
        assert call(history + "?reference=smoke-ref1", expect=200)[1]["transactions"] == [first]
        call(history + "?reference=smoke-ref1", owner=other, expect=404)
        rows = sql("""SELECT t.reference,t.state,t.currency,count(*),
          sum(e.amount) FILTER(WHERE e.direction='debit' AND a.owner_id IS NULL AND a.kind='asset'),
          sum(e.amount) FILTER(WHERE e.direction='credit' AND a.owner_id IS NOT NULL AND a.kind='liability')
          FROM transactions t JOIN entries e ON e.transaction_id=t.id JOIN accounts a ON a.id=e.account_id
          GROUP BY t.id ORDER BY t.reference""")
        print("SQL", rows)
        assert rows.splitlines() == ["smoke-ref1|posted|INR|2|10000|10000", "smoke-ref2|posted|INR|2|250|250"]
        assert sql("SELECT balance FROM account_balances WHERE owner_id IS NOT NULL") == "10250"
        docker("stop", "-t", "5", cid)
        call("/readyz", expect=503)
        call("/healthz", expect=200)
        call(base, expect=503)
        docker("start", cid)
        wait_until(lambda: call("/readyz", quiet=True)[0] == 200)
        call("/readyz", expect=200)
    with wallet(env):
        call("/readyz", expect=200)
        assert sql("SELECT count(*) FROM accounts WHERE owner_id IS NULL") == "2"
        assert call(path + "/balance", expect=200)[1]["balance"] == 10250
    with wallet(dict(env, SANDBOX_FUNDING="false")):
        call(dep, request, expect=403)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("smoke checks require Python assertions")
    db_port = port()
    container = docker("run", "-d", "-e", "POSTGRES_PASSWORD",
                       "-p", "127.0.0.1:" + db_port + ":5432", IMAGE)
    try:
        HTTP_PORT = port()
        # Do not inherit libpq or application configuration from the developer.
        settings = dict(PATH=os.environ["PATH"], APP_ENV="test", HTTP_PORT=HTTP_PORT,
                        DB_PORT=db_port, DB_NAME="postgres", DB_USER="postgres",
                        DB_PASSWORD=PASSWORD, DEV_WALLET_API="true", SANDBOX_FUNDING="true")
        smoke(container, settings)
    finally:
        docker("rm", "-f", "-v", container)
