FROM public.ecr.aws/docker/library/golang:1.26.8-bookworm@sha256:dc9ad6c05acc7a88e5b71bde60a5fe3bd4b9f0db209011711b464107438a8107 AS build
WORKDIR /src
ARG MINIO_RELEASE=RELEASE.2025-09-07T16-13-09Z
ARG MINIO_SHA256=c9598dcce3440977e79f787f2ba0e7e4d92c8d556bd51e7cef3785bafd6635f3
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    curl -fsSL "https://codeload.github.com/minio/minio/tar.gz/refs/tags/${MINIO_RELEASE}" -o /tmp/minio.tgz && \
    echo "${MINIO_SHA256}  /tmp/minio.tgz" | sha256sum --check && \
    tar -xzf /tmp/minio.tgz --strip-components=1 && \
    CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY='https://proxy.golang.org|https://goproxy.cn' \
        go build -mod=readonly -trimpath -ldflags "-X github.com/minio/minio/cmd.ReleaseTag=${MINIO_RELEASE}" -o /out/minio .

COPY apps/api/cmd/httpcheck/main.go /tmp/httpcheck.go
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o /out/httpcheck /tmp/httpcheck.go

FROM public.ecr.aws/docker/library/debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN mkdir -p /data /minio-config && chown -R 10001:10001 /data /minio-config
COPY --from=build /out/minio /usr/local/bin/minio
COPY --from=build /out/httpcheck /usr/local/bin/httpcheck
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/minio"]
CMD ["server", "--address", ":9000", "--console-address", ":9001", "--config-dir", "/minio-config", "--certs-dir", "/minio-config/certs", "/data"]
