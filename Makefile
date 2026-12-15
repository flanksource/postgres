.PHONY: build lint test clean status help
build:
	task build

lint:
	task cli:lint

test:
	task test

clean:
	task clean

status:
	task status

help:
	task help


