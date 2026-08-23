FROM golang:1.26.1-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
RUN go test ./... -count=1 && go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && mkdir -p /out/data && chown 65532:65532 /out/data

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/server /app/server
COPY --from=build --chown=nonroot:nonroot /out/data /data
USER nonroot:nonroot
ENV HTTP_ADDRESS=:8080 DATABASE_PATH=/data/operations.db LOG_LEVEL=info
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=2s --start-period=5s --retries=10 CMD ["/app/server", "healthcheck", "http://127.0.0.1:8080/health/ready"]
ENTRYPOINT ["/app/server"]
