# syntax=docker/dockerfile:1

FROM golang:1.27 AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/random-discogs-item .

# Pre-create /data owned by the distroless "nonroot" uid/gid (65532), so that
# when a named volume is first mounted there, Docker initializes it with
# these permissions instead of root:root (distroless has no shell to chown
# it at runtime).
RUN mkdir -p /out/data && chown 65532:65532 /out/data

FROM --platform=linux/amd64 gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/random-discogs-item /random-discogs-item
COPY --from=builder --chown=65532:65532 /out/data /data

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["/random-discogs-item"]
