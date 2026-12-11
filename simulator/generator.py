"""
Fathom Workload Generator — Synthetic Request Traffic Generator

Generates realistic Poisson-distributed inference request arrivals to
exercise the simulated engine's queueing, batching, and cache dynamics.
"""

import random
import threading
import time

from engine import SimulatedInferenceEngine


class WorkloadGenerator(threading.Thread):
    """Background thread submitting requests at a target arrival rate."""

    def __init__(self, engine: SimulatedInferenceEngine, base_rps: float = 3.0):
        super().__init__(daemon=True)
        self.engine = engine
        self.base_rps = base_rps
        self.running = True

    def run(self):
        while self.running:
            # Poisson arrival: sleep exponentially distributed inter-arrival times
            rps = max(0.1, self.base_rps)
            sleep_time = random.expovariate(rps)
            time.sleep(sleep_time)

            # Healthy workload mix: moderate prompts, varied output lengths
            prompt_tokens = random.randint(150, 600)
            max_output_tokens = random.randint(60, 250)
            self.engine.submit_request(prompt_tokens, max_output_tokens)
