SHELL=/bin/bash

BIN_LDFLAGS =  -ldflags "-w -s"
GO_VERSION_MIN=1.24
DOCKER_REGISTRY=192.168.1.10:5000

.PHONY: clean clean-minions
.SILENT: clean clean-minions

all:
	@echo "Please specify a target to build, e.g. 'make init', 'make proto', 'make ds3minion', 'make director', 'make dockerhost', 'make controller' or 'make <test-level>'"
	@echo "Available test levels are: ${TEST_LEVELS}"
	@echo "You can also run 'make compile-check' to do a compile-only check of the codebase"
	@echo "You can also run 'make todo-list' to get a list of all TODO comments in the codebase"

init:
	@echo "=== Initializing build environment..."
	@# ensure git hook to prevent push to master
	@#cp scripts/pre-push.sh .git/hooks/pre-push
	@# ensure that necessary tools are installed
	@which protoc || (echo "protoc not found in PATH, please install it")
	@which docker || (echo "docker not found in PATH, please install it")
	@which go || (echo "go not found in PATH, please install it")
	@GO_VERSION=$$(go version | awk '{print $$3}' | sed 's#go##'); \
		printf "%s\n%s\n" "$(GO_VERSION_MIN)" "$$GO_VERSION" | sort -V -C || (echo "Go version $$GO_VERSION is less than required version $(GO_VERSION_MIN), please upgrade it"; exit 1)
	@echo "=== Done."

proto:
	@echo "=== Generating go packages from proto files..."
	@protoc -I api/proto/env --go_out=plugins=grpc:${GOPATH}/src api/proto/env/*.proto
	@protoc -I api/proto --go_out=plugins=grpc:${GOPATH}/src api/proto/datasource/datasource.proto
	@echo "=== Done."

minion:
	@echo "=== Building datagenMinion docker image..."
	@docker build --build-arg MINION_NAME=datagenminion -t ${DOCKER_REGISTRY}/datagenminion:latest -f Dockerfile  .
	@echo "=== Pushing datagenMinion docker image..."
	@docker push ${DOCKER_REGISTRY}/datagenminion:latest
	@echo "=== Done."

dockerhost:
	@echo "=== Building dockerHost..."
	@GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build $(BIN_LDFLAGS) -o dockerHost_linux_amd64 github.com/watsonmf/Resume/dockerhost
	@echo "=== Done."

# Below variables are used for testing.
# You can override them when invoking make, e.g. make local TIMEOUT=300 RUN=MyTest
# to run MyTest in local test with 300 seconds timeout.
# RUN is a regex to select which tests to run.
# TIMEOUT is the timeout in seconds for each test.
# ARGS is for any additional flags you want to pass to 'go test'.
# PARALLEL_PACKAGES is the number of packages to test in parallel.
# PARALLEL_TEST_PER_PACKAGE is the number of tests to run in parallel per package.
TEST_PWD := $(shell pwd)
TIMEOUT ?= 0
RUN ?=
ARGS ?=
ifneq ($(RUN),)
override ARGS += -run $(RUN)
endif
PARALLEL_PACKAGES ?= 4
PARALLEL_TEST_PER_PACKAGE ?= 8
TEST_FLAGS := -gcflags -N -v ./... -p $(PARALLEL_PACKAGES) -parallel $(PARALLEL_TEST_PER_PACKAGE)
COMPONENT ?=
TEST_LEVELS := local sanity acceptance regression performance stress
TEST_COMMAND := go test $(TEST_FLAGS)

$(TEST_LEVELS) :
	@if [ ! -d test/$@ ]; then \
		echo "Directory test/$@ does not exist"; \
		exit 1; \
	elif [ ! -d test/$@/${COMPONENT} ]; then \
		echo "Directory test/$@/${COMPONENT} does not exist"; \
		exit 1; \
	fi
	@if [ ! -z "$(RUN)" ]; then \
		echo "=== Running $@ tests matching pattern '$(RUN)'..."; \
	else \
		echo "=== Running $@ tests..."; \
	fi
	@if [ $(TIMEOUT) -gt 0 ]; then \
		echo "=== Setting test timeout to $(TIMEOUT)"; \
	fi
	@echo "=== Test command: $(TEST_COMMAND) -timeout=0 -testTimeout=$(TIMEOUT) $(ARGS)"
	@cd test/$@/${COMPONENT} && \
	  	$(TEST_COMMAND) -timeout=0 -testTimeout=$(TIMEOUT) $(ARGS) ; \
	  	mv test_report.xml $(TEST_PWD)/test_report.xml > /dev/null 2>&1 || true
	@echo "=== Done."

# Compile with all buildtags combined, this compile once check catches almost all compile issues
compile-check:
	$(TEST_COMMAND) -run EngineersSmellLikeOldGreenTeaAndStaleCoffee 1>/dev/null

lint:
	golangci-lint run ./... --exclude-dirs-use-default --exclude-dirs=generated --disable=typecheck --out-format=colored-line-number --timeout=5m

# find all "TODO" comments in the any .go file and print them in a list along with file and line number
todo-list:
	@echo "TODO list:"
	@echo "----------------------------------------"
	@grep -rnw . -e 'TODO' --include \*.go | sed -n 's#\s*\s//*\s*# #gp;'

clean: clean-minions

clean-minions:
	rm -f *_linux_amd64
