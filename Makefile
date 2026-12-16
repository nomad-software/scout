BINARY := fml

# -s -w leaves out the symbol table and debug information, which roughly
# halves the size of the binary.
LDFLAGS := -s -w

.PHONY: build run install test race vet clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/fml

run: build
	./$(BINARY)

# Installs the program where Go puts programs ($GOBIN, or else $GOPATH/bin), to run
# from any folder if that is on the path.
install:
	go install -ldflags "$(LDFLAGS)" ./cmd/fml

test:
	go test -timeout 5m ./...

# Runs the tests with the race detector, which finds what is touched from the
# background and the main thread at once. Its first run builds the Qt bindings
# again, which takes several minutes.
race:
	go test -race -timeout 20m ./...

vet:
	go vet ./...

clean:
	rm -f $(BINARY)
