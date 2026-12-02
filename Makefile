COREDNS_VERSION ?= v1.15.0
# Keep Go's build temp off /tmp, which is too small on some machines.
export GOTMPDIR := $(CURDIR)/.build/gotmp
BUILD_DIR := .build
BIN := tsuyodns

# Build a CoreDNS binary with the score plugin compiled in.
# The plugin is registered in plugin.cfg just before "cache", so every
# query passes the scorer before it can be served from cache.
$(BIN): $(shell find plugin -name '*.go') go.mod
	mkdir -p $(BUILD_DIR)/gotmp
	if [ ! -d $(BUILD_DIR)/coredns ]; then \
		git clone --depth 1 --branch $(COREDNS_VERSION) https://github.com/coredns/coredns $(BUILD_DIR)/coredns; \
	fi
	cd $(BUILD_DIR)/coredns && \
		grep -q '^score:' plugin.cfg || sed -i 's|^cache:cache|score:github.com/owasikohu/tsuyotsuyodns/plugin/score\ncache:cache|' plugin.cfg && \
		go mod edit -replace github.com/owasikohu/tsuyotsuyodns=$(CURDIR) && \
		go generate && go mod tidy && \
		CGO_ENABLED=0 go build -o $(CURDIR)/$(BIN) .

build: $(BIN)

test:
	go test ./...

run: $(BIN)
	./$(BIN) -conf Corefile

clean:
	rm -rf $(BUILD_DIR) $(BIN)

.PHONY: build test run clean
