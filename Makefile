# Go 1.26 lives in /usr/local/go/bin; /usr/bin/go (1.19) is too old.
export PATH := /usr/local/go/bin:$(PATH)

.PHONY: test test-short e2e build cover lint
test:        ## all tests incl. tmux integration
	go test -race -count=1 ./...
test-short:  ## unit tests only (no tmux)
	go test -short -count=1 ./...
e2e:         ## end-to-end: real aw binary + real tmux, shell personas
	go test -count=1 -v ./e2e/
build:
	go build -o bin/aw ./cmd/aw
cover:
	go test -short -coverprofile=cover.out ./... && go tool cover -func=cover.out | tail -1
lint:
	go vet ./...
