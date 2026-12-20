.PHONY: run build test smoke

run:
	go run ./cmd/awslab

build:
	go build -o bin/awslab ./cmd/awslab

test:
	go test -race ./...

smoke:
	python3 scripts/smoke_cli.py
