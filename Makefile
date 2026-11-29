# Airlock PoC: thin wrapper around Docker Compose. Needs only Docker (Go runs in a container).
# Every target is bounded by a timeout.

COMPOSE ?= docker compose
comma := ,
T ?= timeout

.PHONY: help up up-ldap reset-ldap up-oidc reset-oidc down logs ps test vet fmt e2e vendor reset creds publish publish-tag seed-catalogue unseed-catalogue

help:
	@echo "make up       build and start the stack (first run: a few minutes)"
	@echo "make up-ldap  the stack in LDAP mode with a simulated Active Directory (profile auth-sim)"
	@echo "make reset-ldap  re-provision only the simulated Active Directory, then up-ldap"
	@echo "make up-oidc  the stack in OIDC mode with a simulated IdP (Keycloak, profile auth-sim)"
	@echo "make reset-oidc  re-create only the simulated IdP, then up-oidc"
	@echo "make down     stop the stack (keeps data)"
	@echo "make logs     follow the logs for 60 s (LOGS_TIMEOUT=...)"
	@echo "make ps       show service health"
	@echo "make creds    print the demo credentials"
	@echo "make test     unit tests + go vet (in golang:1.27-alpine)"
	@echo "make e2e      end-to-end smoke test against the running stack"
	@echo "make vendor   go mod tidy + go mod vendor"
	@echo "make publish IMAGE=base VERSION=1.2   publish a newer sample image (moves latest)"
	@echo "make publish-tag IMAGE=base DEST=demo TAGS=2.1,latest [VERSION=..] [DESCRIPTION=..]   push extra tags (tag discovery)"
	@echo "make seed-catalogue    add ~50 sample images to the catalogue (make unseed-catalogue removes them)"
	@echo "make reset    stop and wipe ALL state (volumes, generated secrets)"

up:
	$(T) 1200 $(COMPOSE) up -d --build
	@$(COMPOSE) ps --format 'table {{.Service}}\t{{.Status}}'
	@echo; echo "Web: http://localhost:8080   SSH: ssh -p 2222 alice@localhost   Credentials: make creds"

# LDAP mode: Samba AD DC (auth-sim profile) + config/airlock.ldap.jsonc. `make up` switches the Core back to static only.
up-ldap:
	AIRLOCK_CONFIG_FILE=airlock.ldap.jsonc $(T) 1500 $(COMPOSE) --profile auth-sim up -d --build
	@$(COMPOSE) --profile auth-sim ps --format 'table {{.Service}}\t{{.Status}}'
	@echo; echo "LDAP mode. Directory users (password: .secrets/ad_user_password): dave.olsen, carol.jensen, erik.lund, mallory (disabled)"

# Re-provision only the simulated AD (new domain, new CA). The Core mounts the CA volume and reads it at start,
# so it is recreated too; sessions and other data are kept.
reset-ldap:
	$(T) 300 $(COMPOSE) --profile auth-sim rm -sf samba core
	-$(T) 60 docker volume rm airlock_samba-data airlock_samba-etc airlock_auth-sim-ca
	$(MAKE) up-ldap

# OIDC mode: Keycloak (auth-sim profile) + config/airlock.oidc.jsonc.
up-oidc:
	AIRLOCK_CONFIG_FILE=airlock.oidc.jsonc $(T) 1500 $(COMPOSE) --profile auth-sim up -d --build
	@$(COMPOSE) --profile auth-sim ps --format 'table {{.Service}}\t{{.Status}}'
	@echo; echo "OIDC mode. Keycloak users (password: .secrets/kc_user_password): olivia.oidc, nora.noacct. Admin console: http://localhost:8180"

reset-oidc:
	$(T) 300 $(COMPOSE) --profile auth-sim rm -sf keycloak keycloak-seed
	-$(T) 60 docker volume rm airlock_keycloak-data
	$(MAKE) up-oidc

down:
	$(T) 300 $(COMPOSE) --profile auth-sim down

logs:
	-$(T) $${LOGS_TIMEOUT:-60} $(COMPOSE) logs -f --tail=100

ps:
	$(T) 60 $(COMPOSE) ps --format 'table {{.Service}}\t{{.Status}}'

creds:
	@for u in admin alice bob; do printf '%-6s %s\n' "$$u" "$$(cat .secrets/$${u}_password 2>/dev/null || echo '(start the stack first)')"; done
	@printf 'AD users (make up-ldap): %s\n' "$$(cat .secrets/ad_user_password 2>/dev/null || echo '(start the stack first)')"
	@printf 'Keycloak users (make up-oidc): %s\n' "$$(cat .secrets/kc_user_password 2>/dev/null || echo '(start the stack first)')"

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

publish-tag:
	$(T) 600 $(COMPOSE) run --rm seed-images publish-tag $(IMAGE) $(DEST) $(TAGS) "$(or $(VERSION),$(firstword $(subst $(comma), ,$(TAGS))))" "$(DESCRIPTION)"

seed-catalogue:
	$(T) 900 python3 scripts/seed_catalogue.py

unseed-catalogue:
	$(T) 300 python3 scripts/seed_catalogue.py --remove

reset:
	$(T) 300 $(COMPOSE) --profile auth-sim down -v --remove-orphans
	find .secrets -mindepth 1 ! -name .gitkeep -delete
	@echo "All Airlock state wiped. 'make up' starts from scratch."
