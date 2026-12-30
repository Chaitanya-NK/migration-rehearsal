# syntax=docker/dockerfile:1
# Builds any Go service: --build-arg SERVICE=api|worker|migrate
# Go compiles for other processors by itself, so the build always runs on our own.
FROM --platform=$BUILDPLATFORM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY db ./db
COPY cmd ./cmd
COPY internal ./internal
ARG SERVICE
ARG VERSION=dev
ARG COMMIT=
ARG BUILT_AT=
ARG RELEASE_BUILD=
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    pkg=github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X $pkg.Version=${VERSION} -X $pkg.Commit=${COMMIT} -X $pkg.Build=${RELEASE_BUILD} -X $pkg.BuiltAt=${BUILT_AT}" \
    -o /out/service "./cmd/${SERVICE:?set SERVICE}"

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/service /service
USER nonroot
ENTRYPOINT ["/service"]
