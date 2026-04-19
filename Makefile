.PHONY: build test install integration clean

build:
	go build -o nak-nmc .

test:
	go test ./...

integration:
	go test -tags=integration ./internal/nip05nmc -run Integration -v

install:
	go install .

clean:
	rm -f nak-nmc
