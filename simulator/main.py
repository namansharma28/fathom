"""
Fathom Inference Simulator — FastAPI Application

Exposes:
  - GET  /metrics          : Prometheus exposition of simulated vLLM telemetry
  - POST /faults/{type}    : Fault injection endpoints (queue_spike, kv_exhaustion, config_regression, prompt_burst, reset)
  - GET  /health           : Simulator health check

All telemetry emitted by this service is SIMULATED and clearly labeled.
This is a development and validation environment, NOT real GPU hardware.
"""

import threading
import time
from typing import Optional

from fastapi import FastAPI, HTTPException
from fastapi.responses import PlainTextResponse

from engine import SimulatedInferenceEngine
from generator import WorkloadGenerator

app = FastAPI(title="Fathom Inference Simulator", version="0.1.0")

# Simulated engine configuration (vLLM-equivalent parameters).
# Sized so the healthy steady state is genuinely healthy: queue ~0, KV cache
# ~10-15%, no swapping. Faults then stand out against a quiet baseline.
# Capacity math: 32 seqs * ~530 tokens avg / 16-token blocks ≈ 1060 blocks
# in the worst full batch — 2000 blocks leaves real headroom.
ENGINE_CONFIG = {
    "max_num_seqs": 32,            # Max concurrent running requests
    "total_kv_blocks": 2000,       # KV cache blocks (16 tokens per block)
    "block_size_tokens": 16,
    "max_model_len": 8192,
    "gpu_memory_utilization": 0.90,
    "engine_version": "v0.4.2",
}

engine = SimulatedInferenceEngine(ENGINE_CONFIG)
workload = WorkloadGenerator(engine, base_rps=1.5)


def simulation_loop():
    """Background thread ticking the engine ~1x per second."""
    while True:
        engine.tick()
        time.sleep(0.05)


threading.Thread(target=simulation_loop, daemon=True).start()
workload.start()


@app.get("/health")
def health():
    return {
        "status": "healthy",
        "service": "fathom-inference-simulator",
        "simulated": True,
        "engine_version": engine.engine_version,
    }


@app.get("/metrics", response_class=PlainTextResponse)
def metrics():
    return engine.prometheus_metrics()


VALID_FAULTS = {"queue_spike", "kv_exhaustion", "config_regression", "prompt_burst", "reset",
                "combined_kv_queue", "partial_kv_preemption"}


@app.post("/faults/{fault_type}")
def inject_fault(fault_type: str, body: Optional[dict] = None):
    if fault_type not in VALID_FAULTS:
        raise HTTPException(status_code=404, detail=f"Unknown fault type. Valid: {sorted(VALID_FAULTS)}")

    params = body or {}
    engine.set_fault({"type": fault_type, **params})
    return {
        "status": "injected",
        "fault_type": fault_type,
        "params": params,
        # Echo the engine-generated fault ID so the trial runner can verify
        # against GET /eval/status after injection. "" for reset.
        "fault_id": engine._active_fault_id,
        "note": "Fault is SIMULATED. Telemetry from this endpoint is not real GPU data.",
    }


@app.get("/eval/status")
def eval_status():
    """Evaluation ground truth endpoint.

    This endpoint is ISOLATED from the Prometheus metrics endpoint and
    all collector-accessible interfaces. It provides ground truth for
    evaluation purposes ONLY and never leaks fault_type, expected_diagnosis,
    fault_id, or evaluation labels into Prometheus exposition.

    Returns:
        JSON with active_fault_id, active_fault_type, injected_at, params
    """
    return engine.eval_status()


@app.get("/version")
def version():
    return {"version": "0.1.0", "simulated": True}
