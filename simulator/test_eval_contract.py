"""Tests for the simulator's evaluation ground-truth contract.

Covers the fault_id echo requirement:
  1. POST /faults/{type} responses include a fault_id equal to the
     engine-generated active fault ID (the same value GET /eval/status
     reports as active_fault_id).
  2. POST /faults/reset returns fault_id "" and clears the active fault.
  3. GET /eval/status field names match the trial runner's expectations.

The route functions are called directly (the test deps include no httpx
/TestClient). Importing `main` starts its daemon background threads
(simulation loop + workload generator); they are harmless for these tests.
"""

import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import main  # noqa: E402


def test_fault_injection_echoes_generated_fault_id():
    """inject_fault must return the engine's active fault ID."""
    resp = main.inject_fault("queue_spike", {"queue_factor": 4.0})
    assert resp["fault_id"] != ""
    assert resp["fault_id"].startswith("fault-")

    status = main.engine.eval_status()
    assert status["active_fault_id"] == resp["fault_id"]
    assert status["active_fault_type"] == "queue_spike"
    assert status["injected_at"] is not None
    assert status["params"]["queue_factor"] == 4.0


def test_fault_id_changes_between_injections():
    """Re-injection updates the active fault ID to the newest one."""
    first = main.inject_fault("kv_exhaustion")["fault_id"]
    assert first != ""
    main.inject_fault("kv_exhaustion")
    second = main.inject_fault("kv_exhaustion")["fault_id"]
    # The newest injection owns the ground-truth state.
    assert main.engine.eval_status()["active_fault_id"] == second


def test_reset_clears_fault_id():
    """reset must report fault_id "" and clear ground-truth state."""
    main.inject_fault("prompt_burst")
    resp = main.inject_fault("reset", None)
    assert resp["fault_id"] == ""

    status = main.engine.eval_status()
    assert status["active_fault_id"] == ""
    assert status["active_fault_type"] == ""
    assert status["injected_at"] is None


def test_eval_status_field_names():
    """GET /eval/status must expose the fields the trial runner parses."""
    main.inject_fault("config_regression", {"engine_version": "v0.5.0"})
    status = main.engine.eval_status()
    # Exact field-name contract for the Go runner's EvalStatusResponse.
    assert set(status.keys()) == {
        "active_fault_id", "active_fault_type", "injected_at", "params"
    }


def test_inject_fault_rejects_unknown_type():
    import pytest
    from fastapi import HTTPException

    with pytest.raises(HTTPException) as excinfo:
        main.inject_fault("not_a_fault")
    assert excinfo.value.status_code == 404
