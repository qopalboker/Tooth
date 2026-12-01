FROM public.ecr.aws/docker/library/golang:1.26.8-bookworm@sha256:dc9ad6c05acc7a88e5b71bde60a5fe3bd4b9f0db209011711b464107438a8107 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY apps/api/go.mod apps/api/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY apps/api .
ARG GO_BUILD_TAGS=
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for component in api worker db httpcheck; do \
      go build -mod=readonly -trimpath -tags="${GO_BUILD_TAGS}" -o "/out/bita-${component}" "./cmd/${component}" || exit 1; \
    done

FROM scratch
WORKDIR /app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ ./
USER 10001:10001
CMD ["/app/bita-api"]
