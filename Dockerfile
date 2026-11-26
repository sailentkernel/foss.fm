FROM node:24-alpine AS frontend
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/index.html web/tsconfig.json web/vite.config.ts ./
COPY web/src ./src
COPY web/public ./public
RUN npm run build

FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -trimpath -o /out/dashboard ./cmd/dashboard
COPY --from=frontend /web/dist /out/web/dist

FROM alpine:3.23
RUN apk add --no-cache ca-certificates \
    && adduser -D -H dashboard \
    && mkdir /data \
    && chown dashboard:dashboard /data
WORKDIR /app
COPY --from=build /out/ /app/
USER dashboard
ENV LISTEN_ADDR=:8080
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/app/dashboard"]
