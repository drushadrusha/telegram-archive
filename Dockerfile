FROM node:24-bookworm-slim AS ui
WORKDIR /web
COPY web/package*.json ./
RUN npm ci
COPY web .
RUN npx tsc --noEmit && npx vite build

FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS webk
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git python3 && rm -rf /var/lib/apt/lists/*
RUN corepack enable pnpm
WORKDIR /webk
COPY webk ./
RUN ./build.sh && find upstream/dist -name '*.map' -delete

FROM golang:1.26-alpine AS build
RUN apk add --no-cache gcc musl-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY src ./src
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=1 GOMEMLIMIT=2600MiB GOMAXPROCS=2 go build -gcflags="github.com/gotd/td/tg=-N -l -dwarf=false" -ldflags="-s -w" -tags sqlite_fts5 -o /server ./src

FROM alpine:3.23
RUN apk add --no-cache ffmpeg ca-certificates
WORKDIR /app
COPY --from=build /server .
COPY --from=ui /web/dist web/dist
COPY --from=webk /webk/upstream/dist webk/upstream/dist
COPY examples examples
EXPOSE 8080
ENTRYPOINT ["./server"]
