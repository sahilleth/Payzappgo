"""Called only with the disposable resources created by smoke_wallet."""
import http.client
import json
import uuid
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier


def exercise(env, cache, sql, owner, wallet, call, docker, port, wait_until):
    other = str(uuid.uuid4())
    base, route = "/v1/wallets", "/v1/transfers"

    def redis(*args):
        return docker("exec", cache, "redis-cli", "--raw", *args)

    def keys():
        return set(redis("KEYS", "payzappgo:idem:v1:*").splitlines())

    def post(path, data, key, who=owner, target=None, status=201, discard=False):
        conn = http.client.HTTPConnection("127.0.0.1", int(target or env["HTTP_PORT"]), timeout=8)
        headers = {"Content-Type": "application/json", "X-Dev-Owner-ID": who}
        if key is not None:
            headers["Idempotency-Key"] = key
        try:
            conn.request("POST", path, data if isinstance(data, str) else json.dumps(data), headers)
            r = conn.getresponse()
            if discard:
                return  # no body read, response headers and status discarded
            body = r.read()
            rid = r.getheader("X-Request-ID")
            assert r.status == status and rid
            if status != 201:
                assert json.loads(body)["error"]["request_id"] == rid
            return body, r.getheader("Idempotency-Replayed"), rid, r.getheader("Location")
        finally:
            conn.close()

    def replay(first, second):
        assert first[0] == second[0] and first[1] is None and second[1] == "true"
        assert first[2] != second[2] and first[3] == second[3]

    def verify(label, number):
        # Exclude setup and check financial associations independently of HTTP.
        result = sql("""SELECT count(*),sum(d),sum(c) FROM (
          SELECT t.id,sum(e.amount) FILTER(WHERE e.direction='debit' AND e.account_id='%s') d,
          sum(e.amount) FILTER(WHERE e.direction='credit' AND e.account_id='%s') c
          FROM transactions t JOIN entries e ON e.transaction_id=t.id
          JOIN mutation_results m ON m.journal_id=t.id
          WHERE t.description='wallet-transfer' AND t.state='posted'
          AND (convert_from(m.payload,'UTF8')::jsonb->>'transfer_id')::uuid=t.id
          GROUP BY t.id HAVING count(*)=2) p""" % (uuid.UUID(a), uuid.UUID(b)))
        assert result == f"{number}|{10*number}|{10*number}", result
        assert sql("SELECT count(*) FROM transactions") == str(number + 1)
        assert sql("SELECT count(*) FROM mutation_results") == str(number + 3)
        assert sql("SELECT count(*) FROM entries") == str(2 * (number + 1))
        balances = sql("SELECT string_agg(balance::text,',' ORDER BY balance DESC) FROM account_balances WHERE owner_id IS NOT NULL")
        assert balances == f"{1000-10*number},{10*number}"
        print(label, "balances", balances, "cumulative transfer journals/debits/credits", result)

    wait_until(lambda: redis("PING") == "PONG")
    shared = "private-key-common"
    with wallet(env):
        create = dict(name="local", currency="INR")
        for invalid in (None, "", "bad:key", "x"*129):
            post(base, create, invalid, status=400)
        first = post(base, create, shared)
        replay(first, post(base, '{ "currency":"INR", "name":"local" }', shared))
        a = json.loads(first[0])["id"]
        b = json.loads(post(base, create, shared, other)[0])["id"]
        assert a != b and first[3] == base + "/" + a
        dep = base + "/" + a + "/deposits"
        fund = dict(amount=1000, currency="INR", reference="smoke-ref-seed")
        replay(post(dep, fund, shared), post(dep, fund, shared))
        assert sql("""SELECT count(*),sum(amount) FILTER(WHERE direction='debit'),
            sum(amount) FILTER(WHERE direction='credit') FROM entries""") == "2|1000|1000"
        post(base + "/" + b + "/deposits", fund, shared, status=409)
        assert len(keys()) == 3

        def payload(label):
            return dict(source_wallet_id=a, destination_wallet_id=b, currency="INR",
                        amount=10, reference="smoke-ref-" + label)

        gate = Barrier(2, timeout=5)

        def send(target):
            gate.wait()
            return post(route, payload("D"), shared, target=target)

        second = port()
        with wallet(dict(env, HTTP_PORT=second)):
            with ThreadPoolExecutor(2) as pool:
                pair = list(pool.map(send, (env["HTTP_PORT"], second)))
            replay(*sorted(pair, key=lambda x: bool(x[1])))
        assert len(keys()) == 4
        conflict = post(route, dict(payload("D"), amount=11), shared, status=409)
        assert json.loads(conflict[0])["error"]["code"] == "IDEMPOTENCY_KEY_REUSED"
        verify("D", 1)
        docker("stop", "-t", "3", cache)
        call("/readyz", expect=200)
        replay(post(route, payload("E"), "E"), post(route, payload("E"), "E"))
        verify("E", 2)
        docker("start", cache)
        wait_until(lambda: redis("PING") == "PONG")
        first = post(route, payload("F"), "F")
        key, = keys()
        assert int(redis("TTL", key)) > 0
        assert redis("DEL", key) == "1"
        replay(first, post(route, payload("F"), "F"))
        assert keys() == {key}
        verify("F", 3)
        first = post(route, payload("G"), "G")
    with wallet(dict(env, IDEMPOTENCY_CACHE_TTL="1s")):
        replay(first, post(route, payload("G"), "G"))
        verify("G", 4)
        post(route, payload("I"), "I", discard=True)
        recovered = post(route, payload("I"), "I")
        assert recovered[1] == "true"
        line, = call(base + "/" + a + "/transactions?reference=smoke-ref-I", expect=200)[1]["transactions"]
        assert line["transaction_id"] == json.loads(recovered[0])["transfer_id"]
        verify("I", 5)
        before = keys()
        first = post(route, payload("J"), "J")
        key, = keys() - before
        assert int(redis("PTTL", key)) > 0
        wait_until(lambda: redis("EXISTS", key) == "0")
        replay(first, post(route, payload("J"), "J"))
        assert redis("EXISTS", key) == "1"
        verify("J", 6)
