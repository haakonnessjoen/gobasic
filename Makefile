.PHONY: generate build test run clean

generate:
	goyacc -o parser/parser.go -p "basic" parser/parser.y

build: generate
	go build -o gobasic ./cmd/gobasic

test: generate
	go test ./...

run: build
	./gobasic $(ARGS)

clean:
	rm -f gobasic parser/parser.go parser/y.output
