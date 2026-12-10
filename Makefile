BIN := repotally

build:
	go build -o $(BIN) .

test:
	go vet ./...
	go test ./...

install: build
	install -m 0755 $(BIN) $(DESTDIR)/usr/local/bin/$(BIN)

clean:
	rm -f $(BIN)

.PHONY: build test install clean
