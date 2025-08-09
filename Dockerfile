# syntax=docker/dockerfile:1

FROM golang:1.24.5-alpine AS builder
WORKDIR /app

# Enable module mode and download deps
ENV CGO_ENABLED=0 GOOS=linux

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/cric-strat-api ./cmd/server

# Final runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates curl

# Create non-root user
RUN adduser -D -u 10001 app
USER 10001:10001

WORKDIR /home/app
COPY --from=builder /out/cric-strat-api /usr/local/bin/cric-strat-api

EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/cric-strat-api"] 