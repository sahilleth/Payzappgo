"""Exercise the compiled services only against disposable local infrastructure."""
import http.client
import json
import os
import secrets
import signal
import subprocess
import tempfile
import uuid
import time
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, ExitStack
from pathlib import Path
from threading import Barrier

from smoke_wallet import IMAGE, PASSWORD, docker, port, wait_until

REDIS = "redis:8-alpine@sha256:7c001f908c1ff6b7cb87fabf75dce17abea4de0f4a4a1e26d94a43a7c2a4ddb2"
PASS = secrets.token_urlsafe(32)
private = [PASS, PASSWORD, "Bearer ", "$argon2id$", "PRIVATE KEY", "alice@example.test"]


def call(target, path, data=None, token=None, key=None, status=200, spoof=False):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    if key:
        headers["Idempotency-Key"] = key
    if spoof:
        headers["X-Dev-Owner-ID"] = str(uuid.uuid4())
    conn = http.client.HTTPConnection("127.0.0.1", int(target), timeout=45)
    try:
        body = json.dumps(data) if isinstance(data, dict) else data
        conn.request("GET" if data is None else "POST", path, body, headers)
        res = conn.getresponse()
        obj = json.loads(res.read() or b"{}")
        assert res.getheader("X-Request-ID")
        assert status is None or res.status == status, (path, res.status, obj.get("error", {}).get("code"))
        if "error" in obj:
            assert obj["error"]["request_id"] == res.getheader("X-Request-ID")
        if "access_token" in obj:
            private.extend([obj["access_token"], obj["refresh_token"]])
        return res.status, obj, res.getheader("Idempotency-Replayed")
    finally:
        conn.close()


@contextmanager
def process(name, env, target):
    with tempfile.TemporaryFile(mode="w+") as log:
        proc = subprocess.Popen(["./bin/" + name], env=env, stdout=log, stderr=log)
        try:
            wait_until(lambda: call(target, "/healthz")[0] == 200)
            call(target, "/readyz")
            yield
        finally:
            proc.send_signal(signal.SIGTERM)
            try:
                rc = proc.wait(timeout=20)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
            log.seek(0)
            text = log.read()
            assert rc == 0 and "server stopped" in text and "DATA RACE" not in text
            assert all(value not in text for value in private)
            print(name, "shutdown and redaction OK")


