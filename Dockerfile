FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /shelfbridge ./cmd/shelfbridge

FROM alpine:3.22
RUN apk add --no-cache ca-certificates
RUN mkdir -p /var/lib/shelfbridge && chown 65532:65532 /var/lib/shelfbridge
USER 65532:65532
COPY --from=build /shelfbridge /usr/local/bin/shelfbridge
EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/shelfbridge"]
