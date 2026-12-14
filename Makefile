VERSION ?= 2.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= $(HOME)/.local/bin

.PHONY: build install test vet fmt clean cross

build:
	go build -ldflags "$(LDFLAGS)" -o dist/pmget ./cmd/pmget

install: build
	mkdir -p $(PREFIX)
	install -m 0755 dist/pmget $(PREFIX)/pmget
	rm -rf dist

test:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

cross:
	mkdir -p dist
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_linux_amd64 ./cmd/pmget
	GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_linux_arm64 ./cmd/pmget
	GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_darwin_amd64 ./cmd/pmget
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_darwin_arm64 ./cmd/pmget
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_windows_amd64.exe ./cmd/pmget
	GOOS=windows GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/pmget_windows_arm64.exe ./cmd/pmget

clean:
	rm -rf dist
