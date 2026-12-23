COMPOSE_FILE := deployments/compose.yml

# Container engine and Compose front end (Podman by default)
CONTAINER_ENGINE ?= podman
COMPOSE ?= $(CONTAINER_ENGINE) compose

# Podman API socket path as seen by the engine host (the Podman machine VM on
# macOS/Windows). Alloy mounts it to discover the backend container's logs.
CONTAINER_SOCKET ?= $(patsubst unix://%,%,$(shell $(CONTAINER_ENGINE) info --format '{{.Host.RemoteSocket.Path}}' 2>/dev/null))
export CONTAINER_SOCKET

# Python user seeding script
SEED_SCRIPT := db/seeds/users_seed.py
SEED_REQ := db/seeds/requirements.txt

## githooks: Configure git to use local githooks directory
.PHONY: githooks
githooks:
	git config core.hooksPath githooks
	chmod +x githooks/pre-commit githooks/pre-push githooks/prepare-commit-msg

BUILD_DIR := ./build/bin

# Container image name (override with IMAGE_NAME=<name>)
IMAGE_NAME ?= project-one
COMMIT_SHA := $(shell git rev-parse --short=12 HEAD)
GIT_TAG := $(shell git describe --tags --exact-match 2>/dev/null || echo "latest")
BUILD_DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
CONTAINER_IMAGE := $(IMAGE_NAME):$(GIT_TAG)
CONTAINER_IMAGE_SHA := $(IMAGE_NAME):sha-$(COMMIT_SHA)

# Default config path
config ?= ./configs
CONFIG_ARG = -config $(config)

## build: Compile the application binary
.PHONY: build
build:
	go build -mod=mod -o $(BUILD_DIR)/main ./cmd
	@echo "Build completed. Binary is located at $(BUILD_DIR)/main"

## run: Build and run the application (e.g., make run config="./configs" or make run args="-config ./configs")
.PHONY: run
run: build
	$(BUILD_DIR)/main $(CONFIG_ARG) $(args)

## podman-build: Build the container image with Podman, tagged with the git tag and the 12-character commit hash
.PHONY: podman-build
podman-build:
	@if [ -z "$(COMMIT_SHA)" ]; then echo "Error: unable to determine git commit hash. Ensure this is a git repository." >&2; exit 1; fi
	$(CONTAINER_ENGINE) build \
		--build-arg GIT_TAG=$(GIT_TAG) \
		--build-arg GIT_SHA=$(COMMIT_SHA) \
		--build-arg BUILD_DATE=$(BUILD_DATE) \
		-t $(CONTAINER_IMAGE) \
		-t $(CONTAINER_IMAGE_SHA) \
		-f Dockerfile .
	@echo "Built image: $(CONTAINER_IMAGE)"
	@echo "Built image: $(CONTAINER_IMAGE_SHA)"

# Coverage output directory
COVERAGE_DIR := ./test/coverage

## test: Run all tests (e.g., make test coverage=true to generate coverage report)
.PHONY: test
test:
	@if [ "$(coverage)" = "true" ]; then \
		mkdir -p $(COVERAGE_DIR); \
		go test -v -race -count=1 -coverprofile=$(COVERAGE_DIR)/coverage.out -covermode=atomic ./...; \
		go tool cover -html=$(COVERAGE_DIR)/coverage.out -o $(COVERAGE_DIR)/coverage.html; \
		go tool cover -func=$(COVERAGE_DIR)/coverage.out | tail -1; \
	else \
		go test -v -race -count=1 ./...; \
	fi

## test-cover: Run tests and generate coverage report
.PHONY: test-cover
test-cover:
	mkdir -p $(COVERAGE_DIR)
	go test -v -race -count=1 -coverprofile=$(COVERAGE_DIR)/coverage.out -covermode=atomic ./...
	go tool cover -html=$(COVERAGE_DIR)/coverage.out -o $(COVERAGE_DIR)/coverage.html
	go tool cover -func=$(COVERAGE_DIR)/coverage.out | tail -1
	@echo "Coverage report: $(COVERAGE_DIR)/coverage.html"

# Postman CLI collection run settings (override on the command line)
POSTMAN_COLLECTION := test/api/postman-collection.json
POSTMAN_REPORT_DIR := test/api/reports
base_url ?= http://localhost:8080

## postman-test: Run the API collection with the Postman CLI (e.g., make postman-test folder="post-images (ordered flow)" token=<jwt> vars="other_users_post_id=42")
.PHONY: postman-test
postman-test:
	@command -v postman >/dev/null 2>&1 || { echo "Error: 'postman' command not found. Install the Postman CLI first." >&2; exit 1; }
	@mkdir -p $(POSTMAN_REPORT_DIR)
	@echo "Running $(POSTMAN_COLLECTION) against $(base_url)$(if $(folder), (folder: $(folder)))"
	@postman collection run $(POSTMAN_COLLECTION) \
		--working-dir test/api \
		--env-var "base_url=$(base_url)" \
		$(if $(token),--env-var "token=$(token)") \
		$(foreach var,$(vars),--env-var "$(var)") \
		$(if $(folder),-i "$(folder)") \
		-r cli,junit --reporter-junit-export $(POSTMAN_REPORT_DIR)/postman-junit.xml

## mocks: Generate test mocks
.PHONY: mocks
mocks:
	@echo "Mock Generation"
	@mkdir -p internal/testkit/mocks
	@rm -f internal/testkit/mocks/mock_*.go
	@for file in internal/featureflags/ports/*.go internal/identity/ports/*.go internal/notifications/ports/*.go internal/operations/ports/*.go internal/publishing/ports/*.go internal/social/ports/*.go internal/pkg/ports/*.go; do \
		filename=$$(basename $$file); \
		context=$$(basename $$(dirname $$(dirname $$file))); \
		mockname="mock_$${context}_$$filename"; \
		echo "Generating mock for $$file -> $$mockname"; \
		go run go.uber.org/mock/mockgen -source=$$file -destination=internal/testkit/mocks/$$mockname -package=mocks; \
	done
	@echo "Mocks generation completed successfully."

## vet: Run go vet
.PHONY: vet
vet:
	go vet ./...

## lint: Run static analysis (requires golangci-lint)
.PHONY: lint
lint:
	@command -v golangci-lint >/dev/null 2>&1 || { echo "Error: 'golangci-lint' command not found." >&2; exit 1; }
	golangci-lint run -c .golangci.yml ./...

## clean: Remove build artifacts
.PHONY: clean
clean:
	rm -rf $(BUILD_DIR)

## docs: Generate swagger documentation
.PHONY: docs
docs:
	@command -v swag >/dev/null 2>&1 || { echo "Error: 'swag' command not found." >&2; exit 1; }
	swag fmt
	swag init -g cmd/main.go -o api/swagger

## migration-create: Create a new migration file (e.g., make migration-create name=create_users_table)
.PHONY: migration-create
migration-create:
	@command -v migrate >/dev/null 2>&1 || { echo "Error: 'migrate' command not found." >&2; exit 1; }
	@if [ -z "$(name)" ]; then echo "Error: Name is required. Example: make migration-create name=create_users_table" >&2; exit 1; fi
	migrate create -ext sql -dir db/migrations -seq $(name)

## migrate-up: Run migrations up (e.g., make migrate-up dsn="postgres://user:pass@host:port/db?sslmode=disable")
.PHONY: migrate-up
migrate-up:
	@command -v migrate >/dev/null 2>&1 || { echo "Error: 'migrate' command not found." >&2; exit 1; }
	@if [ -z "$(dsn)" ]; then echo "Error: DSN is required. Example: make migrate-up dsn=..." >&2; exit 1; fi
	migrate -path db/migrations -database "$(dsn)" up $(steps)

## migrate-down: Run migrations down (e.g., make migrate-down dsn="postgres://user:pass@host:port/db?sslmode=disable")
.PHONY: migrate-down
migrate-down:
	@command -v migrate >/dev/null 2>&1 || { echo "Error: 'migrate' command not found." >&2; exit 1; }
	@if [ -z "$(dsn)" ]; then echo "Error: DSN is required. Example: make migrate-down dsn=..." >&2; exit 1; fi
	migrate -path db/migrations -database "$(dsn)" down $(steps)

## seed-deps: Install Python dependencies for user seeding
.PHONY: seed-deps
seed-deps:
	@command -v pip3 >/dev/null 2>&1 || { echo "Error: 'pip3' command not found." >&2; exit 1; }
	pip3 install -r $(SEED_REQ)

## seed-users: Generate user seeds using Python script (e.g., make seed-users dsn="postgres://user:pass@host:port/db?sslmode=disable")
.PHONY: seed-users
seed-users: seed-deps
	@command -v python3 >/dev/null 2>&1 || { echo "Error: 'python3' command not found." >&2; exit 1; }
	@if [ -n "$(dsn)" ]; then \
		DATABASE_URL="$(dsn)" python3 $(SEED_SCRIPT); \
	else \
		python3 $(SEED_SCRIPT); \
	fi

## seed-posts: Generate 100,000 post seeds using Python script (e.g., make seed-posts dsn="postgres://user:pass@host:port/db?sslmode=disable")
.PHONY: seed-posts
seed-posts: seed-deps
	@command -v python3 >/dev/null 2>&1 || { echo "Error: 'python3' command not found." >&2; exit 1; }
	@if [ -n "$(dsn)" ]; then \
		DATABASE_URL="$(dsn)" python3 db/seeds/posts_seed.py; \
	else \
		python3 db/seeds/posts_seed.py; \
	fi

## compose-up: Start containers (podman compose up -d)
.PHONY: compose-up
compose-up:
	$(COMPOSE) -f $(COMPOSE_FILE) up -d --build

## compose-down: Stop and remove containers (podman compose down)
.PHONY: compose-down
compose-down:
	$(COMPOSE) -f $(COMPOSE_FILE) down

## compose-start: Start stopped containers (podman compose start)
.PHONY: compose-start
compose-start:
	$(COMPOSE) -f $(COMPOSE_FILE) start

## compose-stop: Stop running containers (podman compose stop)
.PHONY: compose-stop
compose-stop:
	$(COMPOSE) -f $(COMPOSE_FILE) stop

# compose-logs: View logs for a specific service (e.g., make compose-logs service=backend)
.PHONY: compose-logs
compose-logs:
	$(COMPOSE) -f $(COMPOSE_FILE) logs $(service) -f

## help: Display available targets
.PHONY: help
help:
	@grep -E '^## ' Makefile | sed 's/## //' | column -t -s ':'

## check: Run all checks (docs, vet, lint, test)
.PHONY: check
check: docs vet lint test
