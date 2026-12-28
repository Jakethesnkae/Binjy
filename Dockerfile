FROM node:24-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui/*.ts ui/tsconfig.json ./
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
COPY web web
COPY --from=ui /src/web web
ARG VERSION
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /mizly .

FROM node:24-alpine
WORKDIR /app
# Pulls subtitles and their fonts out of video files, so nothing has to be converted to show them.
RUN apk add --no-cache ffmpeg
COPY auth/package.json auth/package-lock.json auth/
RUN npm ci --prefix auth --omit=dev
COPY auth/server.mjs auth/
COPY --from=build /mizly .
COPY nginx.conf .
# The page about Mizly, for mizly.org.
ADD https://github.com/Mizlytv/Mizly-website.git#main:site home
RUN mkdir /data && chown node /data
ENV DATA_DIR=/data
VOLUME /data
USER node
EXPOSE 8000
CMD ["./mizly"]
