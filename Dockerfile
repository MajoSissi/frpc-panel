# ---- 构建 WebUI ----
FROM node:24-alpine AS web
RUN corepack enable
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/.npmrc ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# ---- 构建 Go 二进制（内嵌前端）----
FROM golang:1.26-alpine AS go
ARG TARGETARCH
RUN apk add --no-cache curl tar
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/frpc-panel .
# 预置当前平台的官方 frpc 二进制：容器重建后 bin/ 丢失且无外网时也能启动自启动实例
RUN set -eux; \
    arch="${TARGETARCH:-amd64}"; \
    tag="$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/fatedier/frp/releases/latest | sed 's#.*/##')"; \
    ver="${tag#v}"; \
    asset="frp_${ver}_linux_${arch}.tar.gz"; \
    base="https://github.com/fatedier/frp/releases/download/${tag}"; \
    curl -fsSL "$base/frp_sha256_checksums.txt" -o /tmp/sums.txt; \
    want="$(awk -v a="$asset" '$2==a {print $1}' /tmp/sums.txt)"; \
    test -n "$want"; \
    curl -fsSL "$base/$asset" -o /tmp/frp.tgz; \
    echo "$want  /tmp/frp.tgz" | sha256sum -c -; \
    mkdir -p /out/bin/frpc; \
    tar -xzf /tmp/frp.tgz -C /tmp "frp_${ver}_linux_${arch}/frpc"; \
    cp "/tmp/frp_${ver}_linux_${arch}/frpc" /out/bin/frpc/frpc; \
    chmod +x /out/bin/frpc/frpc; \
    echo "$tag" > /out/bin/frpc/version

# ---- 运行镜像 ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go /out/frpc-panel /app/frpc-panel
COPY --from=go /out/bin /app/bin
RUN mkdir -p /app/data
ENV PORT=15656
VOLUME ["/app/data"]
EXPOSE 15656
ENTRYPOINT ["/app/frpc-panel"]
