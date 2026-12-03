# syntax=docker/dockerfile:1
FROM golang:1.27.4 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X myblog/internal/version.Version=${VERSION} -X myblog/internal/version.Commit=${COMMIT} -X myblog/internal/version.Date=${DATE}" \
    -o /out/blog ./cmd/blog

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/blog /blog
ENV BLOG_DATA_DIR=/data \
    BLOG_THEMES_DIR=/themes \
    BLOG_ADDR=0.0.0.0:8917
EXPOSE 8917
VOLUME ["/data", "/themes"]
ENTRYPOINT ["/blog", "serve"]
