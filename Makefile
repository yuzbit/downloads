GO ?= $(shell command -v go || echo /usr/local/go/bin/go)
IMAGE ?= yesnas-downloads:local

.PHONY: web build image check
web: ## Build the page into web/dist
	cd web && npx tsc -b && npx vite build

build: web ## Build the server with the page inside
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/downloads .

image: ## Build the image (everything is built inside it); VERSION=0.1.0 for a release
	docker build --build-arg VERSION=$(or $(VERSION),dev) -t $(IMAGE) .

check: ## Vet and check formatting
	$(GO) vet ./... && test -z "$$($$(dirname $(GO))/gofmt -l .)"
