# Ballerina Buildpacks

Cloud Native Buildpacks that turn a Ballerina package into a runnable OCI image, with no
Dockerfile.

```
pack build my-service --builder ghcr.io/ballerina-platform/ballerina-builder:noble --path ./my-service
docker run -p 9090:9090 my-service
```

## What's here

| Path | What it is |
|---|---|
| `buildpacks/jre` | `ballerina/jre`: installs the Temurin JRE (or JDK) the distribution needs (build and launch layer) |
| `buildpacks/distribution` | `ballerina/distribution`: decides the Ballerina version and installs `bal` (build-only layer) |
| `buildpacks/build` | `ballerina/build`: runs `bal build`, caches Central packages, makes the JAR the start command |
| `buildpacks/ballerina` | `ballerina/ballerina`: the composite users reference |
| `builders/noble` | Builder on Paketo's Ubuntu 24.04 Noble images |
| `internal/` | Shared code: project parsing, version resolution, Central client |
| `tools/manifest-gen` | Regenerates the dependency lists in the jre and distribution `buildpack.toml` |
| `samples/` | Apps used to try the builder |

## How the version is chosen

`ballerina/distribution` picks the version during detect. The first of these that is set wins:

1. `BP_BALLERINA_VERSION`: an exact version, a constraint such as `2201.13.*`, `latest` or
   `latest-online` (see below)
2. `Dependencies.toml` → `[ballerina].distribution-version`. `bal` rewrites it on every build, so
   it names the distribution the project was last built with.
3. `Ballerina.toml` → `[package].distribution`
4. The newest distribution this buildpack lists. The build log warns that it isn't pinned.

When `Dependencies.toml` and `Ballerina.toml` name different versions, the `Dependencies.toml` one
is used and the build log names both.

An exact version from 1 to 3 that this buildpack doesn't list, such as one released after it, is
downloaded from the location Ballerina Central gives for it and checked against Central's SHA-256.
The Java release it needs must be one this buildpack's JRE has. With `BP_BALLERINA_OFFLINE=true`,
Central isn't asked and the build fails instead. A constraint such as `2201.13.*` only matches
versions this buildpack lists.

`latest` is the newest distribution this buildpack lists. `latest-online` asks Ballerina Central for
its newest 2201.x release when the build runs, and downloads it the same way if this buildpack
doesn't list it. The same source can then build with a different distribution later, so the build
log warns that it isn't reproducible. It fails with `BP_BALLERINA_OFFLINE=true`.

The Java release comes from the JRE Central declares for that distribution. `ballerina/jre` installs
the newest Temurin JRE of that release. `BP_JVM_VERSION` can choose a higher release (the build log
warns), but not a lower one.

A JRE buildpack from another vendor, placed before `ballerina/ballerina`, picks its release from
`BP_JVM_VERSION` alone. `ballerina/build` checks `java -version` before `bal build`, and fails if the
JRE is older than the distribution needs.

## Configuration

| Variable | Default | |
|---|---|---|
| `BP_BALLERINA_VERSION` | | A version, a constraint, `latest` or `latest-online`. See above |
| `BP_BALLERINA_PROJECT_PATH` | | Package directory, relative to the app root |
| `BP_BALLERINA_BUILD_ARGS` | | Extra `bal build` arguments. Split like a shell would, never run through one. `--cloud`, `--output`/`-o` and `--graalvm` are rejected |
| `BP_BALLERINA_STICKY` | `true` | Pass `--sticky` |
| `BP_BALLERINA_OFFLINE` | `false` | Pass `--offline`, and don't download distributions this buildpack doesn't list |
| `BP_BALLERINA_RUN_TESTS` | `false` | Run `bal test`, with the same `--sticky` and `--offline` flags, before `bal build`. A test failure fails the build. `bal build` itself never runs tests. On 2201.0.x, `bal test` has no `--sticky`, so set `BP_BALLERINA_STICKY=false` as well |
| `BP_BALLERINA_INCLUDE_FILES` | | Colon-separated globs (relative to the package, `**` allowed) of files to keep in the working directory, e.g. `resources/**`. `Config.toml` is never kept |
| `BP_JVM_VERSION` | from the distribution | Java release, e.g. `21`. Not lower than the distribution needs |
| `BP_JVM_TYPE` | `JRE` | `JRE`, or `JDK` to install a full Temurin JDK for the build and the image |

A service binding of type `ballerina-settings` with a `Settings.toml` key is used for the build,
for example for a Central access token. It is removed afterwards and never cached or shipped.

### CA certificates

To trust extra CAs, such as a TLS-intercepting proxy's, provide a service binding of type
`ca-certificates` (the same type and layout Paketo uses). Every file in it, apart from `type` and
`provider`, holds one or more PEM-encoded certificates.

```
bindings/corp-ca/type      ca-certificates
bindings/corp-ca/corp.pem  -----BEGIN CERTIFICATE----- ...
```

