BINARY := tiny-agent
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -ldflags "-s -w"

.PHONY: all build clean release

all: build

build:
	go build $(LDFLAGS) -o $(BINARY) ./cmd

release:
	@for pair in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64; do \
		GOOS=$$(echo $$pair | cut -d/ -f1); \
		GOARCH=$$(echo $$pair | cut -d/ -f2); \
		output=$(BINARY)-$$GOOS-$$GOARCH; \
		[ "$$GOOS" = "windows" ] && output=$$output.exe; \
		echo "Building $$output ..."; \
		CGO_ENABLED=0 GOOS=$$GOOS GOARCH=$$GOARCH go build $(LDFLAGS) -o $$output ./cmd; \
	done

clean:
	rm -f $(BINARY) $(BINARY)-*
