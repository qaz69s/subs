VERSION ?= 1.2.0
LDFLAGS := -s -w -X main.version=$(VERSION)
GO ?= go

.PHONY: all web build build-all test lint bench run clean

all: web build

web:
	cd web && npm ci --no-audit --no-fund && npm run build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/clash-sub ./cmd/clash-sub

build-all:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/clash-sub-linux-amd64 ./cmd/clash-sub
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/clash-sub-linux-arm64 ./cmd/clash-sub

test:
	$(GO) vet ./...
	$(GO) test ./...

# MIHOMO_BIN=/path/to/mihomo make mihomo-test
mihomo-test:
	MIHOMO_BIN=$(MIHOMO_BIN) $(GO) test -v -run TestMihomoValidate ./internal/generator/

lint:
	golangci-lint run ./...

bench:
	$(GO) test -run '^$$' -bench . -benchmem ./internal/generator/ ./internal/handler/

run:
	APP_DATA_DIR=./data ADMIN_PASS=$${ADMIN_PASS:-dev-password} PUBLIC_BASE_URL=$${PUBLIC_BASE_URL:-http://127.0.0.1:8080} $(GO) run ./cmd/clash-sub

clean:
	rm -rf bin
