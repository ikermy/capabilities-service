# ── Stage 1: Build ZXing-cpp from source ────────────────────────────────────
FROM debian:bookworm-slim AS zxing-builder

RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates \
        cmake \
        g++ \
        git \
        make \
    && rm -rf /var/lib/apt/lists/*

# ZXing-cpp v2.2.1 — стабильный релиз с поддержкой PDF417.
ARG ZXING_VERSION=v2.2.1
RUN git clone --depth 1 --branch ${ZXING_VERSION} \
        https://github.com/zxing-cpp/zxing-cpp.git /zxing-src

RUN cmake -S /zxing-src -B /zxing-build \
        -DCMAKE_BUILD_TYPE=Release \
        -DBUILD_SHARED_LIBS=ON \
        -DBUILD_EXAMPLES=OFF \
        -DBUILD_BLACKBOX_TESTS=OFF \
        -DBUILD_UNIT_TESTS=OFF \
    && cmake --build /zxing-build --parallel $(nproc) \
    && cmake --install /zxing-build --prefix /zxing-install

# ── Stage 2: Build Go binary ─────────────────────────────────────────────────
FROM golang:1.25-bookworm AS go-builder

RUN apt-get update && apt-get install -y --no-install-recommends \
        g++ \
    && rm -rf /var/lib/apt/lists/*

# Копируем собранную ZXing-cpp из предыдущего этапа.
COPY --from=zxing-builder /zxing-install /usr/local

# Обновляем ldconfig чтобы linker нашёл libZXing.
RUN ldconfig

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=1 — обязательно для PDF417 через ZXing-cpp.
RUN CGO_ENABLED=1 GOOS=linux \
    CGO_CPPFLAGS="-I/usr/local/include" \
    CGO_LDFLAGS="-L/usr/local/lib -lZXing -Wl,-rpath,/usr/local/lib" \
    go build -ldflags="-s -w" -o /capabilities-service ./cmd/server

# ── Stage 3: Runtime ──────────────────────────────────────────────────────────
FROM debian:bookworm-slim AS runtime

RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates \
        libstdc++6 \
        tzdata \
        wget \
    && rm -rf /var/lib/apt/lists/*

# Только runtime shared library.
COPY --from=zxing-builder /zxing-install/lib /usr/local/lib
RUN ldconfig

WORKDIR /app
COPY --from=go-builder /capabilities-service ./capabilities-service

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://localhost:8080/health || exit 1

CMD ["./capabilities-service"]

