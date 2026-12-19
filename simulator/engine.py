"""
Fathom Inference Simulator — Simulated vLLM Engine State

Simulates a production LLM inference engine (vLLM-style PagedAttention)
running on CPU. Models queueing, prefill/decode phases, KV cache block
allocation, request preemption, and GPU utilization counters.

All values generated here are SIMULATED telemetry, clearly labeled as such.
"""

import math
import random
import threading
import time
from collections import deque
from dataclasses import dataclass, field
from typing import Deque, Dict, List

# Simulation tick resolution in seconds. Must match the sleep interval of
# the background loop in main.py — decode progress assumes this much
# simulated time elapses per tick.
TICK_SECONDS = 0.05

# KV cache thresholds (fraction of blocks in use).
SWAP_IN_THRESHOLD = 0.92   # swapped-out requests return only below this
PREEMPT_THRESHOLD = 0.96   # running requests are preempted above this

# Latency histogram bucket boundaries (seconds) for TTFT/TPOT exposition,
# upper bounds in ascending order; a "+Inf" bucket is rendered implicitly.
LATENCY_BUCKETS = [0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0]


class CumulativeHistogram:
    """Classic Prometheus histogram accumulator with counter semantics.

    Tracks cumulative bucket counts (one per upper bound), total observation
    count, and total observation sum. State is updated once per observation
    and lives entirely outside the bounded completed-request history, so
    bucket/count/sum series never decrease during normal simulator operation.
    They reset only when the simulator process restarts, which Prometheus
    interprets as a regular counter reset.
    """

    def __init__(self, buckets: List[float]):
        self.buckets = sorted(buckets)
        # _cumulative[i] = number of observations <= buckets[i]. Each observe()
        # touches every covering bucket, so counts stay cumulative without
        # any per-scrape recomputation.
        self._cumulative = [0] * len(self.buckets)
        self.count = 0
        self.sum = 0.0

    def observe(self, value: float) -> None:
        """Record one observation into the histogram."""
        self.count += 1
        self.sum += value
        for i, upper in enumerate(self.buckets):
            if value <= upper:
                self._cumulative[i] += 1

    def bucket_counts(self) -> List[int]:
        """Cumulative counts, one per bucket bound, ascending."""
        return list(self._cumulative)


@dataclass
class SimulatedRequest:
    """A single simulated inference request lifecycle."""
    request_id: int
    prompt_tokens: int
    max_output_tokens: int
    generated_tokens: int = 0
    state: str = "queued"  # queued -> prefill -> decoding -> done
    queued_at: float = field(default_factory=time.time)
    prefill_started_at: float = 0.0
    first_token_at: float = 0.0
    finished_at: float = 0.0
    ttft_seconds: float = 0.0
    preempted: bool = False
    itl_accum: float = 0.0
    long_context: bool = False


