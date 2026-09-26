# auth-service — developer commands. Run `make` for the list.

SERVICE := auth-service

IMAGE     ?= inventory/$(SERVICE)
TAG       ?= dev
HOST_PORT ?= 8082

# Shared with the other services; created on demand.
NETWORK ?= inventory-net

# This service has no database of its own; it depends on user-service.
USER_SERVICE_CONTAINER ?= user-service
USER_SERVICE_HOST_PORT ?= 8081

# From the host user-service is on a published port; inside the network it is
# reachable by container name.
USER_URL_HOST      := http://localhost:$(USER_SERVICE_HOST_PORT)
USER_URL_CONTAINER := http://$(USER_SERVICE_CONTAINER):8080

# Dev-only secret. HS256 needs at least 32 bytes; the real one comes from a
# Kubernetes Secret, and later from Vault.
JWT_SECRET ?= dev-only-secret-change-me-32-bytes!!

BASE_URL ?= http://localhost:$(HOST_PORT)

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@echo "$(SERVICE) — make targets"
	@echo
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'
	@echo
	@echo "Needs user-service running first:"
	@echo "  (cd ../user-service && make up)"
	@echo "  make up && make smoke"

# --- Go -----------------------------------------------------------------------

.PHONY: build
build: ## Compile the binary into bin/
	go build -o bin/$(SERVICE) ./cmd/server

.PHONY: test
test: ## Run unit tests
	go test ./...

.PHONY: test-race
test-race: ## Run unit tests under the race detector
	go test -race -count=1 ./...

.PHONY: cover
cover: ## Run tests and open the coverage report
	go test -coverprofile=coverage.out ./...
	@go tool cover -func=coverage.out | tail -1
	go tool cover -html=coverage.out

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: fmt
fmt: ## Format the code
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is unformatted (use in CI)
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "unformatted files:"; echo "$$unformatted"; exit 1; \
	fi

.PHONY: tidy
tidy: ## Tidy go.mod / go.sum
	go mod tidy

.PHONY: check
check: fmt-check vet test ## Everything CI would run

# --- Run ----------------------------------------------------------------------

.PHONY: net
net: ## Create the container network if it does not exist
	@docker network inspect $(NETWORK) >/dev/null 2>&1 || docker network create $(NETWORK)

.PHONY: run
run: ## Run on the host with `go run` (needs user-service on $(USER_SERVICE_HOST_PORT))
	USER_SERVICE_BASE_URL="$(USER_URL_HOST)" \
	JWT_SECRET="$(JWT_SECRET)" \
	HTTP_ADDR=":$(HOST_PORT)" \
	LOG_LEVEL=debug \
	go run ./cmd/server

# --- Docker -------------------------------------------------------------------

.PHONY: docker-build
docker-build: ## Build the container image
	docker build -t $(IMAGE):$(TAG) .

.PHONY: docker-run
docker-run: net ## Run the image (needs: user-service up, make docker-build)
	-docker rm -f $(SERVICE) 2>/dev/null
	docker run -d \
		--name $(SERVICE) \
		--network $(NETWORK) \
		-e USER_SERVICE_BASE_URL="$(USER_URL_CONTAINER)" \
		-e JWT_SECRET="$(JWT_SECRET)" \
		-e HTTP_ADDR=":8080" \
		-e LOG_LEVEL=info \
		-p $(HOST_PORT):8080 \
		$(IMAGE):$(TAG)
	@printf "waiting for $(SERVICE)"
	@for i in $$(seq 1 30); do \
		if curl -fsS $(BASE_URL)/readyz >/dev/null 2>&1; then echo " ready"; exit 0; fi; \
		printf "."; sleep 1; \
	done; \
	echo " not ready — check: make docker-logs"; exit 1

.PHONY: docker-logs
docker-logs: ## Follow the container logs
	docker logs -f $(SERVICE)

.PHONY: docker-stop
docker-stop: ## Stop and remove the service container
	-docker rm -f $(SERVICE)

.PHONY: docker-size
docker-size: ## Show the image size
	@docker images $(IMAGE):$(TAG) --format '{{.Repository}}:{{.Tag}}  {{.Size}}'

.PHONY: up
up: docker-build docker-run ## Image + container, ready to curl
	@echo "$(SERVICE) is listening on $(BASE_URL)"

.PHONY: down
down: docker-stop ## Tear down the service container

# --- Smoke test ---------------------------------------------------------------

.PHONY: smoke
smoke: ## Exercise the API end to end
	@bash scripts/smoke.sh $(BASE_URL)

.PHONY: clean
clean: ## Remove build artefacts
	rm -rf bin coverage.out
