BINARY := mqtt-keypad
GOOS ?= linux
GOARCH ?= arm64
GOARM ?= 7

OUTPUT_DIR ?= dist
# The GOARM suffix is only meaningful for GOARCH=arm; keep the name stable
# otherwise so the playbook's `make output-path` stays predictable.
GOARM_SUFFIX := $(if $(filter arm,$(GOARCH)),v$(GOARM),)
OUTPUT := $(OUTPUT_DIR)/$(BINARY)-$(GOOS)-$(GOARCH)$(GOARM_SUFFIX)

# Static binary: no runtime dependency on the Pi (ADR 0005).
LDFLAGS := -s -w

.PHONY: all build output-path test vet fmt clean

all: build

build:
	CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) GOARM=$(GOARM) \
		go build -trimpath -ldflags "$(LDFLAGS)" -o $(OUTPUT) .

# The deploy playbook calls this to learn the binary path on the controller.
output-path:
	@echo $(OUTPUT)

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

clean:
	rm -rf $(OUTPUT_DIR)
