BINARY := scout

# -s -w leaves out the symbol table and debug information, which roughly
# halves the size of the binary.
LDFLAGS := -s -w

.PHONY: build run install test race vet lint icons screenshot clean

build:
	go build -ldflags "$(LDFLAGS)" -o $(BINARY) .

run: build
	./$(BINARY)

# Installs the program where Go puts programs ($GOBIN, or else $GOPATH/bin), to run
# from any folder if that is on the path.
install:
	go install -ldflags "$(LDFLAGS)" .

test:
	go test -timeout 5m ./...

# Runs the tests with the race detector, which finds what is touched from the
# background and the main thread at once. Its first run builds the Qt bindings
# again, which takes several minutes.
race:
	go test -race -timeout 20m ./...

vet:
	go vet ./...

lint:
	go vet ./...
	staticcheck ./...
	deadcode -test ./...
	qute vet ./...

# Draws the program's icon, internal/appicon/appicon.png, from
# packaging/scout.svg. Run it again whenever the SVG changes.
icons:
	rsvg-convert -w 256 -h 256 packaging/scout.svg -o internal/appicon/appicon.png

# Draws docs/screenshot.png from a real headless window using the system theme.
screenshot:
	mkdir -p docs
	QT_QPA_PLATFORMTHEME=$${QT_QPA_PLATFORMTHEME:-kde} SCOUT_SCREENSHOT=$(CURDIR)/docs/screenshot.png go test -count=1 -timeout 5m -run '^TestScreenshot$$' ./internal/app/

clean:
	rm -f $(BINARY)
