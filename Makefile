.PHONY: test race vet build run docker-up docker-down tidy

test:
	go test ./...

race:
	go test ./... -race

vet:
	go fmt ./... && go vet ./...

build:
	CGO_ENABLED=0 go build -o out/api ./cmd/api

run: build
	./out/api

docker-up:
	docker compose -f deployments/docker-compose.yml --env-file deployments/.env up --build

docker-down:
	docker compose -f deployments/docker-compose.yml down -v

tidy:
	go mod tidy