def exercise(env, pg, redis):
    a, w = env["AUTH_PORT"], env["HTTP_PORT"]
    wallet_env = dict(env)
    wallet_env.pop("AUTH_JWT_PRIVATE_KEY_FILE")
    root, wallets, send = "/v1/auth/", "/v1/wallets", "/v1/transfers"

    def sql(stmt, db="sandbox_auth"):
        return docker("exec", pg, "psql", "-U", "postgres", "-d", db, "-At", "-v", "ON_ERROR_STOP=1", "-c", stmt)

    def counts():
        return sql("""SELECT (SELECT count(*) FROM users),(SELECT count(*) FROM refresh_sessions),
            count(*),count(t.consumed_at),count(*) FILTER(WHERE t.consumed_at IS NULL AND s.revoked_at IS NULL
            AND t.expires_at>now() AND s.expires_at>now()),(SELECT count(*) FROM refresh_sessions WHERE revoked_at IS NOT NULL)
            FROM refresh_tokens t JOIN refresh_sessions s ON t.session_id=s.id""")

    def money(expected):
        row = sql("""WITH pairs AS (SELECT j.id,count(e.id) n,sum(e.amount) FILTER(WHERE direction='debit') d,
           sum(e.amount) FILTER(WHERE direction='credit') c FROM transactions j LEFT JOIN entries e ON j.id=e.transaction_id
           WHERE state='posted' GROUP BY j.id)
           SELECT (SELECT count(*) FROM transactions),sum(n),sum(d),sum(c),
           (SELECT count(*) FROM mutation_results),count(*) FILTER(WHERE n<>2 OR d IS DISTINCT FROM c),
           (SELECT balance FROM account_balances WHERE account_id='%s'),
           (SELECT balance FROM account_balances WHERE account_id='%s') FROM pairs""" % (uuid.UUID(src), uuid.UUID(dst)), "postgres")
        assert row == expected, row
        print("journals|entries|debits|credits|receipts|invalid|sender|recipient", row)

    def credentials(who):
        return {"email": who + "@example.test", "password": PASS}

    def login(who):
        return call(a, root + "login", credentials(who))[1]

    def refresh(pair, status=200, target=a):
        return call(target, root + "refresh", {"refresh_token": pair["refresh_token"]}, status=status)

    def sender(pair, replay):
        r = call(w, send, payload, pair["access_token"], "original", 201)
        assert r[2] == replay
        return r[1]

    with process("auth", env, a):
        alice = call(a, root + "register", credentials("alice"), status=201)[1]
        bob = call(a, root + "register", credentials("bob"), status=201)[1]
        call(a, root + "register", credentials("ALICE"), status=409)
        call(a, root + "register", dict(credentials("bob"), admin=True), status=400)
        call(a, root + "register", "x" * 8193, status=413)
        assert sql("SELECT count(*) FROM transactions", "postgres") == "0"
        assert sql("SELECT to_regclass('public.users') IS NULL", "postgres") == "t"
        assert sql("SELECT to_regclass('public.entries') IS NULL") == "t"
        initial = login("alice")
        alt = port()
        with process("auth", dict(env, AUTH_PORT=alt), alt):
            gate = Barrier(2, timeout=10)

            def race(target):
                gate.wait()
                return refresh(initial, None, target)
            with ThreadPoolExecutor(2) as executor:
                winner, refused = sorted(executor.map(race, [a, alt]), key=lambda v: v[0])
            assert winner[0] == 200 and refused[1]["error"]["code"] == "REFRESH_TOKEN_REUSED"
            assert refresh(winner[1], 401)[1]["error"]["code"] == "SESSION_REVOKED"
            print("C two processes", counts())
            assert counts() == "2|1|2|1|0|1"

        alice1, bob1 = login("alice"), login("bob")
        ta, tb = alice1["access_token"], bob1["access_token"]
        for profile, token in [(alice, ta), (bob, tb)]:
            assert call(a, root + "me", token=token)[1] == profile
        call(a, root + "refresh", {"refresh_token": ta}, status=401)
        with process("wallet", wallet_env, w):
            create = {"name": "Local", "currency": "INR"}
            src = call(w, wallets, create, ta, "create", 201)[1]["id"]
            dst = call(w, wallets, create, tb, "create", 201)[1]["id"]
            assert src != dst
            path = wallets + "/" + src
            deposit = dict(amount=111000, currency="INR", reference="fund")
            call(w, path + "/deposits", deposit, ta, "fund", 201)
            payload = dict(source_wallet_id=src, destination_wallet_id=dst, amount=10000, currency="INR", reference="jwt-transfer")
            receipt = sender(alice1, None)
            assert sender(alice1, "true") == receipt
            alice2 = refresh(alice1)[1]
            assert sender(alice2, "true") == receipt
            alice3 = login("alice")
            assert sender(alice3, "true") == receipt
            for suffix in ("", "/balance", "/transactions", "/transactions?reference=jwt-transfer"):
                call(w, path + suffix, token=tb, status=404)
            assert call(w, wallets, token=tb)[1]["wallets"][0]["id"] == dst
            call(w, path + "/deposits", deposit, tb, "fund", 404)
            call(w, send, payload, tb, "original", 404)
            call(w, send, payload, ta, "original", 403, True)
            for invalid in [None, ta + "x", alice1["refresh_token"]]:
                call(w, send, payload, invalid, "original", 401, True)
            call(w, send, payload, ta+"x", "original", 401)
            call(w, send, payload, None, "original", 401)
            money("2|4|121000|121000|4|0|101000|10000")

            def storm(duplicate):
                gate = Barrier(100, timeout=20)

                def execute(i):
                    ref = "duplicate" if duplicate else "unique-" + str(i)
                    gate.wait()
                    return call(w, send, dict(payload, reference=ref, amount=1000 if duplicate else 2000), ta, ref, None)
                with ThreadPoolExecutor(100) as executor:
                    results = list(executor.map(execute, range(100)))
                outcomes = Counter((status, replay) for status, _, replay in results)
                print("G", outcomes)
                if duplicate:
                    assert outcomes == {(201, None): 1, (201, "true"): 99}
                    assert len({v["transfer_id"] for _, v, _ in results}) == 1
                else:
                    assert outcomes == {(201, None): 50, (422, None): 50}
                    assert all(v["error"]["code"] == "INSUFFICIENT_FUNDS" for code, v, _ in results if code == 422)
            storm(True)
            money("3|6|122000|122000|5|0|100000|11000")
            storm(False)
            money("53|106|222000|222000|55|0|0|111000")
            alice4 = refresh(alice2)[1]
            assert refresh(alice1,401)[1]["error"]["code"] == "REFRESH_TOKEN_REUSED"
            refresh(alice4,401)
            call(a, root+"me", token=ta, status=401)
            call(a, root+"logout", "", tb, status=204)
            call(a, root+"logout", "", tb, status=204)
            refresh(bob1,401)
            call(w, wallets, token=tb)  # offline verification through access expiry
            alice5 = login("alice")
            call(a, root+"logout-all", "", alice3["access_token"], status=204)
            refresh(alice3,401)
            refresh(alice5,401)
            assert sender(alice3, "true") == receipt
            live = login("alice")
            print("before restart", counts())

    with process("auth", env, a), process("wallet", wallet_env, w):
        refresh(alice4,401)
        rotated = refresh(live)[1]
        assert sender(rotated, "true") == receipt
        docker("stop", "-t", "3", redis)
        assert sender(rotated, "true") == receipt
        docker("start", redis)
        call(w, "/readyz")
        money("53|106|222000|222000|55|0|0|111000")
        assert sql("SELECT count(*) FROM users WHERE password_hash LIKE '$argon2id$%'") == "2"
        assert sql("SELECT count(*) FROM refresh_tokens WHERE octet_length(digest)<>32") == "0"
        assert sql("SELECT count(*) FROM security_events WHERE kind='reuse'") == "2"
        print("after restart", counts())
        assert counts() == "2|6|10|4|1|5"
        print("events", sql("SELECT kind,count(*) FROM security_events GROUP BY kind ORDER BY kind"))

    with process("auth", env, a):
        gate = Barrier(29, timeout=20)

        def attempt(_):
            gate.wait()
            return call(a, root+"login", credentials("unknown"), status=None)[0]
        with ThreadPoolExecutor(28) as executor:
            jobs = [executor.submit(attempt, i) for i in range(28)]
            gate.wait()
            call(a, "/healthz")
            statuses = Counter(job.result() for job in jobs)
        print("H", statuses, counts())
        assert statuses == {401: 20, 429: 8}
        assert counts() == "2|6|10|4|1|5"

    with process("auth", dict(env, AUTH_ACCESS_TOKEN_TTL="1s"), a), process("wallet", dict(wallet_env, AUTH_CLOCK_SKEW="0s"), w):
        short = login("alice")
        time.sleep(1.1)  # wait for actual JWT expiry
        rejected = call(w, send, payload, short["access_token"], "original", 401)
        assert rejected[1]["error"]["code"] == "TOKEN_EXPIRED"
        money("53|106|222000|222000|55|0|0|111000")
        print("expired replay denied", counts())


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions required")
    with ExitStack() as stack:
        tmp = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        dbport, redisport = port(), port()
        pg = docker("run", "-d", "-e", "POSTGRES_PASSWORD", "-p", "127.0.0.1:"+dbport+":5432", IMAGE)
        stack.callback(docker, "rm", "-f", "-v", pg)
        cache = docker("run", "-d", "-p", "127.0.0.1:"+redisport+":6379", REDIS, "redis-server", "--save", "")
        stack.callback(docker, "rm", "-f", "-v", cache)
        wait_until(lambda: subprocess.run(["docker","exec",pg,"pg_isready","-h","127.0.0.1","-U","postgres"],stdout=subprocess.DEVNULL).returncode == 0)
        env = dict(PATH=os.environ["PATH"], APP_ENV="test", DB_USER="postgres", DB_NAME="postgres",
                   DB_PASSWORD=PASSWORD, DB_PORT=dbport, AUTH_DB_NAME="sandbox_auth", AUTH_PORT=port(),
                   AUTH_JWT_PRIVATE_KEY_FILE=str(tmp/"private.pem"),AUTH_JWT_PUBLIC_KEY_FILE=str(tmp/"public.pem"),
                   HTTP_PORT=port(), DEV_WALLET_API="true", SANDBOX_FUNDING="true", REDIS_ENABLED="true",
                   REDIS_PORT=redisport, REQUEST_TIMEOUT="30s", WRITE_TIMEOUT="40s")
        subprocess.run(["./bin/authkeys"], env=env, check=True)
        assert (tmp/"private.pem").stat().st_mode & 0o077 == 0
        assert subprocess.run(["./bin/authkeys"], env=env, capture_output=True).returncode != 0
        for action in ("up", "auth-init", "auth-up"):
            subprocess.run(["./bin/migrate",action],env=env,check=True)
        exercise(env, pg, cache)
