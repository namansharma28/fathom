# Fathom — Remote Deployment Architecture

How to run the three pieces — vLLM, Prometheus, Fathom — across machines
without exposing Prometheus publicly and without hardcoding credentials.

Companion to `EXTERNAL_INTEGRATION.md` (the connection/usage guide). This
document is the "where do things run and how do they reach each other?"
half. No Kubernetes, no new infrastructure, no new architecture.

---

## Components and their required co-location

| Component      | Can run on          | Notes                                                                    |
|----------------|---------------------|-------------------------------------------------------------------------|
| vLLM           | the GPU machine     | Needs the GPU. Exposes `/metrics` on a TCP port.                        |
| Prometheus     | anywhere that can reach vLLM's port | Simplest: **the same GPU machine**. It scrapes vLLM locally. |
| Fathom         | anywhere that can reach Prometheus's query API | **Does not need to be on the GPU machine**, and does not need to be on the same machine as Prometheus. |

Fathom only issues read-only HTTP queries to Prometheus's `/api/v1/*`. It
holds no GPU, needs no vLLM, and needs no network path to the GPU machine
itself — only to Prometheus.

---

## Topology (recommended, minimal)

```
┌────────────────────────── GPU machine ──────────────────────────┐
│                                                                  │
│   vLLM V1  ──/metrics──►  Prometheus  (bound to localhost:9090)│
│     :8000                  scrape job → 127.0.0.1:8000          │
│                                                                  │
└───────────────────────────────┬──────────────────────────────────┘
                                │ SSH tunnel (you initiate it)
                                │   ssh -N -L 9090:localhost:9090 user@gpu-host
                                ▼
┌────────────────────────── workstation / Fathom host ────────────┐
│                                                                  │
│   Fathom  ──PROMETHEUS_URL=http://localhost:9090──► (the tunnel)│
│                                                                  │
└──────────────────────────────────────────────────────────────────┘
```

Prometheus listens on `localhost` only on the GPU machine. The single
network path that carries telemetry into Fathom is an SSH tunnel you open
yourself. There is no public Prometheus endpoint.

---

## Step 1 — Prometheus bound to localhost on the GPU machine

Prometheus's `prometheus.yml` defines the vLLM scrape job. To keep it
private, Prometheus should bind its web/API to loopback, not `0.0.0.0`:

Run Prometheus (Docker example, GPU machine):

```bash
docker run -d \
  --name fathom-prom \
  -p 127.0.0.1:9090:9090 \
  -v /path/to/prometheus.yml:/etc/prometheus/prometheus.yml:ro \
  --restart unless-stopped \
  prom/prometheus:v2.53.1 \
  --config.file=/etc/prometheus/prometheus.yml \
  --web.enable-lifecycle
```

The key flag is `-p 127.0.0.1:9090:9090` — the host mapping is on
loopback, so port 9090 is not reachable from the network even before the
tunnel. If you'd rather run Prometheus bare, use
`--web.listen-address=127.0.0.1:9090` instead of the flag above.

Confirm locally on the GPU machine:

```bash
curl -s 'http://127.0.0.1:9090/api/v1/query' -G \
     --data-urlencode 'query=vllm:num_requests_running'
# Expect status "success"
```

---

## Step 2 — SSH tunnel from the Fathom host

On the machine where Fathom runs, open the tunnel. This moves
`localhost:9090` on *your* box to `localhost:9090` on the GPU box:

```bash
ssh -N -L 9090:localhost:9090 user@gpu-host
```

- `-N` — do not open a remote shell; just forward.
- `-L 9090:localhost:9090` — local `:9090` → remote `localhost:9090`.
- The GPU machine never listens on a public address for this; only the
  SSH session carries the bytes.

For a persistent, hands-off variant, put it in `~/.ssh/config` on the
Fathom host:

```
Host gpu-host
    User user
    HostName gpu-host.example.com
    LocalForward 9090 localhost:9090
    # use your normal IdentityFile / key auth
```

Then a bare `ssh -N gpu-host` re-opens the tunnel. There are no
credentials in the Fathom code or config — auth stays in your SSH key.

