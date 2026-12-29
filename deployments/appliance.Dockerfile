FROM node:26.5.0-bookworm@sha256:219fc9da91e7f29a9f32290ff598cdf8886fd68f421ff515c8f93434da39a271 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY web/*.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -tags webassets -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -o /out/ ./cmd/worker ./cmd/migrate ./cmd/owner-setup

FROM postgres:19.0@sha256:a3b48114862b375a73475637947e96ac529f8833eb805f85e9b3c7257e5f03e8
COPY --from=build /out/ /opt/gao/bin/
COPY deployments/appliance-entrypoint.sh /opt/gao/start
COPY deployments/appliance-oauth.sh /opt/gao/oauth
COPY deployments/appliance-storage.sh /opt/gao/storage
COPY deployments/appliance-healthcheck.sh /opt/gao/healthcheck
ENV PGDATA=/var/lib/postgresql/appliance
STOPSIGNAL SIGTERM
ENTRYPOINT ["/bin/bash", "/opt/gao/start"]
