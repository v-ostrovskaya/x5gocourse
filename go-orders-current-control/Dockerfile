FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY . .
RUN go mod download && CGO_ENABLED=0 go build -trimpath -o /out/orders-api ./cmd/api
RUN CGO_ENABLED=0 GOBIN=/out go install github.com/pressly/goose/v3/cmd/goose@v3.30.2

FROM alpine:3.21
RUN addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=build /out/orders-api /usr/local/bin/orders-api
COPY --from=build /out/goose /usr/local/bin/goose
COPY migrations ./migrations
USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/orders-api"]
