.PHONY: build test run install clean

build:
	go build -o bin/scry ./cmd/scry

test:
	go test ./...

run:
	go run ./cmd/scry

install:
	go install ./cmd/scry

clean:
	rm -rf bin
