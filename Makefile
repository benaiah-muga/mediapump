# Mediapump developer shortcuts. Run `make help` for a summary.
SHELL := /bin/sh
BINARY := bin/mediapumpd
PROCESSOR := bin/mediapump-processor
BINDIR ?= $(HOME)/.local/bin

.PHONY: help install install-web web web-lint web-typecheck web-test processor rust-test build run test go-test go-vet fmt gates clean doctor

help:
	@printf '%s\n' \
		'Mediapump targets:' \
		'  make install-web    Install PWA dependencies' \
		'  make web            Build the PWA into internal/webui/dist' \
		'  make processor      Build the Rust mediapump-processor engine' \
		'  make build          Build the PWA, Rust engine, and daemon binary' \
		'  make install        Build and install mediapumpd and mediapump-processor to $(BINDIR)' \
		'  make run            Build and run Mediapump on an available loopback port, then open the app' \
		'  make test           Run Go, web, and Rust unit tests' \
		'  make gates          Run every release gate (media tools + Chrome needed)' \
		'  make fmt            Format Go and web source' \
		'  make clean          Remove build/test artifacts (keeps the embedded PWA and local data)' \
		'  make doctor         Run the daemon doctor against the default data directory'

install-web:
	cd web && pnpm install --frozen-lockfile

web:
	cd web && pnpm build

web-typecheck:
	cd web && pnpm typecheck

web-lint:
	cd web && pnpm lint

web-test:
	cd web && pnpm test

go-vet:
	go vet ./...

go-test:
	go test ./...

processor:
	cd rust/mediapump-processor && cargo build --release
	mkdir -p bin
	cp rust/mediapump-processor/target/release/mediapump-processor $(PROCESSOR)

rust-test:
	cd rust/mediapump-processor && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test

build: web processor
	go build -o $(BINARY) ./cmd/mediapumpd

install: build
	mkdir -p "$(BINDIR)"
	install -m 0755 "$(BINARY)" "$(BINDIR)/mediapumpd"
	install -m 0755 "$(PROCESSOR)" "$(BINDIR)/mediapump-processor"
	@printf 'Installed %s and %s\n' "$(BINDIR)/mediapumpd" "$(BINDIR)/mediapump-processor"
	@case ":$$PATH:" in *":$(abspath $(BINDIR)):"*) ;; *) printf 'Warning: %s is not on PATH. Add it to your shell profile and open a new shell before running mediapumpd.\n' "$(abspath $(BINDIR))";; esac

run: build
	./$(BINARY) serve --open

test: go-test web-test rust-test

gates: processor
	@for gate in go-quality web-quality media-pipeline browser-e2e port-resilience platform-extractors repo-hygiene; do \
		node scripts/gates/$$gate.mjs || exit $$?; \
	done

fmt:
	gofmt -w cmd internal
	cd web && pnpm exec prettier --write "src/**/*.{ts,tsx,css}" "test/**/*.ts" "*.{js,ts,json,html}"

clean:
	rm -rf bin web/coverage web/playwright-report web/test-results web/.vite web/.eslintcache

doctor:
	./$(BINARY) doctor
