FROM golang:1.26-alpine AS dev

WORKDIR /src
RUN mkdir -p /app/data
RUN go install github.com/air-verse/air@latest

COPY go.mod go.sum ./
RUN go mod download

COPY . .
EXPOSE 50051
CMD ["air", "-c", ".air.toml"]

FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
RUN CGO_ENABLED=0 GOBIN=/out go install -trimpath -ldflags="-s -w" github.com/grpc-ecosystem/grpc-health-probe@v0.4.65

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/gophkeeper ./cmd/gophkeeper

FROM alpine:3.22 AS base

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

FROM base AS server

WORKDIR /app
COPY --from=builder /out/server /app/server
COPY --from=builder /out/grpc_health_probe /usr/local/bin/grpc_health_probe
RUN mkdir -p /app/data && chown -R app:app /app/data

USER app
EXPOSE 50051

ENTRYPOINT ["/app/server"]

FROM base AS client

WORKDIR /home/app
ENV HOME=/home/app
COPY --from=builder /out/gophkeeper /usr/local/bin/gophkeeper
RUN mkdir -p /home/app/.gophkeeper && chown -R app:app /home/app

USER app

ENTRYPOINT ["/usr/local/bin/gophkeeper"]
