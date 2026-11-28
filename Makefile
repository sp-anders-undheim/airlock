# Airlock PoC: thin wrapper around Docker Compose. Needs only Docker (Go runs in a container).
# Every target is bounded by a timeout.

COMPOSE ?= docker compose
T ?= timeout

.PHONY: help up down logs ps test vet fmt e2e vendor reset creds publish

help:
	@echo "make up       build and start the stack (first run: a few minutes)"
	@echo "make down     stop the stack (keeps data)"
	@echo "make logs     follow the logs for 60 s (LOGS_TIMEOUT=...)"
	@echo "make ps       show service health"
	@echo "make creds    print the demo credentials"
	@echo "make test     unit tests + go vet (in golang:1.27-alpine)"
	@echo "make e2e      end-to-end smoke test against the running stack"
	@echo "make vendor   go mod tidy + go mod vendor"
	@echo "make publish IMAGE=base VERSION=1.2   publish a newer sample image (moves latest)"
	@echo "make reset    stop and wipe ALL state (volumes, generated secrets)"

up:
	$(T) 1200 $(COMPOSE) up -d --build
	@$(COMPOSE) ps --format 'table {{.Service}}\t{{.Status}}'
	@echo; echo "Web: http://localhost:8080   SSH: ssh -p 2222 alice@localhost   Credentials: make creds"

down:
	$(T) 300 $(COMPOSE) down

logs:
	-$(T) $${LOGS_TIMEOUT:-60} $(COMPOSE) logs -f --tail=100

ps:
	$(T) 60 $(COMPOSE) ps --format 'table {{.Service}}\t{{.Status}}'

creds:
	@for u in admin alice bob; do printf '%-6s %s\n' "$$u" "$$(cat .secrets/$${u}_password 2>/dev/null || echo '(start the stack first)')"; done

test:
	GO_TIMEOUT=600 scripts/go.sh vet ./...
	GO_TIMEOUT=600 scripts/go.sh test ./...

fmt:
	GO_TIMEOUT=120 scripts/go.sh fmt ./...

e2e:
	E2E_TIMEOUT=1200 scripts/e2e.sh

vendor:
	GOFLAGS=-mod=mod GO_TIMEOUT=300 scripts/go.sh mod tidy
	GOFLAGS=-mod=mod GO_TIMEOUT=300 scripts/go.sh mod vendor

publish:
	$(T) 600 $(COMPOSE) run --rm seed-images publish $(IMAGE) $(VERSION)

reset:
	$(T) 300 $(COMPOSE) down -v --remove-orphans
	find .secrets -mindepth 1 ! -name .gitkeep -delete
	@echo "All Airlock state wiped. 'make up' starts from scratch."
