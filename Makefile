.PHONY: help build tui web serve test
.DEFAULT_GOAL := help

help: ## show this list
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-6s %s\n", $$1, $$2}'

build: ## build bin/factory (embeds web/dist as built by make web)
	go build -o bin/factory ./cmd/factory

web: ## build the web page into web/dist (needs Node), then make build embeds it
	cd web && npm ci && npm run build

tui: build ## build, then open the board (store: $DWIZARD_STORE, else ../dwizard-store)
	./bin/factory tui

serve: web build ## build the web page and binary, then serve it on 127.0.0.1:7070
	./bin/factory web

test: ## go build, vet and test
	go build ./... && go vet ./... && go test ./...

docker: ## build the web page image dwizard-factory-web (needs a running Docker daemon)
	docker build -t dwizard-factory-web .
