# syntax=docker/dockerfile:1
FROM node:24-alpine AS gmt-web
WORKDIR /web
COPY gmt/web/package.json gmt/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY gmt/web/ ./
RUN npm run build && test -s dist/index.html && ls dist/assets/*.js >/dev/null

FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=gmt-web /web/dist/ ./gmt/web/dist/
RUN GMT_REQUIRE_WEB=1 CGO_ENABLED=0 go test -mod=readonly ./gmt/web ./conf -run '^Test(EmbeddedConsole|GMTEnvironmentFile|GMTStartupFlags)$'
RUN mkdir /out && CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ ./battle ./cross ./game ./gate ./gmt

FROM alpine:3.22
WORKDIR /app
COPY --from=builder /out/ /usr/local/bin/
COPY gogs-entrypoint.sh /usr/local/bin/gogs-entrypoint
RUN chmod 755 /usr/local/bin/gogs-entrypoint && mkdir conf && addgroup -S app && adduser -S -G app app
ARG PF_ENV
ENV GOTREE_ENV=${PF_ENV}
RUN case "$PF_ENV" in dev|beta|prod) ;; *) exit 64 ;; esac
COPY --chown=root:app --chmod=0440 conf/pf.${PF_ENV}.yaml /app/conf/pf.${PF_ENV}.yaml
USER app
RUN test -r "conf/pf.$GOTREE_ENV.yaml" && test -s "conf/pf.$GOTREE_ENV.yaml"
ENTRYPOINT ["/usr/local/bin/gogs-entrypoint"]
