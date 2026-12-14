FROM golang:1.23-alpine AS build
RUN apk add --no-cache python3
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /crossing-watch .
FROM alpine:3.21
RUN apk add --no-cache ca-certificates python3 && adduser -D -H app
COPY --from=build /crossing-watch /usr/local/bin/crossing-watch
USER app
ENV ADDR=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/crossing-watch"]
