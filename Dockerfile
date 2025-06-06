FROM golang:1.24.4-alpine3.22
WORKDIR /usr/src/app
ENV CGO_ENABLED=1
COPY go.mod go.sum ./
RUN apk update && apk add --no-cache build-base
RUN go mod download
COPY . .
RUN go build -o . ./... && mv agent-browser /usr/bin/app
EXPOSE 8080
CMD ["app"]
