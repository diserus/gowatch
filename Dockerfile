FROM golang:1.25-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY internal/ internal/
COPY pkg/ pkg/
COPY cmd/ cmd/
COPY migrations/ migrations/
COPY configs/ configs/

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o /gowatch-server ./cmd/server

FROM node:20-alpine AS frontend-builder

WORKDIR /app/web

COPY web/package.json web/package-lock.json ./
RUN npm ci --production=false

COPY web/ ./
RUN npm run build

FROM alpine:latest

RUN apk add --no-cache ca-certificates

WORKDIR /app

COPY --from=builder /gowatch-server /app/gowatch-server
COPY --from=builder /app/migrations /app/migrations
COPY --from=frontend-builder /app/web/dist /app/web/dist
COPY configs/ configs/

EXPOSE 9090

ENTRYPOINT ["/app/gowatch-server"]
CMD ["-config", "configs/config.yaml", "-migrations", "file:///app/migrations"]
