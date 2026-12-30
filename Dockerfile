# Stage 1: compile static Go binary
FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/crystal-gateway ./cmd/server

# Stage 2: minimal non-root runtime image
FROM alpine:3.21 AS runtime

RUN apk add --no-cache ca-certificates wget && \
    addgroup -S crystal -g 1000 && \
    adduser -S crystal -u 1000 -G crystal

COPY --from=builder /out/crystal-gateway /usr/local/bin/crystal-gateway

ENV HTTP_PORT=8080
USER crystal
EXPOSE 8080

CMD ["crystal-gateway"]
