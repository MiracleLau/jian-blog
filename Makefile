APP      := blog
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE     ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS  := -s -w \
	-X myblog/internal/version.Version=$(VERSION) \
	-X myblog/internal/version.Commit=$(COMMIT) \
	-X myblog/internal/version.Date=$(DATE)

.PHONY: all build run test race check fmt vet migrate clean

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(APP) ./cmd/blog

run: build
	./$(APP) serve

test:
	go test ./...

race:
	go test -race ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

check:
	@test -z "$$(gofmt -l .)" || (echo "需要 gofmt:"; gofmt -l .; exit 1)
	go vet ./...
	go test ./...

migrate: build
	./$(APP) migrate

clean:
	rm -f $(APP)
