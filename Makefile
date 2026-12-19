VERSION ?= dev
GO ?= go

.PHONY: build install fmt lint
build:
	mkdir -p dist
	$(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o dist/terraform-provider-rivergate ./cmd/terraform-provider-rivergate

install:
	$(GO) install -trimpath -ldflags "-s -w -X main.version=$(VERSION)" ./cmd/terraform-provider-rivergate

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

lint:
	$(GO) vet ./...
