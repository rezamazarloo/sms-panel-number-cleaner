FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/number-cleaner ./cmd/number-cleaner
RUN mkdir -m 700 /out/tmp

FROM scratch
COPY --from=build /out/number-cleaner /number-cleaner
COPY --from=build --chown=65532:65532 /out/tmp /tmp
USER 65532:65532
ENTRYPOINT ["/number-cleaner"]
