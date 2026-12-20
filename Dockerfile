FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod *.go dashboard.html ./
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -o /board .

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /board /board
USER 65532:65532
ENV LISTEN=:8080 TZ=America/Chicago
EXPOSE 8080
ENTRYPOINT ["/board"]
