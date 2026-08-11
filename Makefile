.POSIX:
.PHONY: build test check run fmt clean

build:
	go build -o doone .

test:
	go test -race ./...

check: fmt
	go vet ./...
	go test -race ./...

fmt:
	gofmt -w .

run:
	go run . web --open

clean:
	rm -f doone
	go clean -testcache
