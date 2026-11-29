# Airlock dev environment on kind (stage E). Needs Docker, kind, kubectl, helm and the host volume group from
# work item 09 (scripts/dev/host-storage.sh up). Go runs in a container. Every target is bounded by a timeout.

comma := ,
T ?= timeout
KIND := scripts/dev/kind.sh
KUBECTL := kubectl --context kind-airlock

.PHONY: help host-check host-storage up up-ldap reset-ldap up-oidc reset-oidc down logs ps test vet fmt helm-check e2e vendor reset creds config publish publish-tag seed-images seed-catalogue unseed-catalogue

help:
	@echo "make up       kind cluster + TopoLVM + dev tools + Airlock chart (first run: ~10 minutes)"
	@echo "make up-ldap  the same in LDAP mode with a simulated Active Directory (Samba AD in kind)"
	@echo "make reset-ldap  re-provision only the simulated Active Directory, then up-ldap"
	@echo "make up-oidc  the same in OIDC mode with a simulated IdP (Keycloak in kind, http://localhost:8180)"
	@echo "make reset-oidc  re-create only the simulated IdP, then up-oidc"
	@echo "make down     delete the kind cluster (homes, database and registry are gone; .secrets stays)"
	@echo "make logs     follow the Airlock logs for 60 s (LOGS_TIMEOUT=...)"
	@echo "make ps       show the pods"
	@echo "make creds    print the demo credentials"
	@echo "make config   push config/*.jsonc to the cluster (the Core hot-reloads within ~1 minute)"
	@echo "make test     unit tests + go vet (in golang:1.27-alpine) + helm lint/template"
	@echo "make e2e      end-to-end smoke test against the running cluster"
	@echo "make vendor   go mod tidy + go mod vendor"
	@echo "make publish IMAGE=base VERSION=1.2   publish a newer sample image (moves latest)"
	@echo "make publish-tag IMAGE=base DEST=demo TAGS=2.1,latest [VERSION=..] [DESCRIPTION=..]   push extra tags (tag discovery)"
	@echo "make seed-catalogue    add ~50 sample images to the catalogue (make unseed-catalogue removes them)"
	@echo "make host-check        check the host prerequisites (work item 09)"
	@echo "make reset    delete the cluster and wipe ALL local state (.secrets, .dev: dev CA, generated files)"

host-check:
	$(T) 120 $(KIND) check

host-storage:
	$(T) 300 scripts/dev/host-storage.sh up

up:
	$(T) 1800 $(KIND) up default
	@echo; echo "Web: http://localhost:8080   SSH: ssh -p 2222 alice@localhost   Credentials: make creds"

up-ldap:
	$(T) 2400 $(KIND) up ldap
	@echo; echo "LDAP mode. Directory users (password: .secrets/ad_user_password): dave.olsen, carol.jensen, erik.lund, mallory (disabled)"

# Re-provision only the simulated AD (new domain); the Core restarts with the chart upgrade.
reset-ldap:
	-$(T) 120 $(KUBECTL) -n airlock-dev delete deploy/samba pvc/samba-data --wait=true
	$(MAKE) up-ldap

up-oidc:
	$(T) 2400 $(KIND) up oidc
	@echo; echo "OIDC mode. Keycloak users (password: .secrets/kc_user_password): olivia.oidc, nora.noacct. Admin console: http://localhost:8180"

reset-oidc:
	-$(T) 120 $(KUBECTL) -n airlock-dev delete deploy/keycloak pvc/keycloak-data --wait=true
	$(MAKE) up-oidc

down:
	$(T) 300 $(KIND) down

logs:
	-$(T) $$(( $${LOGS_TIMEOUT:-60} + 10 )) $(KIND) logs $${LOGS_TIMEOUT:-60}

ps:
	$(T) 60 $(KIND) status

config:
	$(T) 60 $(KIND) config

creds:
	@for u in admin alice bob; do printf '%-6s %s\n' "$$u" "$$(cat .secrets/$${u}_password 2>/dev/null || echo '(run make up first)')"; done
	@printf 'AD users (make up-ldap): %s\n' "$$(cat .secrets/ad_user_password 2>/dev/null || echo '(run make up first)')"
	@printf 'Keycloak users (make up-oidc): %s\n' "$$(cat .secrets/kc_user_password 2>/dev/null || echo '(run make up first)')"

test: helm-check
	GO_TIMEOUT=600 scripts/go.sh vet ./...
	GO_TIMEOUT=600 scripts/go.sh test ./...

helm-check:
	$(T) 120 helm lint deploy/helm/airlock -f deploy/dev/values-dev.yaml
	$(T) 120 helm template airlock deploy/helm/airlock -n airlock -f deploy/dev/values-dev.yaml > /dev/null
	$(T) 120 helm template airlock deploy/helm/airlock -n airlock --set secrets.existingSecret=s \
	  --set sshGateway.hostKey.existingSecret=k --set database.host=db --set-json 'config={"server":{"name":"x"}}' \
	  --set global.imageRegistry=registry.example.com/airlock --set rbac.clusterRead=true --set webGateway.ingress.enabled=true \
	  --set webGateway.ingress.host=airlock.example.com --set sshGateway.replicas=2 > /dev/null

fmt:
	GO_TIMEOUT=120 scripts/go.sh fmt ./...

e2e:
	E2E_TIMEOUT=1800 scripts/e2e.sh

vendor:
	GOFLAGS=-mod=mod GO_TIMEOUT=300 scripts/go.sh mod tidy
	GOFLAGS=-mod=mod GO_TIMEOUT=300 scripts/go.sh mod vendor

publish:
	$(T) 600 $(KIND) publish $(IMAGE) $(VERSION)

publish-tag:
	$(T) 600 $(KIND) publish-tag $(IMAGE) $(DEST) $(TAGS) "$(or $(VERSION),$(firstword $(subst $(comma), ,$(TAGS))))" "$(DESCRIPTION)"

seed-images:
	$(T) 900 $(KIND) seed

seed-catalogue:
	$(T) 900 python3 scripts/seed_catalogue.py

unseed-catalogue:
	$(T) 300 python3 scripts/seed_catalogue.py --remove

reset:
	$(T) 300 $(KIND) down
	find .secrets -mindepth 1 ! -name .gitkeep -delete
	rm -rf .dev
	@echo "All Airlock state wiped. 'make up' starts from scratch."
