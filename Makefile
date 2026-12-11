# Fathom — common development commands

.PHONY: build run test vet compose-up compose-down compose-logs scenario-a scenario-b scenario-c

build:
	go build -o bin/fathom ./cmd/fathom

run:
	go run ./cmd/fathom

test:
	go test ./...

vet:
	go vet ./...

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down

compose-logs:
	docker compose logs -f

# Scenario A: queue saturation. The simulator applies a one-shot burst plus a
# sustained elevated-arrival phase so backlog persists through the window —
# a single burst gets absorbed too fast for window-mean statistics.
scenario-a:
	curl -s -X POST http://localhost:8000/faults/queue_spike -H 'Content-Type: application/json' -d '{"surge_requests": 40, "sustain_rps": 15.0, "sustain_seconds": 180}'

# Scenario B: KV cache exhaustion
scenario-b:
	curl -s -X POST http://localhost:8000/faults/kv_exhaustion -H 'Content-Type: application/json' -d '{"long_context_requests": 14, "sustain_rps": 0.5, "sustain_seconds": 180}'

# Scenario C: config regression
scenario-c:
	curl -s -X POST http://localhost:8000/faults/config_regression -H 'Content-Type: application/json' -d '{}'

# Reset simulator to healthy baseline
scenario-reset:
	curl -s -X POST http://localhost:8000/faults/reset -H 'Content-Type: application/json' -d '{}'
