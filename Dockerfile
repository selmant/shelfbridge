FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /annaindexer ./cmd/annaindexer

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /annaindexer /usr/local/bin/annaindexer
EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/annaindexer"]
