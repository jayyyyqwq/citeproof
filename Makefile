.PHONY: build setup test vet lint fmt

build:
	go build -o bin/citeproof ./cmd/citeproof

test:
	go test -cover ./...

vet:
	go vet ./...

fmt:
	gofmt -w .
