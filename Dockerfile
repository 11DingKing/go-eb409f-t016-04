# syntax=docker/dockerfile:1
# Multi-stage build for the microgrid dispatch service.
# Requires Go 1.26 (see go.mod). The service listens on :58393.

FROM golang:1.26 AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/dispatch ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/dispatch /dispatch
EXPOSE 58393
USER nonroot:nonroot
ENTRYPOINT ["/dispatch"]
