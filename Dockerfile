FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build

ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY sdk/go/go.mod ./sdk/go/go.mod
RUN go mod download github.com/jackc/pgx/v5 github.com/pressly/goose/v3

COPY infra/cloud-edge/build-revision.txt ./cloud-revision.txt
COPY cmd/compozy-cloud ./cmd/compozy-cloud
COPY internal/cloud ./internal/cloud
COPY internal/remoteproto ./internal/remoteproto
COPY internal/redact ./internal/redact
COPY internal/actor ./internal/actor
COPY internal/uilocale ./internal/uilocale
COPY packages/i18n/native.go ./packages/i18n/native.go
COPY packages/i18n/src/locale-registry.json ./packages/i18n/src/locale-registry.json
COPY packages/i18n/messages/native_admin ./packages/i18n/messages/native_admin
COPY packages/i18n/messages/native_cloud ./packages/i18n/messages/native_cloud
COPY packages/i18n/messages/native_cloud_error ./packages/i18n/messages/native_cloud_error
COPY packages/i18n/messages/native_cloud_mail ./packages/i18n/messages/native_cloud_mail
COPY packages/i18n/messages/native_oauth ./packages/i18n/messages/native_oauth
COPY packages/brand/cloud_assets.go ./packages/brand/cloud_assets.go
COPY packages/brand/public/brand/visuals/swarm-1280.jpg packages/brand/public/brand/visuals/swarm-portrait-1280.jpg ./packages/brand/public/brand/visuals/
COPY packages/brand/public/brand/visuals/cone-1280.jpg packages/brand/public/brand/visuals/cone-portrait-1280.jpg ./packages/brand/public/brand/visuals/
COPY packages/brand/public/brand/visuals/converge-1280.jpg packages/brand/public/brand/visuals/converge-portrait-1280.jpg ./packages/brand/public/brand/visuals/
COPY packages/brand/public/brand/svg/compozy-wordmark-white.svg ./packages/brand/public/brand/svg/
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -X main.cloudRevision=$(cat cloud-revision.txt)" -o /out/compozy-cloud ./cmd/compozy-cloud

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/compozy-cloud /usr/local/bin/compozy-cloud
COPY LICENSE /licenses/MIT
COPY cmd/compozy-cloud/LICENSE /licenses/FSL-1.1-MIT
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/compozy-cloud"]
CMD ["serve"]
