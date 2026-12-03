ARCH ?= $(shell docker info --format '{{.Architecture}}' | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
BUILDER ?= ballerina-buildpacks/builder:noble-$(ARCH)
SAMPLE ?= hello-service

.PHONY: test manifest builder sample integration clean

test:
	go vet ./...
	go test ./...

# Regenerates the dependency manifests from Ballerina Central and Adoptium.
manifest:
	go run ./tools/manifest-gen

builder:
	BUILDER_IMAGE=$(BUILDER) scripts/package.sh $(ARCH)

sample: builder
	pack build ballerina-sample-$(SAMPLE) --builder $(BUILDER) --path samples/$(SAMPLE) --trust-builder --pull-policy if-not-present

# Builds the apps in samples/ and integration/apps/ with the local builder and checks the images.
integration: builder
	BUILDER=$(BUILDER) integration/run.sh

clean:
	rm -rf out
