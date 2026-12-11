FROM golang:1.23-alpine AS build
WORKDIR /src
COPY kikai/http ./kikai/http
COPY kikai/daemon ./kikai/daemon
COPY kikai/sql ./kikai/sql
COPY temochi_impl ./temochi_impl
WORKDIR /src/temochi_impl
RUN go mod download
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/temochi-api .

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/temochi-api /app/temochi-api
COPY --from=build /src/temochi_impl/config /app/config
EXPOSE 8000
USER nonroot:nonroot
ENTRYPOINT ["/app/temochi-api"]