---

## Step 3 — Point Fathom at the tunnel

Because the tunnel exposes the remote Prometheus as `localhost:9090`,
Fathom's `PROMETHEUS_URL` is the default value. Run Fathom on its own
host (not on the GPU machine):

```bash
export PROMETHEUS_URL=http://localhost:9090   # the tunnel
export VLLM_MODEL=<model-name>                 # only if multi-model

# From a fresh checkout:
go run ./cmd/fathom
```

Or from the built image (see `Dockerfile.backend`, entrypoint is `fathom`,
which reads the environment directly):

```bash
docker build -f Dockerfile.backend -t fathom-backend .
docker run --rm \
  -e PROMETHEUS_URL=http://localhost:9090 \
  -e VLLM_MODEL=<model-name> \
  -p 8080:8080 \
  fathom-backend
```

> `DATABASE_URL` is optional. If Postgres isn't reachable, Fathom logs a
> warning and serves investigations without persistence (see
> `EXTERNAL_INTEGRATION.md` step 4).

Fathom listens on `:8080`. Point a browser or `curl` at
`http://<fathom-host>:8080/healthz`; the `"prometheus": true` field
confirms Fathom reached Prometheus **through the tunnel**.

---

## Alternatives to the plain SSH tunnel

Pick one; all keep Prometheus off the public internet.

| Variant | How | When to use |
|---|---|---|
| **SSH local forward** (above) | `ssh -N -L` | Default. No extra infra. |
| **SSH remote forward** | On the GPU host run `ssh -N -R 9090:localhost:9090 user@fathom-host`, then set Fathom's `PROMETHEUS_URL=http://localhost:9090`. | When Fathom's box can reach you but the reverse is awkward. |
| **Private network / VPC peering** | Put Fathom and Prometheus on a private subnet; set `PROMETHEUS_URL=http://<private-prom-ip>:9090`. Keep Prometheus bound to the private interface, not `0.0.0.0`. | You already have private networking and want a stable path instead of a live tunnel. |
| **Prometheus auth** | Put an auth-requiring proxy in front of Prometheus and set its URL as `PROMETHEUS_URL`. | Your Prometheus enforces credentials (note: Fathom's collector currently does an unauthenticated GET — see the open item below). |

---

## What Fathom does not need

To keep this the smallest possible setup:

- **No Kubernetes.** Plain containers / processes are enough.
- **No second Prometheus, no HA cluster, no remote_write.** One Prometheus
  that scrapes vLLM is the entire telemetry store.
- **No Fathom service mesh / load balancer.** Fathom is a single
  long-running process; one instance is fine.
- **No vLLM on the Fathom host.** Fathom never talks to vLLM.
- **No exposed Prometheus port.** Loopback binding + tunnel is the whole
  story.

---

## Open item: authenticated Prometheus

Fathom's collector issues **unauthenticated HTTP GET** queries to
`PROMETHEUS_URL` (`internal/collector/prometheus.go` → `doGet`). This is
correct for the SSH-tunnel topology above, because the tunnel itself is the
trust boundary: Prometheus stays on loopback and only the authenticated SSH
session can reach it.

If instead you rely on Prometheus *itself* for authentication (an auth proxy
or basic-auth), Fathom's current client will not send credentials and the
queries will be rejected. That is a capability gap, not a bug in this
topology — the tunnel approach sidesteps it. This is noted here so it is
tracked rather than silently assumed.

---

## Verification that the topology is sound

Before running any investigation:

1. On the Fathom host, `curl -s http://localhost:9090/api/v1/query` (through
   the tunnel) returns vLLM series — proves the tunnel carries telemetry.
2. `curl -s http://localhost:8080/healthz` shows `"prometheus": true` —
   proves Fathom reached Prometheus.
3. Neither step opens a public Prometheus endpoint.

Neither proves diagnosis works. That requires the live-validation checklist
in `EXTERNAL_INTEGRATION.md` (run a real investigation against a window
where you injected a known fault and confirm the findings point at it).
