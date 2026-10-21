GO ?= go

.PHONY: help run test vet fmt proto up down build smoke clean

help:
	@echo "make up      起完整环境（MySQL/Redis/Kafka/server/worker）"
	@echo "make smoke   跑一遍完整冒烟（需要先 make up）"
	@echo "make test    全部测试（含 gRPC bufconn 集成测试）"
	@echo "make proto   重新生成 gRPC 代码（需要 buf）"
	@echo "make up      用 compose 起完整环境（MySQL/Redis/Kafka）"
	@echo "make build   编译 server 与 worker"

run:
	$(GO) run ./cmd/server

smoke:
	PYTHONIOENCODING=utf-8 python scripts/smoke.py --base http://127.0.0.1:8080

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

proto:
	buf lint && buf generate

up:
	docker compose up -d --build
	@echo "等待健康检查..." && sleep 5 && curl -s localhost:8080/health

down:
	docker compose down -v

build:
	$(GO) build -trimpath -o bin/server ./cmd/server
	$(GO) build -trimpath -o bin/worker ./cmd/worker

clean:
	rm -rf bin
