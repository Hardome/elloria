FROM golang:1.27.4-alpine AS builder
WORKDIR /src
COPY api-golang/go.mod api-golang/go.sum ./
RUN go mod download
COPY api-golang/main.go ./
COPY api-golang/internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /elloria-api .

FROM alpine:3.23
RUN adduser -S -D -H -u 10001 elloria
COPY --from=builder /elloria-api /usr/local/bin/elloria-api
COPY api/src/db/migrations /app/api/src/db/migrations
COPY contracts/openapi.yaml /app/contracts/openapi.yaml
WORKDIR /app/api-golang
ENV NODE_ENV=production HOST=0.0.0.0 PORT=5000
USER elloria
EXPOSE 5000
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/health/ready" || exit 1
ENTRYPOINT ["elloria-api"]
