.PHONY: help build tui web serve terminal test
.DEFAULT_GOAL := help

help: ## show this list
	@grep -E '^[a-z]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  make %-8s %s\n", $$1, $$2}'

build: ## build bin/factory (embeds web/dist as built by make web)
	go build -o bin/factory ./cmd/factory

web: ## build the web page into web/dist (needs Node), then make build embeds it
	cd web && npm ci && npm run build

tui: build ## build, then open the board (store: $AI_FACTORIO_STORE, else ../ai-factorio-store)
	./bin/factory tui

serve: web build ## build the web page and binary, then serve it on 127.0.0.1:7070
	./bin/factory web

terminal: web build ## like serve, with a shell in the page (needs ttyd and tmux)
	./bin/factory web --terminal

test: ## go build, vet and test
	go build ./... && go vet ./... && go test ./...

docker: ## build the web page image ai-factorio-web (needs a running Docker daemon)
	docker build -t ai-factorio-web .
