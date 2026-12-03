VERSION=$(shell git describe --tags --always)

.PHONY: init
# download the Go module dependencies
init:
	go mod download

.PHONY: api
# regenerate ent and Wire in dependency order
api:
	$(MAKE) ent
	$(MAKE) wire

.PHONY: build
# build
build:
	mkdir -p bin/ && go build -ldflags "-X main.Version=$(VERSION)" -o ./bin/ ./...

.PHONY: generate
# generate
generate:
	go generate ./...
	go mod tidy

.PHONY: ent
# generate ent code from internal/data/ent/schema
ent:
	cd internal/data/ent && go run -mod=mod entgo.io/ent/cmd/ent generate ./schema

.PHONY: wire
# regenerate cmd/api/wire_gen.go from wire.go
wire:
	cd cmd/api && go run -mod=mod github.com/google/wire/cmd/wire

.PHONY: tidy
# download deps and clean go.sum
tidy:
	go mod tidy

.PHONY: run
# run the api against ./configs
run:
	mkdir -p ./data
	go run ./cmd/api -conf ./configs

.PHONY: test
# run API package tests (skips ent-generated packages)
test:
	go test $$(go list ./... | grep -v '/internal/data/ent') -count=1

.PHONY: test-v
# run tests with verbose output
test-v:
	go test $$(go list ./... | grep -v '/internal/data/ent') -count=1 -v

.PHONY: all
# generate all
all:
	$(MAKE) api
	$(MAKE) generate

# show help
help:
	@echo ''
	@echo 'Usage:'
	@echo ' make [target]'
	@echo ''
	@echo 'Targets:'
	@awk '/^[a-zA-Z\-\_0-9]+:/ { \
	helpMessage = match(lastLine, /^# (.*)/); \
		if (helpMessage) { \
			helpCommand = substr($$1, 0, index($$1, ":")); \
			helpMessage = substr(lastLine, RSTART + 2, RLENGTH); \
			printf "\033[36m%-22s\033[0m %s\n", helpCommand,helpMessage; \
		} \
	} \
	{ lastLine = $$0 }' $(MAKEFILE_LIST)

.DEFAULT_GOAL := help
