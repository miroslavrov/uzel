FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM alpine:3.20
RUN adduser -D -u 10001 uzel
COPY --from=build /out/ /usr/local/bin/
USER uzel
EXPOSE 8080
ENTRYPOINT ["uzel"]
CMD ["-config", "/etc/uzel/uzel.yaml"]
