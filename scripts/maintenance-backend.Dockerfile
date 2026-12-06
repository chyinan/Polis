ARG BUILDER=polis-maintenance-go:local
FROM ${BUILDER} AS build
WORKDIR /src
ADD source.tar /src/
USER 65534:65534
ARG BINARY_OS=linux
ARG REVISION
ENV HOME=/tmp GOCACHE=/tmp/go-cache GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=0
RUN GOOS="$BINARY_OS" GOARCH=amd64 go build -mod=readonly -buildvcs=false -trimpath -ldflags "-X polis/internal/core.MaintenanceRevision=$REVISION" -o /tmp/polis ./cmd/polis

FROM scratch
COPY --from=build /tmp/polis /polis
USER 65534:65534
ENTRYPOINT ["/polis"]
