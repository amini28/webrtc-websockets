FROM golang:1.24 AS builder
WORKDIR /app
COPY . .
RUN go mod download
RUN CGO_ENABLED=0 GOOS=linux go build -o ws-server ./ws-server
RUN CGO_ENABLED=0 GOOS=linux go build -o signaling ./signaling
RUN CGO_ENABLED=0 GOOS=linux go build -o ws-client ./clients/ws-client      
RUN CGO_ENABLED=0 GOOS=linux go build -o webrtc-client ./clients/webrtc-client  
RUN CGO_ENABLED=0 GOOS=linux go build -o idle-connector ./clients/idle-connector 

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /app/ws-server .
COPY --from=builder /app/signaling .
COPY --from=builder /app/ws-client .
COPY --from=builder /app/webrtc-client .
COPY --from=builder /app/idle-connector .
