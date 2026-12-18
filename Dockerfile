FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/number-cleaner ./cmd/number-cleaner
# Docker initializes an empty /tmp volume from this directory's owner and mode.
RUN install -d -m 0700 -o 65532 -g 65532 /out/tmp

FROM scratch
COPY --from=build /out/ /
USER 65532:65532
ENTRYPOINT ["/number-cleaner"]
