FROM node:24-bookworm-slim AS ui
WORKDIR /web
COPY web/package*.json ./
RUN npm ci
COPY web .
RUN npx tsc --noEmit && npx vite build

FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS webk
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git python3 pngquant && rm -rf /var/lib/apt/lists/*
RUN corepack enable pnpm
WORKDIR /webk
COPY webk ./
RUN ./build.sh \
 && find upstream/dist -name '*.map' -delete \
 && rm -f upstream/dist/assets/fonts/tgico.svg upstream/dist/assets/fonts/tgico.ttf upstream/dist/assets/fonts/Roboto-Medium.woff \
 && (find upstream/dist/assets/img/emoji -name '*.png' -print0 | xargs -0 -r -n 100 -P "$(nproc)" pngquant --quality=75-95 --skip-if-larger --ext .png --force || true)

FROM alpine:3.23 AS ffmpeg
ARG FFMPEG_VERSION=8.0.1
RUN apk add --no-cache build-base nasm x264-dev libwebp-dev zlib-dev pkgconf curl xz
WORKDIR /src
RUN curl -fsSL "https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz" | tar -xJ --strip-components=1 \
 && ./configure \
      --prefix=/out \
      --disable-everything \
      --disable-debug \
      --disable-doc \
      --disable-ffplay \
      --disable-ffprobe \
      --disable-network \
      --disable-autodetect \
      --disable-avdevice \
      --enable-zlib \
      --enable-gpl \
      --enable-small \
      --enable-libx264 \
      --enable-libwebp \
      --enable-protocol=file,pipe \
      --enable-demuxer=mov,matroska,avi,gif,image2,image_jpeg_pipe,image_png_pipe,image_webp_pipe,ogg,mp3,wav,flac,aac \
      --enable-muxer=mp4,image2,webp,wav,mjpeg,rawvideo \
      --enable-decoder=h264,hevc,mpeg4,vp8,vp9,mjpeg,png,webp,gif,opus,vorbis,aac,mp3,flac,alac,amrnb,amrwb,pcm_s16le,pcm_s16be,pcm_s24le,pcm_s32le,pcm_f32le,pcm_u8,pcm_alaw,pcm_mulaw,rawvideo \
      --enable-encoder=libx264,aac,libwebp,mjpeg,pcm_s16le \
      --enable-parser=h264,hevc,mpeg4video,vp8,vp9,mjpeg,png,webp,gif,opus,vorbis,aac,mpegaudio,flac \
      --enable-bsf=h264_mp4toannexb,hevc_mp4toannexb,aac_adtstoasc,extract_extradata \
      --enable-filter=scale,format,aresample,aformat,anull,null \
 && make -j"$(nproc)" \
 && make install \
 && strip /out/bin/ffmpeg

FROM golang:1.26-alpine AS build
RUN apk add --no-cache gcc musl-dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY src ./src
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=1 GOMEMLIMIT=2600MiB GOMAXPROCS=2 go build -gcflags="github.com/gotd/td/tg=-N -l -dwarf=false" -ldflags="-s -w" -tags sqlite_fts5 -o /server ./src

FROM alpine:3.23
RUN apk add --no-cache ca-certificates libwebp x264-libs zlib
COPY --from=ffmpeg /out/bin/ffmpeg /usr/local/bin/ffmpeg
WORKDIR /app
COPY --from=build /server .
COPY --from=ui /web/dist web/dist
COPY --from=webk /webk/upstream/dist webk/upstream/dist
COPY examples examples
EXPOSE 8080
ENTRYPOINT ["./server"]
