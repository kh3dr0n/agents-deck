# agents deck, phone edition. The Go program is in backend/; everything here
# builds it. Homebrew users don't need this file (see README.md).

PREFIX  ?= $(HOME)/.local
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed 's/^v//' || echo dev)
GO      ?= go
BIN      = build/agentctl

.PHONY: build install uninstall test demo clean

## build: agentctl into build/
build:
	cd backend && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ../$(BIN) ./cmd/agentctl

## install: agentctl into $(PREFIX)/bin, then start the service at login (launchd or systemd)
install: build
	install -d $(PREFIX)/bin
	install -m 0755 $(BIN) $(PREFIX)/bin/agentctl
	$(PREFIX)/bin/agentctl install
	@echo
	@echo "agents deck runs. Next:"
	@echo "  agentctl web          open the dashboard"
	@echo "  agentctl pair phone   pair your phone (scan the QR code)"

## uninstall: stop the service and remove agentctl (your data folder stays)
uninstall:
	-$(PREFIX)/bin/agentctl uninstall
	rm -f $(PREFIX)/bin/agentctl

## test: vet and test the Go code, check the page scripts parse
test:
	cd backend && $(GO) vet ./... && $(GO) test ./...
	@for f in backend/internal/web/static/*.js; do node --check "$$f" || exit 1; done

## demo: a simulated deck on 127.0.0.1:17340 and :17341, in a data folder of its own
demo: build
	mkdir -p build/demo-home
	echo '{"localAddr":"127.0.0.1:17340","deviceAddr":":17341"}' > build/demo-home/config.json
	AGENTSTERM_HOME="$(CURDIR)/build/demo-home" ./$(BIN) serve --demo

clean:
	rm -rf build
