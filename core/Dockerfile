# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/rualens/rualens/core/internal/version.Version=${VERSION}" \
    -o /out/rualens ./cmd/rualens

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/rualens /usr/local/bin/rualens
USER nonroot:nonroot
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/rualens"]
CMD ["all"]
