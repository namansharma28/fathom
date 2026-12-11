"""
Fathom Inference Simulator — Simulated vLLM Engine State

Simulates a production LLM inference engine (vLLM-style PagedAttention)
running on CPU. Models queueing, prefill/decode phases, KV cache block
allocation, request preemption, and GPU utilization counters.

All values generated here are SIMULATED telemetry, clearly labeled as such.
"""

import random
import threading
import time
from dataclasses import dataclass, field
from typing import Dict, List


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


class SimulatedInferenceEngine:
    """
    Simulates a vLLM continuous-batching inference engine.

    State machine per request:
        queued -> prefill (prompt processing, compute-bound)
               -> decoding (token-by-token, memory-bound)
               -> done

    KV cache: fixed number of blocks; each request consumes blocks
    proportional to total tokens (prompt + generated). When cache is
    full, requests get preempted (re-queued), matching vLLM behavior.
    """

    def __init__(self, config: Dict):
        self.config = config
        self.lock = threading.Lock()

        # Engine capacity configuration (vLLM-equivalent parameters)
        self.max_num_seqs = config.get("max_num_seqs", 16)
        self.total_kv_blocks = config.get("total_kv_blocks", 400)
        self.block_size_tokens = config.get("block_size_tokens", 16)
        self.max_model_len = config.get("max_model_len", 4096)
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

        # Rolling telemetry history (last N seconds of observations)
        self.history: List[Dict] = []
        self.history_max = 600  # ~10 min at 1s resolution

    # ------------------------------------------------------------------
    # Request admission
    # ------------------------------------------------------------------
    def submit_request(self, prompt_tokens: int, max_output_tokens: int) -> int:
        with self.lock:
            req = SimulatedRequest(
                request_id=self.next_request_id,
                prompt_tokens=prompt_tokens,
                max_output_tokens=max_output_tokens,
            )
            self.next_request_id += 1
            self.waiting.append(req)
            return req.request_id

    # ------------------------------------------------------------------
    # Fault injection controls
    # ------------------------------------------------------------------
    def set_fault(self, fault: Dict):
        with self.lock:
            fault_type = fault.get("type")

            if fault_type == "queue_spike":
                # Scenario A: surge of concurrent requests saturating max_num_seqs
                surge = fault.get("surge_requests", 60)
                for _ in range(surge):
                    req = SimulatedRequest(
                        request_id=self.next_request_id,
                        prompt_tokens=random.randint(180, 400),
                        max_output_tokens=random.randint(80, 200),
                    )
                    self.next_request_id += 1
                    self.waiting.append(req)

            elif fault_type == "prompt_burst":
                # Alternative explanation test: large prompts, normal concurrency
                burst = fault.get("count", 8)
                for _ in range(burst):
                    req = SimulatedRequest(
                        request_id=self.next_request_id,
                        prompt_tokens=random.randint(6000, 9000),
                        max_output_tokens=random.randint(64, 128),
                    )
                    self.next_request_id += 1
                    self.waiting.append(req)

            elif fault_type == "kv_exhaustion":
                # Scenario B: long-context workload pressure on KV cache
                count = fault.get("long_context_requests", 14)
                for _ in range(count):
                    req = SimulatedRequest(
                        request_id=self.next_request_id,
                        prompt_tokens=random.randint(3000, 5000),
                        max_output_tokens=random.randint(400, 700),
                    )
                    self.next_request_id += 1
                    self.waiting.append(req)

            elif fault_type == "config_regression":
                # Scenario C: deployment halves concurrency + slows decode
                self.max_num_seqs_effective = max(2, self.max_num_seqs // 2)
                self.engine_version = "v0.4.3-regressed"

            elif fault_type == "reset":
                self.max_num_seqs_effective = self.max_num_seqs
                self.engine_version = "v0.4.2"
                self.waiting.clear()
                self.running.clear()
                self.swapped.clear()

    # ------------------------------------------------------------------
    # Simulation tick (called ~1x per second by the background loop)
    # ------------------------------------------------------------------
    def tick(self):
        with self.lock:
            now = time.time()
            block_size = self.block_size_tokens

            # ---- 1. Admission: waiting -> running (respect max_num_seqs) ----
            while self.waiting and len(self.running) + len(self.swapped) < self.max_num_seqs_effective:
                req = self.waiting.pop(0)
                req.state = "prefill"
                req.prefill_started_at = now
                self.running.append(req)

            # ---- 2. Swap-in preempted requests if capacity allows ----
            while self.swapped and len(self.running) < self.max_num_seqs_effective:
                req = self.swapped.pop(0)
                req.state = "decoding"
                self.running.append(req)

            # ---- 3. Compute KV cache usage of running+swapped requests ----
            total_tokens_cached = 0
            for req in self.running + self.swapped:
                total_tokens_cached += req.prompt_tokens + req.generated_tokens
            used_blocks = -(-total_tokens_cached // block_size)  # ceil div
            cache_usage = min(1.0, used_blocks / self.total_kv_blocks)

            # ---- 4. Preempt / swap-out when KV cache is over capacity ----
            if cache_usage > 0.95 and self.swapped:
                # Cache pressure: force preemption of a swapped-in request
                victim = self.running.pop()
                victim.state = "queued"
                victim.preempted = True
                self.total_preemptions += 1
                self.swapped.append(victim)
            elif cache_usage > 0.98 and self.running:
                victim = self.running.pop()
                victim.state = "queued"
                victim.preempted = True
                self.total_preemptions += 1
                self.swapped.append(victim)

            # ---- 5. Progress each running request ----
            arrival_count = len(self.running)
            for req in list(self.running):
                if req.state == "prefill":
                    # Prefill: compute-bound. Duration scales with prompt size
                    # and degrades slightly with batch contention.
                    prefill_base = 0.004 * req.prompt_tokens  # 4ms per 1000 tokens
                    contention = 1.0 + 0.05 * max(0, arrival_count - 8)
                    if (now - req.prefill_started_at) >= prefill_base * contention / 1000.0:
                        req.state = "decoding"
                        req.first_token_at = now
                        req.ttft_seconds = now - req.queued_at
                elif req.state == "decoding":
                    # Decode: memory-bandwidth bound. ITL degrades with batch
                    # size (compute contention) and cache pressure.
                    itl_base = 0.022  # 22ms per token healthy
                    batch_penalty = 1.0 + 0.012 * max(0, arrival_count - 8)
                    if req.preempted:
                        batch_penalty *= 1.8
                    # Tick progress: fractional token accumulation
                    req._itl_accum = getattr(req, "_itl_accum", 0.0) + (itl_base * batch_penalty)
                    while req._itl_accum >= 0.05:  # tick resolution 50ms
                        req._itl_accum -= 0.05
                        req.generated_tokens += 1

                    if req.generated_tokens >= req.max_output_tokens:
                        req.state = "done"
                        req.finished_at = now
                        self.running.remove(req)
                        self.completed.append(req)
                        # Keep last 500 completed for metrics
                        if len(self.completed) > 500:
                            self.completed.pop(0)

            # ---- 6. Record telemetry snapshot ----
            running_reqs = [r for r in self.running if r.state in ("prefill", "decoding")]
            waiting_count = len(self.waiting)
            swapped_count = len(self.swapped)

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

            arrival_rate = 0.0
            if len(self.completed) > 1:
                first_ts = min(r.queued_at for r in self.completed)
                last_ts = max(r.queued_at for r in self.completed)
                if last_ts > first_ts:
                    arrival_rate = len(self.completed) / (last_ts - first_ts)

            snapshot = {
                "ts": now,
                "num_requests_waiting": waiting_count,
                "num_requests_running": len(running_reqs),
                "num_requests_swapped": swapped_count,
                "gpu_cache_usage_perc": cache_usage,
                "num_preemptions_total": self.total_preemptions,
                "ttft_p95_seconds": ttft_p95,
                "tpot_p95_seconds": tpot_p95,
                "avg_prompt_tokens": avg_prompt_tokens,
                "arrival_rate_rps": arrival_rate,
                "engine_version": self.engine_version,
                "max_num_seqs_effective": self.max_num_seqs_effective,
                # Simulated hardware counters (clearly synthetic, NOT real GPU data)
                "gpu_util_percent": min(99.0, 40 + 3.5 * len(running_reqs)),
                "gpu_mem_used_mb": 40000 + int(cache_usage * 20000),
                "gpu_temp_c": 62.0 + 0.4 * len(running_reqs),
            }
            self.history.append(snapshot)
            if len(self.history) > self.history_max:
                self.history.pop(0)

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

            gauge("vllm:num_requests_waiting", "Simulated requests queued waiting", latest["num_requests_waiting"])
            gauge("vllm:num_requests_running", "Simulated requests currently running", latest["num_requests_running"])
            gauge("vllm:num_requests_swapped", "Simulated requests swapped out", latest["num_requests_swapped"])
            gauge("vllm:gpu_cache_usage_perc", "Simulated KV cache usage ratio (0-1)", round(latest["gpu_cache_usage_perc"], 4))
            gauge("vllm:num_preemptions_total", "Simulated total request preemptions", latest["num_preemptions_total"])
            gauge("vllm:time_to_first_token_seconds_p95", "Simulated P95 TTFT in seconds", round(latest["ttft_p95_seconds"], 4))
            gauge("vllm:time_per_output_token_seconds_p95", "Simulated P95 TPOT in seconds", round(latest["tpot_p95_seconds"], 4))
            gauge("vllm:avg_prompt_tokens", "Simulated average prompt token count", round(latest["avg_prompt_tokens"], 1))
            gauge("vllm:request_arrival_rate_rps", "Simulated request arrival rate", round(latest["arrival_rate_rps"], 3))
            gauge("simulated:gpu_utilization_percent", "SIMULATED GPU utilization (not real hardware)", latest["gpu_util_percent"])
            gauge("simulated:gpu_memory_used_mb", "SIMULATED GPU memory used MB (not real hardware)", latest["gpu_mem_used_mb"])
            gauge("simulated:gpu_temperature_celsius", "SIMULATED GPU temperature (not real hardware)", latest["gpu_temp_c"])

            lines.append(f"fathom_simulator_engine_version_info{model_label} 1")
            return "\n".join(lines) + "\n"
