FROM golang:1.25.0-alpine AS builder

# Set a build argument for the minion name. This will be passed by the Makefile.
ARG MINION_NAME

# Set the working directory inside the container
WORKDIR /app

# Install necessary build tools
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build a static, CGO-disabled binary for the specific minion.
# This creates a self-contained executable, perfect for a `scratch` container.
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -trimpath -o /app/${MINION_NAME} ./cmd/${MINION_NAME}

# ---

# Stage 2: The Final, Minimalist Image
FROM alpine:3.22.1

RUN apk add --no-cache openssh
RUN mkdir -p /var/run/sshd

ARG MINION_NAME
# Copy the binary from the 'builder' stage
COPY --from=builder /app/${MINION_NAME} /${MINION_NAME}

CMD ["sleep", "infinity"]
