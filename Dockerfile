FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -o /out/dashboard ./cmd/dashboard \
    && mkdir -p /out/web/dist \
    && if [ -d web/dist ]; then cp -R web/dist/. /out/web/dist/; fi

FROM alpine:3.23
RUN apk add --no-cache ca-certificates \
    && adduser -D -H dashboard \
    && mkdir /data \
    && chown dashboard:dashboard /data
WORKDIR /app
COPY --from=build /out/ /app/
USER dashboard
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/app/dashboard"]
