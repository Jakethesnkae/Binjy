FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
COPY web web
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /watchcloud .

FROM node:24-alpine
WORKDIR /app
# Pulls subtitles and their fonts out of video files, so nothing has to be converted to show them.
RUN apk add --no-cache ffmpeg
COPY auth/package.json auth/package-lock.json auth/
RUN npm ci --prefix auth --omit=dev
COPY auth/server.mjs auth/
COPY --from=build /watchcloud .
RUN mkdir /data && chown node /data
ENV DATA_DIR=/data
VOLUME /data
USER node
EXPOSE 8000
CMD ["./watchcloud"]
