# Build the dis-messaging-canary binary
FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS builder
ARG TARGETOS
ARG TARGETARCH

WORKDIR /workspace
# Copy the Go module files first. The download layer then stays in the cache
# when only the source changes.
COPY go.mod go.mod
COPY go.sum go.sum
RUN go mod download

# Copy the Go source
COPY cmd/ cmd/
COPY internal/ internal/

# GOARCH has no default value, so the binary gets the platform of the build.
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o dis-messaging-canary ./cmd

# The distroless static image has CA certificates and a non-root user, and no
# shell. The canary writes no files, so the root file system can be read-only.
# Refer to https://github.com/GoogleContainerTools/distroless for more details
FROM gcr.io/distroless/static:nonroot
WORKDIR /
COPY --from=builder /workspace/dis-messaging-canary .
USER 65532:65532

ENTRYPOINT ["/dis-messaging-canary"]
