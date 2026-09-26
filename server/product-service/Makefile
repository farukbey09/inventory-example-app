# product-service — developer commands. Run `make` for the list.

SERVICE := product-service

IMAGE     ?= inventory/$(SERVICE)
TAG       ?= dev
HOST_PORT ?= 8083

# Shared with the other services; created on demand.
NETWORK ?= inventory-net

PG_CONTAINER ?= inventory-postgres
PG_IMAGE     ?= postgres:17-alpine
PG_USER      ?= inventory
PG_PASSWORD  ?= secret
PG_DB        ?= products
PG_HOST_PORT ?= 55432

# From the host the port is published on localhost; from inside the container
# network Postgres is reachable by container name.
DSN_HOST      := postgres://$(PG_USER):$(PG_PASSWORD)@localhost:$(PG_HOST_PORT)/$(PG_DB)?sslmode=disable
DSN_CONTAINER := postgres://$(PG_USER):$(PG_PASSWORD)@$(PG_CONTAINER):5432/$(PG_DB)?sslmode=disable

# Must match auth-service's secret: this service verifies the tokens it mints.
JWT_SECRET ?= dev-only-secret-change-me-32-bytes!!

# The smoke test needs a real token, so it signs in through auth-service.
AUTH_URL ?= http://localhost:8082

BASE_URL ?= http://localhost:$(HOST_PORT)

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@echo "$(SERVICE) — make targets"
	@echo
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'
	@echo
	@echo "The smoke test needs user-service and auth-service running:"
	@echo "  (cd ../user-service && make up) && (cd ../auth-service && make up)"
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

# --- Database -----------------------------------------------------------------

.PHONY: net
net: ## Create the container network if it does not exist
	@docker network inspect $(NETWORK) >/dev/null 2>&1 || docker network create $(NETWORK)

.PHONY: db-up
db-up: net ## Start PostgreSQL and create this service's database
	@docker inspect $(PG_CONTAINER) >/dev/null 2>&1 \
		&& docker start $(PG_CONTAINER) >/dev/null \
		|| docker run -d \
			--name $(PG_CONTAINER) \
			--network $(NETWORK) \
			-e POSTGRES_USER=$(PG_USER) \
			-e POSTGRES_PASSWORD=$(PG_PASSWORD) \
			-e POSTGRES_DB=users \
			-p $(PG_HOST_PORT):5432 \
			$(PG_IMAGE) >/dev/null
	@printf "waiting for postgres"
	@for i in $$(seq 1 30); do \
		if docker exec $(PG_CONTAINER) pg_isready -U $(PG_USER) >/dev/null 2>&1; then \
			echo " ready"; break; \
		fi; \
		printf "."; sleep 1; \
	done
	@# One Postgres instance, one database per service — the microservice boundary
	@# without the cost of three StatefulSets locally.
	@docker exec $(PG_CONTAINER) psql -U $(PG_USER) -d postgres -tc \
		"SELECT 1 FROM pg_database WHERE datname = '$(PG_DB)'" | grep -q 1 \
		|| docker exec $(PG_CONTAINER) createdb -U $(PG_USER) $(PG_DB)
	@echo "database $(PG_DB) ready"

.PHONY: db-shell
db-shell: ## Open a psql shell on this service's database
	docker exec -it $(PG_CONTAINER) psql -U $(PG_USER) -d $(PG_DB)

# --- Run ----------------------------------------------------------------------

.PHONY: run
run: ## Run on the host with `go run` (needs: make db-up)
	DATABASE_DSN="$(DSN_HOST)" \
	JWT_SECRET="$(JWT_SECRET)" \
	HTTP_ADDR=":$(HOST_PORT)" \
	LOG_LEVEL=debug \
	go run ./cmd/server

# --- Docker -------------------------------------------------------------------

.PHONY: docker-build
docker-build: ## Build the container image
	docker build -t $(IMAGE):$(TAG) .

.PHONY: docker-run
docker-run: net ## Run the image (needs: make db-up docker-build)
	-docker rm -f $(SERVICE) 2>/dev/null
	docker run -d \
		--name $(SERVICE) \
		--network $(NETWORK) \
		-e DATABASE_DSN="$(DSN_CONTAINER)" \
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
up: db-up docker-build docker-run ## Database + image + container, ready to curl
	@echo "$(SERVICE) is listening on $(BASE_URL)"

.PHONY: down
down: docker-stop ## Tear down the service container (leaves Postgres running)

# --- Smoke test ---------------------------------------------------------------

.PHONY: smoke
smoke: ## Exercise the API end to end, including a concurrent-stock race
	@bash scripts/smoke.sh $(BASE_URL) $(AUTH_URL)

.PHONY: clean
clean: ## Remove build artefacts
	rm -rf bin coverage.out
