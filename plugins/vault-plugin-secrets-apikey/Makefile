# vault-plugin-secrets-apikey — developer commands. Run `make` for the list.

PLUGIN  := vault-plugin-secrets-apikey
IMAGE   ?= inventory/vault-with-apikey
TAG     ?= dev
CLUSTER ?= inventory

VAULT_NAMESPACE ?= vault
VAULT_POD       ?= vault-0

# Runs the Vault CLI inside the server pod: the image ships it, so nothing has to
# be installed on the host.
VAULT := kubectl -n $(VAULT_NAMESPACE) exec -i $(VAULT_POD) -- sh -c 'VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@echo "$(PLUGIN) — make targets"
	@echo
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'
	@echo
	@echo "Typical loop:"
	@echo "  make test        # no Vault needed"
	@echo "  make deploy      # image + reload + bootstrap"
	@echo "  make demo        # issue, renew and revoke a key"

.PHONY: build
build: ## Compile the plugin for this machine
	go build -o bin/$(PLUGIN) .

.PHONY: test
test: ## Run the backend tests (in-memory, no Vault server)
	go test ./...

.PHONY: test-race
test-race: ## Run the tests under the race detector
	go test -race -count=1 ./...

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: fmt
fmt: ## Format the code
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is unformatted
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then echo "unformatted files:"; echo "$$unformatted"; exit 1; fi

.PHONY: check
check: fmt-check vet test ## Everything CI would run

.PHONY: image
image: ## Build a Vault image with the plugin baked in
	docker build -t $(IMAGE):$(TAG) .

.PHONY: load
load: image ## Load that image into the kind cluster
	kind load docker-image $(IMAGE):$(TAG) --name $(CLUSTER)

.PHONY: reload
reload: load ## Restart Vault so it picks up the new plugin binary
	@# The Vault chart uses updateStrategy: OnDelete, so the pod has to be removed
	@# by hand. In dev mode this also wipes Vault's in-memory state, which is why
	@# bootstrap.sh runs afterwards.
	kubectl -n $(VAULT_NAMESPACE) delete pod $(VAULT_POD) --wait=false
	@sleep 5
	kubectl -n $(VAULT_NAMESPACE) wait --for=condition=ready pod/$(VAULT_POD) --timeout=180s

.PHONY: deploy
deploy: reload ## Build, load, restart Vault and reconfigure it
	../../deploy/vault/bootstrap.sh

.PHONY: plugins
plugins: ## List the secrets plugins Vault knows about
	@$(VAULT) vault plugin list secret'

.PHONY: demo
demo: ## Issue a key, renew its lease, then revoke it
	@echo "--- role ---"
	@$(VAULT) vault read apikey/roles/inventory-reader'
	@echo "--- issue ---"
	@$(VAULT) vault read apikey/creds/inventory-reader'
	@echo "--- active leases ---"
	@$(VAULT) vault list sys/leases/lookup/apikey/creds/inventory-reader'

.PHONY: logs
logs: ## Follow the Vault log, where the plugin's own lines appear
	kubectl -n $(VAULT_NAMESPACE) logs -f $(VAULT_POD)

.PHONY: clean
clean: ## Remove build artefacts
	rm -rf bin
