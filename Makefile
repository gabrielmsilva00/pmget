VERSION ?= 2.0.0
LDFLAGS := -s -w -X main.version=$(VERSION)
PREFIX  ?= $(HOME)/.local/bin

.PHONY: build install test vet fmt clean cross

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget ./cmd/pmget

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
	CGO_ENABLED=0 GOOS=linux   GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_linux_amd64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_linux_arm64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=linux   GOARCH=arm   GOARM=7  go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_linux_arm ./cmd/pmget
	CGO_ENABLED=0 GOOS=linux   GOARCH=386            go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_linux_386 ./cmd/pmget
	CGO_ENABLED=0 GOOS=linux   GOARCH=riscv64        go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_linux_riscv64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=android GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_android_arm64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_darwin_amd64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_darwin_arm64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_windows_amd64.exe ./cmd/pmget
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_windows_arm64.exe ./cmd/pmget
	CGO_ENABLED=0 GOOS=windows GOARCH=386            go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_windows_386.exe ./cmd/pmget
	CGO_ENABLED=0 GOOS=freebsd GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_freebsd_amd64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=freebsd GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_freebsd_arm64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=openbsd GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_openbsd_amd64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=openbsd GOARCH=arm64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_openbsd_arm64 ./cmd/pmget
	CGO_ENABLED=0 GOOS=netbsd  GOARCH=amd64          go build -trimpath -ldflags "$(LDFLAGS)" -o dist/pmget_netbsd_amd64 ./cmd/pmget

clean:
	rm -rf dist
