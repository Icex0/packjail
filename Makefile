VERSION ?= 0.1.0-dev
COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X github.com/Icex0/packjail/internal/version.Version=$(VERSION) \
	-X github.com/Icex0/packjail/internal/version.Commit=$(COMMIT)

BIN := packjail
PKG := ./cmd/packjail
DIST := dist

.PHONY: build test vet lint clean install build-all release-artifacts

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) $(PKG)

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f $(BIN) $(BIN)-*

install:
	go install -trimpath -ldflags '$(LDFLAGS)' $(PKG)

build-all:
	GOOS=linux  GOARCH=amd64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-linux-amd64  $(PKG)
	GOOS=linux  GOARCH=arm64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-linux-arm64  $(PKG)
	GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-darwin-amd64 $(PKG)
	GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-darwin-arm64 $(PKG)
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-windows-amd64.exe $(PKG)
	GOOS=windows GOARCH=arm64 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)-windows-arm64.exe $(PKG)

release-artifacts: build-all
	rm -rf $(DIST)
	mkdir -p $(DIST)
	cp $(BIN)-linux-amd64 $(BIN)-linux-arm64 $(BIN)-darwin-amd64 $(BIN)-darwin-arm64 $(DIST)/
	cp $(BIN)-windows-amd64.exe $(BIN)-windows-arm64.exe $(DIST)/
	cp install-packjail.sh install-packjail.ps1 $(DIST)/
