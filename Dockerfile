# SPDX-License-Identifier: Apache-2.0

# Build arguments for versioning - must be at the top before any FROM
ARG VERSION=1.2.0-dev
ARG BUILD_DATE
ARG VCS_REF

FROM golang:1.27.3-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Export build args as environment variables for the build step
ARG VERSION
ARG BUILD_DATE
ARG VCS_REF

RUN mkdir -p /out \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.version=${VERSION} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.buildTime=${BUILD_DATE} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.vcsRef=${VCS_REF}" \
      -o /out/uptimefoundry ./cmd/uptimefoundry \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.version=${VERSION} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.buildTime=${BUILD_DATE} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.vcsRef=${VCS_REF}" \
      -o /out/uptimefoundry-agent ./cmd/uptimefoundry-agent \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.version=${VERSION} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.buildTime=${BUILD_DATE} -X github.com/onisimchukv/uptimefoundry/cmd/uptimefoundry.vcsRef=${VCS_REF}" \
      -o /out/uptimefoundry-agentctl ./cmd/uptimefoundry-agentctl

FROM gcr.io/distroless/static-debian12:nonroot AS control-plane

COPY --from=build /out/uptimefoundry /usr/local/bin/uptimefoundry
COPY configs/uptimefoundry.example.yaml /etc/uptimefoundry/config.yaml

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/uptimefoundry", "-config", "/etc/uptimefoundry/config.yaml"]

LABEL org.opencontainers.image.title="UptimeFoundry Control Plane"
LABEL org.opencontainers.image.description="Self-hosted AIOps platform for infrastructure operations"
LABEL org.opencontainers.image.version="${VERSION}"
LABEL org.opencontainers.image.revision="${VCS_REF}"
LABEL org.opencontainers.image.created="${BUILD_DATE}"
LABEL org.opencontainers.image.vendor="UptimeFoundry"
LABEL org.opencontainers.image.licenses="Apache-2.0"

FROM gcr.io/distroless/static-debian12:nonroot AS agent

COPY --from=build /out/uptimefoundry-agent /usr/local/bin/uptimefoundry-agent
COPY --from=build /out/uptimefoundry-agentctl /usr/local/bin/uptimefoundry-agentctl

ENTRYPOINT ["/usr/local/bin/uptimefoundry-agent"]

LABEL org.opencontainers.image.title="UptimeFoundry Agent"
LABEL org.opencontainers.image.description="UptimeFoundry agent for infrastructure discovery and operations"
LABEL org.opencontainers.image.version="${VERSION}"
LABEL org.opencontainers.image.revision="${VCS_REF}"
LABEL org.opencontainers.image.created="${BUILD_DATE}"
LABEL org.opencontainers.image.vendor="UptimeFoundry"
LABEL org.opencontainers.image.licenses="Apache-2.0"