class SimulatedInferenceEngine:
    """
    Simulates a vLLM continuous-batching inference engine.

    State machine per request:
        queued -> prefill (prompt processing, compute-bound)
               -> decoding (token-by-token, memory-bound)
               -> done

    KV cache: fixed number of blocks; each running request consumes blocks
    proportional to total tokens (prompt + generated). When cache is over
    capacity, the newest running request is preempted (its KV blocks are
    offloaded) and it waits in the swap queue until headroom returns,
    matching vLLM preemption/recompute behavior.
    """

    def __init__(self, config: Dict):
        self.config = config
        self.lock = threading.Lock()

        # Engine capacity configuration (vLLM-equivalent parameters)
        self.max_num_seqs = config.get("max_num_seqs", 16)
        self.total_kv_blocks = config.get("total_kv_blocks", 2000)
        self.block_size_tokens = config.get("block_size_tokens", 16)
        self.max_model_len = config.get("max_model_len", 8192)
        self.gpu_memory_utilization = config.get("gpu_memory_utilization", 0.90)

        # Engine version marker for Scenario C (config regression)
        self.engine_version = config.get("engine_version", "v0.4.2")
        self.max_num_seqs_effective = self.max_num_seqs

        # Live state
        self.next_request_id = 0
        self.waiting: List[SimulatedRequest] = []
        self.running: List[SimulatedRequest] = []
        self.swapped: List[SimulatedRequest] = []
        self.completed: List[SimulatedRequest] = []
        self.total_preemptions = 0
        # True cumulative completed-request counter for exposition; the
        # bounded self.completed list cannot serve as a counter source
        # because eviction would make it decrease.
        self.total_completed = 0

        # Cumulative latency histograms (TTFT / TPOT). Observed once per
        # completed request, independent of the bounded self.completed list,
        # so the exposed counters are monotonic until process restart.
        self.ttft_histogram = CumulativeHistogram(LATENCY_BUCKETS)
        self.tpot_histogram = CumulativeHistogram(LATENCY_BUCKETS)

        # True arrival timestamps (requests/s over a rolling window).
        self.submit_times: Deque[float] = deque()

        # Optional sustained-arrival phase from a queue_spike fault
        self.sustained_arrivals: Dict | None = None

        # Optional sustained long-context workload phase (kv_exhaustion):
        # submits long-context requests at interval until this deadline.
        self.long_context_until: float = 0.0
        self.long_context_rps: float = 0.0
        self._next_long_context_at: float = 0.0

        # Rolling telemetry history (last N ticks of observations)
        self.history: List[Dict] = []
        self.history_max = 600

        # EVALUATION GROUND TRUTH (isolated from collector/investigation engine)
        # These fields are NEVER exposed via Prometheus metrics or any
        # collector-accessible endpoint. They are ONLY served via /eval/status.
        self._active_fault_id: str = ""
        self._active_fault_type: str = ""
        self._fault_injected_at: float = 0.0
        self._fault_params: Dict = {}

    # ------------------------------------------------------------------
    # KV cache accounting (running requests occupy blocks; swapped
    # requests have been offloaded and occupy none)
    # ------------------------------------------------------------------
    def _blocks_for(self, req: SimulatedRequest) -> int:
        tokens = req.prompt_tokens + req.generated_tokens
        return -(-tokens // self.block_size_tokens)  # ceil division

    def _running_blocks(self) -> int:
        return sum(self._blocks_for(r) for r in self.running)

    def _cache_usage(self) -> float:
        return min(1.0, self._running_blocks() / self.total_kv_blocks)

    # ------------------------------------------------------------------
    # Request admission
    # ------------------------------------------------------------------
    def submit_request(self, prompt_tokens: int, max_output_tokens: int) -> int:
        with self.lock:
            req = self._record_arrival(prompt_tokens, max_output_tokens)
            return req.request_id

    def _record_arrival(
        self,
        prompt_tokens: int,
        max_output_tokens: int,
        long_context: bool = False,
    ) -> SimulatedRequest:
        """Create and enqueue a request, counting it as an arrival."""
        req = SimulatedRequest(
            request_id=self.next_request_id,
            prompt_tokens=prompt_tokens,
            max_output_tokens=max_output_tokens,
            long_context=long_context,
        )
        self.next_request_id += 1
        self.waiting.append(req)
        now = time.time()
        self.submit_times.append(now)
        self._prune_submits(now)
        return req

    def _prune_submits(self, now: float):
        while self.submit_times and self.submit_times[0] < now - 120:
            self.submit_times.popleft()

    # ------------------------------------------------------------------
    # Fault injection controls
    # ------------------------------------------------------------------
    def set_fault(self, fault: Dict):
        with self.lock:
            fault_type = fault.get("type")

            # Record ground truth for evaluation (only for non-reset faults)
            if fault_type and fault_type != "reset":
                self._active_fault_id = f"fault-{int(time.time()*1000)}-{random.randint(1000,9999)}"
                self._active_fault_type = fault_type
                self._fault_injected_at = time.time()
                self._fault_params = {k: v for k, v in fault.items() if k != "type"}
            elif fault_type == "reset":
                self._active_fault_id = ""
                self._active_fault_type = ""
                self._fault_injected_at = 0.0
                self._fault_params = {}

            if fault_type == "queue_spike":
                # Scenario A: surge of concurrent requests saturating admission.
                # One-shot burst + optional sustained elevated-arrival phase so
                # backlog persists across an investigation window (a lone burst
                # is absorbed quickly and window-mean statistics would miss it).
                surge = fault.get("surge_requests", 60)
                for _ in range(surge):
                    self._record_arrival(
                        random.randint(180, 400),
                        random.randint(80, 200),
                    )
                if fault.get("sustain_rps"):
                    self.sustained_arrivals = {
                        "rps": float(fault["sustain_rps"]),
                        "until": time.time() + float(fault.get("sustain_seconds", 120)),
                    }

            elif fault_type == "prompt_burst":
                # Alternative explanation test: large prompts, normal concurrency
                burst = fault.get("count", 8)
                for _ in range(burst):
                    self._record_arrival(
                        random.randint(6000, 9000),
                        random.randint(64, 128),
                    )

            elif fault_type == "kv_exhaustion":
                # Scenario B: long-context workload pressure on KV cache.
                # One-shot batch + sustained long-context arrival phase so the
                # cache stays saturated across an investigation window (a lone
                # batch finishes and cache usage dilutes to nothing).
                count = fault.get("long_context_requests", 14)
                for _ in range(count):
                    self._record_arrival(
                        random.randint(3000, 5000),
                        random.randint(400, 700),
                        long_context=True,
                    )
                if fault.get("sustain_seconds", 120) > 0:
                    self.long_context_until = time.time() + float(
                        fault.get("sustain_seconds", 120)
                    )
                    self.long_context_rps = float(fault.get("sustain_rps", 0.5))
                    self._next_long_context_at = time.time()

            elif fault_type == "config_regression":
                # Scenario C: a bad deploy slashes the concurrency limit far
                # below demand (equivalent to shipping max_num_seqs=2). Must
                # actually bind: baseline concurrency at 1.5 rps is ~4, so
                # cutting to 2 forces queueing + reduced admission.
                self.max_num_seqs_effective = max(2, self.max_num_seqs // 16)
                self.engine_version = "v0.4.3-regressed"

            elif fault_type == "combined_kv_queue":
                # Holdout scenario: combined KV cache pressure + queue surge
                # Not used during development, only for holdout evaluation
                for _ in range(fault.get("surge_requests", 20)):
                    self._record_arrival(
                        random.randint(180, 400),
                        random.randint(80, 200),
                    )
                count = fault.get("long_context_requests", 8)
                for _ in range(count):
                    self._record_arrival(
                        random.randint(3000, 5000),
                        random.randint(400, 700),
                        long_context=True,
                    )
                if fault.get("sustain_seconds", 120) > 0:
                    self.sustained_arrivals = {
                        "rps": float(fault.get("sustain_rps", 10.0)),
                        "until": time.time() + float(fault.get("sustain_seconds", 120)),
                    }
                    self.long_context_until = time.time() + float(fault.get("sustain_seconds", 120))
                    self.long_context_rps = float(fault.get("sustain_rps", 10.0))
                    self._next_long_context_at = time.time()

            elif fault_type == "partial_kv_preemption":
                # Holdout scenario: partial KV cache exhaustion with lower preemption rate
                count = fault.get("long_context_requests", 10)
                for _ in range(count):
                    self._record_arrival(
                        random.randint(3000, 5000),
                        random.randint(400, 700),
                        long_context=True,
                    )
                if fault.get("sustain_seconds", 120) > 0:
                    self.long_context_until = time.time() + float(
                        fault.get("sustain_seconds", 120)
                    )
                    self.long_context_rps = float(fault.get("sustain_rps", 0.3))
                    self._next_long_context_at = time.time()

            elif fault_type == "reset":
                # Clear all active faults and restore factory state so each
                # test scenario starts from an identical healthy baseline.
                self.max_num_seqs_effective = self.max_num_seqs
                self.engine_version = self.config.get("engine_version", "v0.4.2")
                self.sustained_arrivals = None
                self.long_context_until = 0.0
                self.long_context_rps = 0.0
                self._next_long_context_at = 0.0
                self.waiting = []
                self.running = []
                self.swapped = []
                self.submit_times.clear()

    # ------------------------------------------------------------------
    # Simulation tick (called every TICK_SECONDS by the background loop)
    # ------------------------------------------------------------------
    def tick(self):
        with self.lock:
            now = time.time()

            # ---- 0. Sustained surge arrivals (queue_spike follow-through) ----
            if self.sustained_arrivals and now < self.sustained_arrivals["until"]:
                # Per-tick Poisson arrivals (Knuth's algorithm; lambda is
                # small — rps * 0.05 — so the loop is cheap).
                expected = self.sustained_arrivals["rps"] * TICK_SECONDS
                L = math.exp(-expected)
                k, p = 0, 1.0
                while True:
                    k += 1
                    p *= random.random()
                    if p <= L:
                        break
                for _ in range(k - 1):
                    self._record_arrival(
                        random.randint(180, 400),
                        random.randint(80, 200),
                    )
            elif self.sustained_arrivals and now >= self.sustained_arrivals["until"]:
                self.sustained_arrivals = None

            # ---- 0.5 Sustained long-context arrivals (kv_exhaustion
            #      follow-through): steady drip of long-context requests so
            #      KV cache stays saturated across an investigation window.
            if now < self.long_context_until:
                if now >= self._next_long_context_at:
                    self._record_arrival(
                        random.randint(3000, 5000),
                        random.randint(400, 700),
                        long_context=True,
                    )
                    self._next_long_context_at = now + 1.0 / self.long_context_rps
            elif self.long_context_until:
                self.long_context_until = 0.0

            while self.swapped:
                candidate = self.swapped[0]
                projected = self._running_blocks() + self._blocks_for(candidate)
                if projected / self.total_kv_blocks >= SWAP_IN_THRESHOLD:
                    break
                self.swapped.pop(0)
                # A preempted pre-decode request re-enters prefill (its KV
                # blocks were discarded); a decoding request resumes decode.
                candidate.state = (
                    "prefill" if candidate.first_token_at == 0.0 else "decoding"
                )
                if candidate.state == "prefill":
                    candidate.prefill_started_at = now
                self.running.append(candidate)

            # ---- 2. Admission: waiting -> running (respect max_num_seqs) ----
            while self.waiting and len(self.running) < self.max_num_seqs_effective:
                req = self.waiting.pop(0)
                req.state = "prefill"
                req.prefill_started_at = now
                self.running.append(req)

            # ---- 3. Preempt newest decoding request when cache over capacity ----
            # (vLLM preempts the most recently scheduled request; prefill-stage
            # requests are never preempted mid-prefill)
            if self._cache_usage() > PREEMPT_THRESHOLD:
                victim_idx = next(
                    (i for i in range(len(self.running) - 1, -1, -1)
                     if self.running[i].state == "decoding"),
                    -1,
                )
                if victim_idx >= 0:
                    victim = self.running.pop(victim_idx)
                    victim.preempted = True
                    self.total_preemptions += 1
                    self.swapped.append(victim)

            # ---- 4. Progress each running request ----
            arrival_count = len(self.running)
            for req in list(self.running):
                if req.state == "prefill":
                    # Prefill: compute-bound. Duration scales with prompt size
                    # and degrades slightly with batch contention.
                    prefill_seconds = (
                        0.004 * req.prompt_tokens
                        * (1.0 + 0.05 * max(0, arrival_count - 8))
                        / 1000.0
                    )
                    if (now - req.prefill_started_at) >= prefill_seconds:
                        req.state = "decoding"
                        req.first_token_at = now
                        req.ttft_seconds = now - req.queued_at
                elif req.state == "decoding":
                    # Decode: memory-bandwidth bound. ITL degrades with batch
                    # size (compute contention); preempted requests pay a
                    # recompute penalty.
                    batch_penalty = 1.0 + 0.009 * max(0, arrival_count - 8)
                    if req.preempted:
                        batch_penalty *= 1.8
                    itl = 0.022 * batch_penalty

                    # TICK_SECONDS of simulated decode time elapses per tick;
                    # a token is emitted for each full ITL that fits.
                    req._itl_accum = getattr(req, "_itl_accum", 0.0) + TICK_SECONDS
                    while req._itl_accum >= itl:
                        req._itl_accum -= itl
                        req.generated_tokens += 1

                    if req.generated_tokens >= req.max_output_tokens:
                        req.state = "done"
                        req.finished_at = now
                        self.running.remove(req)
                        self.completed.append(req)
                        self.total_completed += 1
                        self._record_latency_observation(req)
                        # Keep last 500 completed for metrics
                        if len(self.completed) > 500:
                            self.completed.pop(0)

            # ---- 5. Record telemetry snapshot ----
            running_reqs = [r for r in self.running if r.state in ("prefill", "decoding")]
            cache_usage = self._cache_usage()

            ttfts = [r.ttft_seconds for r in self.completed if r.ttft_seconds > 0]
            ttft_p95 = sorted(ttfts)[int(0.95 * len(ttfts))] if ttfts else 0.0

            decode_speeds = []
            for r in self.completed[-100:]:
                if r.finished_at > r.first_token_at > 0:
                    gen_time = r.finished_at - r.first_token_at
                    if r.generated_tokens > 0 and gen_time > 0:
                        decode_speeds.append(gen_time / r.generated_tokens)
            tpot_p95 = sorted(decode_speeds)[int(0.95 * len(decode_speeds))] if decode_speeds else 0.0

            prompt_tokens_list = [r.prompt_tokens for r in self.completed[-100:]]
            avg_prompt_tokens = sum(prompt_tokens_list) / len(prompt_tokens_list) if prompt_tokens_list else 0

            # True request arrival rate over the last 60 seconds
            self._prune_submits(now)
            cutoff = now - 60
            arrival_rate = (sum(1 for t in self.submit_times if t >= cutoff) / 60.0)

            snapshot = {
                "ts": now,
                "num_requests_waiting": len(self.waiting),
                "num_requests_running": len(running_reqs),
                "num_requests_swapped": len(self.swapped),
                "gpu_cache_usage_perc": cache_usage,
                "num_preemptions_total": self.total_preemptions,
                "ttft_p95_seconds": ttft_p95,
                "tpot_p95_seconds": tpot_p95,
                "avg_prompt_tokens": avg_prompt_tokens,
                "arrival_rate_rps": arrival_rate,
                "engine_version": self.engine_version,
                "max_num_seqs_effective": self.max_num_seqs_effective,
                # Simulated hardware counters (clearly synthetic, NOT real GPU data)
                # vllm V1: removed swapping, avg_prompt_tokens, and arrival_rate_rps.
                # These are retained only as simulated metrics for diagnostic context.
                "gpu_util_percent": min(99.0, 40 + 3.5 * len(running_reqs)),
                "gpu_mem_used_mb": 40000 + int(cache_usage * 20000),
                "gpu_temp_c": 62.0 + 0.4 * len(running_reqs),
            }
            self.history.append(snapshot)
            if len(self.history) > self.history_max:
                self.history.pop(0)

    def _record_latency_observation(self, req: SimulatedRequest) -> None:
        """Record a completed request's TTFT/TPOT into the cumulative
        histograms. Called from tick() under self.lock, exactly once per
        request completion, using the same definitions as the snapshot
        P95 gauges:
            TTFT = first_token_at - queued_at
            TPOT = (finished_at - first_token_at) / generated_tokens
        Requests without a positive TTFT or a positive decode time (e.g.
        zero generated tokens) are excluded, matching the snapshot filters.
        """
        if req.ttft_seconds > 0:
            self.ttft_histogram.observe(req.ttft_seconds)
        if req.finished_at > req.first_token_at > 0 and req.generated_tokens > 0:
            gen_time = req.finished_at - req.first_token_at
            if gen_time > 0:
                self.tpot_histogram.observe(gen_time / req.generated_tokens)

    # ------------------------------------------------------------------
    # Prometheus exposition
    # ------------------------------------------------------------------
    def prometheus_metrics(self) -> str:
        with self.lock:
            if not self.history:
                latest = {
                    "num_requests_waiting": 0, "num_requests_running": 0,
                    "num_requests_swapped": 0, "gpu_cache_usage_perc": 0.0,
                    "num_preemptions_total": 0, "ttft_p95_seconds": 0.0,
                    "tpot_p95_seconds": 0.0, "avg_prompt_tokens": 0,
                    "arrival_rate_rps": 0.0, "gpu_util_percent": 0.0,
                    "gpu_mem_used_mb": 40000, "gpu_temp_c": 45.0,
                }
            else:
                latest = self.history[-1]

            lines = []
            model_label = '{model="llama-3-70b",engine_version="' + latest.get("engine_version", "v0.4.2") + '"}'

            def gauge(name, help_text, value):
                lines.append(f"# HELP {name} {help_text}")
                lines.append(f"# TYPE {name} gauge")
                lines.append(f"{name}{model_label} {value}")

            def histogram(name, help_text, hist):
                """Render a classic Prometheus histogram from cumulative
                state. Bucket, +Inf, count, and sum series all carry the
                same labels; all values are cumulative counters."""
                lines.append(f"# HELP {name} {help_text}")
                lines.append(f"# TYPE {name} histogram")
                for upper, count in zip(hist.buckets, hist.bucket_counts()):
                    lines.append(f'{name}_bucket{{le="{upper}",model="llama-3-70b",engine_version="{latest.get("engine_version", "v0.4.2")}"}} {count}')
                # +Inf bucket always equals the total observation count.
                lines.append(f'{name}_bucket{{le="+Inf",model="llama-3-70b",engine_version="{latest.get("engine_version", "v0.4.2")}"}} {hist.count}')
                lines.append(f'{name}_count{model_label} {hist.count}')
                lines.append(f'{name}_sum{model_label} {round(hist.sum, 6)}')

            histogram("vllm:time_to_first_token_seconds",
                      "Histogram of TTFT in seconds",
                      self.ttft_histogram)
            histogram("vllm:request_time_per_output_token_seconds",
                      "Histogram of TPOT in seconds",
                      self.tpot_histogram)

            gauge("vllm:num_requests_waiting", "Simulated requests queued waiting", latest["num_requests_waiting"])
            gauge("vllm:num_requests_running", "Simulated requests currently running", latest["num_requests_running"])
            gauge("simulated:num_requests_swapped", "Simulated requests swapped out (V1 removed swapping)", latest["num_requests_swapped"])
            gauge("vllm:kv_cache_usage_perc", "Simulated KV cache usage ratio (0-1)", round(latest["gpu_cache_usage_perc"], 4))
            lines.append(f"# HELP vllm:num_preemptions_total Simulated total request preemptions")
            lines.append(f"# TYPE vllm:num_preemptions_total counter")
            lines.append(f"vllm:num_preemptions_total{model_label} {latest['num_preemptions_total']}")

            lines.append(f"# HELP vllm:request_success_total Simulated total completed requests")
            lines.append(f"# TYPE vllm:request_success_total counter")
            lines.append(f"vllm:request_success_total{model_label} {self.total_completed}")
            gauge("vllm:time_to_first_token_seconds_p95", "Simulated P95 TTFT in seconds", round(latest["ttft_p95_seconds"], 4))
            gauge("vllm:request_time_per_output_token_seconds_p95", "Simulated P95 TPOT in seconds", round(latest["tpot_p95_seconds"], 4))
            gauge("simulated:avg_prompt_tokens", "Simulated average prompt token count (no vLLM V1 equivalent)", round(latest["avg_prompt_tokens"], 1))
            gauge("simulated:request_arrival_rate_rps", "Simulated request arrival rate (vLLM does not expose arrival telemetry)", round(latest["arrival_rate_rps"], 3))
            gauge("simulated:gpu_utilization_percent", "SIMULATED GPU utilization (not real hardware)", latest["gpu_util_percent"])
            gauge("simulated:gpu_memory_used_mb", "SIMULATED GPU memory used MB (not real hardware)", latest["gpu_mem_used_mb"])
            gauge("simulated:gpu_temperature_celsius", "SIMULATED GPU temperature (not real hardware)", latest["gpu_temp_c"])

            lines.append(f"fathom_simulator_engine_version_info{model_label} 1")
            return "\n".join(lines) + "\n"

    # ------------------------------------------------------------------
    # Evaluation ground truth endpoint (NOT exposed via Prometheus)
    # ------------------------------------------------------------------
    def eval_status(self) -> Dict:
        """Return evaluation ground truth. This endpoint is isolated from
        the Prometheus metrics and collector-accessible interfaces.
        The fault_type, expected_diagnosis, fault_id, and evaluation
        labels NEVER leak into Prometheus exposition.
        """
        with self.lock:
            return {
                "active_fault_id": self._active_fault_id,
                "active_fault_type": self._active_fault_type,
                "injected_at": self._fault_injected_at if self._fault_injected_at > 0 else None,
                "params": self._fault_params,
            }
