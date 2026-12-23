# The plugin SDK lives inside the panel repository and is not published as a
# versioned Go module, so the build points `replace` at a local checkout.
GAMEAP_REPO    ?= https://github.com/gameap/gameap.git
GAMEAP_VERSION ?= v4.5.11
DEPS           := .deps/gameap
WASM           := dist/readystate.wasm
GO             ?= go
NPM            ?= npm

.PHONY: deps test vet frontend build inspect clean

deps:
	@test -d $(DEPS)/.git || git clone --depth 1 --branch $(GAMEAP_VERSION) $(GAMEAP_REPO) $(DEPS)

test:
	$(GO) test ./...

vet: deps frontend
	GOOS=wasip1 GOARCH=wasm $(GO) vet ./...

frontend:
	cd frontend && $(NPM) install --no-audit --no-fund && $(NPM) run build

build: deps frontend
	@mkdir -p dist
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 $(GO) build -buildmode=c-shared -trimpath \
		-ldflags="-s -w" -o $(WASM) .
	@ls -lh $(WASM)

inspect:
	$(GO) run ./tools/inspect $(WASM)

clean:
	rm -rf dist frontend/dist
