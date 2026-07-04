# ---- build ----
FROM golang:1.25 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# ---- runtime ----
FROM alpine:3.20
RUN adduser -D -u 10001 app && mkdir -p /data && chown app:app /data
WORKDIR /app
COPY --from=build /out/api /app/api
COPY web /app/web
ENV WEB_DIR=/app/web PORT=8080 SQLITE_PATH=/data/scheduler.db
EXPOSE 8080
VOLUME ["/data"]
USER app
ENTRYPOINT ["/app/api"]