- At build time, `ballerina/jre` adds the certificates from these bindings, from the file
  `SSL_CERT_FILE` names and from the OpenSSL-hashed files in the `SSL_CERT_DIR` directories to the
  JRE's truststore, so `bal` trusts them. The JRE layer is rebuilt when they change.
  `pack build ... --volume "$PWD/bindings:/platform/bindings"` provides bindings to a build.
- When the container starts, a helper in the image adds the certificates from `ca-certificates`
  bindings under `$SERVICE_BINDING_ROOT` to a copy of the truststore and points the JVM at it
  through `JAVA_TOOL_OPTIONS`.

The buildpacks' own downloads (the JRE and the distribution) don't use the bindings. Behind a
TLS-intercepting proxy, set `SSL_CERT_FILE` for those too.

## Extending

A platform can add its own buildpacks around these ones, for example in a builder whose order is
`ballerina/jre`, `ballerina/distribution`, your buildpack, `ballerina/build`, then another of yours.
Environment variables a buildpack sets in a layer's build environment reach only the buildpacks
after it.

`ballerina/distribution` sets these in its layer's build environment:

| Variable | Example | |
|---|---|---|
| `BALLERINA_VERSION` | `2201.13.7` | The distribution that builds the app; `bal` is on `PATH` |
| `BALLERINA_JAVA_VERSION` | `21` | The Java release that distribution needs |

`ballerina/build` reads `BALLERINA_EXTRA_BUILD_ARGS`, extra `bal build` arguments from buildpacks
ordered before it, kept apart from the user's `BP_BALLERINA_BUILD_ARGS`. Append to it rather than
overriding it, with a space as the delimiter, so several buildpacks can add arguments. With libcnb:

```go
layer.BuildEnvironment.Append("BALLERINA_EXTRA_BUILD_ARGS", " ", "--export-openapi")
```

It is parsed like `BP_BALLERINA_BUILD_ARGS`: split like a shell would, never run through one, and
shell operators, `--cloud`, `--output`/`-o` and `--graalvm` are rejected. These arguments come before
the user's on the `bal build` command line.

`ballerina/build` copies `target/` to a build-only layer, and later buildpacks find it at
`$BALLERINA_BUILD_OUTPUT_DIR`, for example to read generated OpenAPI specs. The image doesn't
include it.

## SBOM

The JRE and distribution layers each get a CycloneDX SBOM (`<layer>.sbom.cdx.json`) and a Syft one,
listing the dependency's version, PURL, CPE, license and SHA-256. The JRE is in the image, so
`pack sbom download <image>` returns its SBOM. The distribution is only used to build, so its SBOM
is in the build SBOM, which `pack build --sbom-output-dir <dir>` writes.

The app layer's CycloneDX SBOM lists the Ballerina packages in the JAR, from `Dependencies.toml` as
`bal build` leaves it: org, name and version of each package, apart from test-only ones. There is no
registered PURL type for Ballerina, so the PURLs are generic, with the org as the namespace:
`pkg:generic/ballerina/http@2.14.1`.

### Cloud.toml

`Cloud.toml` configures Ballerina's code-to-cloud images and Kubernetes artifacts. A buildpack only
produces the image, so `ballerina/build` uses one part of it and logs every other key it ignores,
with the reason:

- `[[container.copy.files]]` is used. Each `sourceFile` (a file or directory, relative to the
  package) is copied into a launch layer at its `target` path under
  `/layers/ballerina_build/cloud-files`, because a buildpack can't write to the target itself. The
  build log gives each file's path in the image. A `Config.toml` target is added to
  `BAL_CONFIG_FILES`, so the app reads it; a `BAL_CONFIG_FILES` set when the container starts
  replaces it. A `Config.toml` copied this way is in the image, readable by anyone who can pull it.
- `[container.image]` `name`, `repository` and `tag`: the platform names the image.
- `[container.image]` `base`, `entrypoint` and `user` (warnings): the builder's run image, the
  buildpack's start command and the run image's user apply instead.
- `[settings]`, `[cloud.*]` and `[graalvm]`: code-to-cloud output, deployment configuration and
  native images aren't part of a buildpack image.

## Develop

Needs Go (the toolchain in `go.mod` downloads automatically), Docker and `pack`.

```
make test                 # unit tests
make builder              # compile for the Docker daemon's arch and create a local builder
make sample               # build samples/hello-service with it
make integration          # build the apps in integration/ with it and check the images work
make manifest             # refresh the dependency lists from Ballerina Central and Adoptium
```

`pack` only keeps a builder for the daemon's own architecture locally. To build for the other one,
publish to a registry:

```
docker run -d --name bp-registry -p 5005:5000 registry:2
PUBLISH=true BUILDER_IMAGE=localhost:5005/ballerina-builder:noble-amd64 scripts/package.sh amd64
pack build localhost:5005/hello:amd64 --builder localhost:5005/ballerina-builder:noble-amd64 \
  --path samples/hello-service --platform linux/amd64 --publish --trust-builder
```

The Release workflow publishes the builder to `ghcr.io/ballerina-platform/ballerina-builder`. It runs
on a `v*` tag, which also adds a `<version>-noble` tag, or by hand on `main`.
