BIN := vxkey

.PHONY: build test race vet clean

build:
	go build -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/vxkey

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

clean:
	rm -f $(BIN)
