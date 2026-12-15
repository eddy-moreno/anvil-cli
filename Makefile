.PHONY: build vet test ci

build:
	go build -o anvil ./cmd/anvil

vet:
	go vet ./...

test:
	go test ./...

ci: vet test build
