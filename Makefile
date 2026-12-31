.PHONY: run build test lint vuln chart e2e image kind-test

PUBLIC_URL ?= http://localhost:8080

run: ## lokal starten, http://localhost:8080
	PUBLIC_URL=$(PUBLIC_URL) DATA_DIR=./data MISSIONS_FILE=$(MISSIONS_FILE) sh -c 'mkdir -p data && go run ./cmd/server'

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/server ./cmd/server

test:
	go test -race ./...

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

chart:
	deploy/test.sh

e2e: build
	cd e2e && npm ci && npx playwright test

image:
	docker build -t geheime-mission:dev .

kind-test: image
	deploy/kind-test.sh geheime-mission:dev
