# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/citeproof ./cmd/citeproof

FROM alpine:3.20
RUN apk add --no-cache ca-certificates \
 && adduser -D -u 10001 app \
 && mkdir /data && chown app /data
COPY --from=build /out/citeproof /usr/local/bin/citeproof
USER app
WORKDIR /data
ENTRYPOINT ["citeproof"]
CMD ["--help"]
