"""Run compiled binaries only against a disposable PostgreSQL 17 container."""
import http.client
import sys
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier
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
            wait_until(lambda: call("/healthz", quiet=True, target=env["HTTP_PORT"])[0] == 200)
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
            assert all(x not in text for x in (OWNER, PASSWORD, "private-note", "smoke-ref", "private-key-"))
            assert any(json.loads(line).get("request_id") == "probe-smoke" for line in text.splitlines())
            print("SIGTERM, log correlation and redaction passed")


def call(path, body=None, owner=OWNER, quiet=False, expect=None, target=None):
    method = "GET" if body is None else "POST"
    headers = {"Content-Type": "application/json", "X-Request-ID": "probe-smoke"}
    if body is not None:
        headers["Idempotency-Key"] = str(uuid.uuid4())
    if owner:
        headers["X-Dev-Owner-ID"] = owner
    conn = http.client.HTTPConnection("127.0.0.1", int(target or HTTP_PORT), timeout=5)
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
        call("/v1/transfers", {}, expect=404)
    bad = subprocess.run(["./bin/wallet"], env=dict(env, APP_ENV="production", WALLET_AUTH_MODE="jwt", DB_SSLMODE="verify-full"),
                         capture_output=True, timeout=5)
    assert bad.returncode != 0 and b"DEV_WALLET_API" in bad.stderr
    print("production startup refused")
    if "--idempotency" in sys.argv:
        redis_port = port()
        cache = docker("run", "-d", "-p", "127.0.0.1:" + redis_port + ":6379",
                       "redis:8-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2", "redis-server", "--save", "", "--appendonly", "no")
        try:
            from smoke_idempotency import exercise
            return exercise(dict(env, REDIS_ENABLED="true", REDIS_PORT=redis_port,
                                 IDEMPOTENCY_CACHE_TTL="30s"), cache, sql,
                            OWNER, wallet, call, docker, port, wait_until)
        finally:
            docker("rm", "-f", "-v", cache)
    if "--transfer" in sys.argv:
        return transfers(env, sql)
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


def transfers(env, sql):
    base = "/v1/wallets"
    route = "/v1/transfers"
    other = str(uuid.uuid4())
    with wallet(env):
        def create(owner):
            return call(base, {"name": "test", "currency": "INR"}, owner, expect=201)[1]["id"]

        a, b = create(OWNER), create(other)
        sender, recipient = base + "/" + a, base + "/" + b
        call(sender + "/deposits", dict(amount=110000, currency="INR", reference="seed"), expect=201)

        def balances():
            return (call(sender + "/balance", expect=200)[1]["balance"],
                    call(recipient + "/balance", owner=other, expect=200)[1]["balance"])

        assert balances() == (110000, 0)
        req = dict(source_wallet_id=a, destination_wallet_id=b, amount=10000,
                   currency="INR", reference="smoke-ref-transfer")
        receipt = call(route, req, expect=201)[1]
        assert receipt == dict(req, status="posted", transfer_id=str(uuid.UUID(receipt["transfer_id"])))
        assert balances() == (100000, 10000)
        for path, owner, side in [(sender, OWNER, "debit"), (recipient, other, "credit")]:
            url = path + "/transactions?reference=" + req["reference"]
            line, = call(url, owner=owner, expect=200)[1]["transactions"]
            assert line["transaction_id"] == receipt["transfer_id"] and line["type"] == "transfer"
            assert line["direction"] == side and line["amount"] == 10000
        call(sender + "/transactions?reference=smoke-ref-transfer", owner=other, expect=404)
        call(route, req, expect=409)
        call(route, req, owner=None, expect=403)
        call(route, req, owner=other, expect=404)
        call(route, "{", expect=400)
        call(route, dict(req, reference="bad", destination_wallet_id=a), expect=422)
        call(route, dict(req, reference="bad", currency="USD"), expect=422)
        assert call(route, dict(req, reference="bad", amount=100001), expect=422)[1]["error"]["code"] == "INSUFFICIENT_FUNDS"
        assert balances() == (100000, 10000)
        second = port()
        with wallet(dict(env, HTTP_PORT=second)):
            gate = Barrier(2, timeout=5)

            def spend(target):
                gate.wait()
                return call(route, dict(req, reference="process-" + target, amount=80000), target=target)

            with ThreadPoolExecutor(max_workers=2) as pool:
                results = sorted(pool.map(spend, (HTTP_PORT, second)))
            assert [r[0] for r in results] == [201, 422]
            assert results[1][1]["error"]["code"] == "INSUFFICIENT_FUNDS"
        assert balances() == (20000, 90000)
        rows = sql("""SELECT j.state, count(*),
          sum(amount) FILTER(WHERE direction='debit' AND account_id='%s'),
          sum(amount) FILTER(WHERE direction='credit' AND account_id='%s')
          FROM transactions j JOIN entries e ON e.transaction_id=j.id
          WHERE j.reference <> 'seed' GROUP BY j.id ORDER BY sum(amount)""" % (uuid.UUID(a), uuid.UUID(b)))
        assert rows.splitlines() == ["posted|2|10000|10000", "posted|2|80000|80000"]
        assert sql("SELECT count(*) FROM transactions") == "3"
        assert sql("SELECT string_agg(balance::text, ',' ORDER BY balance) FROM account_balances WHERE owner_id IS NOT NULL") == "20000,90000"
        print("H: 1 posted, 1 insufficient, balances 20000/90000. SQL", rows)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("smoke checks require Python assertions")
    db_port = port()
    container = docker("run", "-d", "-e", "POSTGRES_PASSWORD",
                       "-p", "127.0.0.1:" + db_port + ":5432", IMAGE)
    try:
        HTTP_PORT = port()
        # Do not inherit libpq or application configuration from the developer.
        settings = dict(PATH=os.environ["PATH"], APP_ENV="test", WALLET_AUTH_MODE="test-header", HTTP_PORT=HTTP_PORT,
                        DB_PORT=db_port, DB_NAME="postgres", DB_USER="postgres",
                        DB_PASSWORD=PASSWORD, DEV_WALLET_API="true", SANDBOX_FUNDING="true")
        smoke(container, settings)
    finally:
        docker("rm", "-f", "-v", container)
