package http

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/julienschmidt/httprouter"
)

type Server struct {
	httpServer      *http.Server
	router          *httprouter.Router
	shutdownTimeout time.Duration
	certFile        string
	keyFile         string
	apiToken        []byte
	rateLimit       int
	rateMu          sync.Mutex
	rateBuckets     map[string]rateBucket
}

type rateBucket struct {
	window time.Time
	count  int
}

type ServerConfig struct {
	GracefulShutdownTimeoutSec uint8
	ReadTimeoutSec             uint16
	ReadHeaderTimeoutSec       uint16
	WriteTimeoutSec            uint16
	IdleTimeoutSec             uint16
	MaxHeaderBytes             int
}

func NewHTTPServer(config ServerConfig) *Server {
	port := os.Getenv("HTTP_SERVER_PORT")
	if port == "" {
		port = DEFAULT_HTTP_SERVER_PORT
	}
	if !regexp.MustCompile(`^[1-9][0-9]{0,4}$`).MatchString(port) {
		slog.Warn("invalid HTTP_SERVER_PORT; using default", "value", port)
		port = DEFAULT_HTTP_SERVER_PORT
	} else if n, _ := strconv.Atoi(port); n > 65535 {
		slog.Warn("HTTP_SERVER_PORT is outside valid range; using default", "value", port)
		port = DEFAULT_HTTP_SERVER_PORT
	}

	maxHeaderBytes := config.MaxHeaderBytes
	if maxHeaderBytes <= 0 {
		maxHeaderBytes = 1 << 20
	}
	router := httprouter.New()
	router.GET("/healthz", func(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
		writeHealth(w, http.StatusOK, "ok")
	})
	router.HEAD("/healthz", func(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
		w.WriteHeader(http.StatusOK)
	})
	router.GET("/readyz", func(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
		writeHealth(w, http.StatusOK, "ready")
	})

	srv := &http.Server{
		Addr:              net.JoinHostPort("0.0.0.0", port),
		Handler:           securityHeaders(requestMetadata(router)),
		ReadTimeout:       secondsOrDefault(config.ReadTimeoutSec, 15),
		ReadHeaderTimeout: secondsOrDefault(config.ReadHeaderTimeoutSec, 5),
		WriteTimeout:      secondsOrDefault(config.WriteTimeoutSec, 30),
		IdleTimeout:       secondsOrDefault(config.IdleTimeoutSec, 60),
		MaxHeaderBytes:    maxHeaderBytes,
	}
	minTLS := uint16(tls.VersionTLS12)
	if os.Getenv("TLS_MIN_VERSION") == "1.3" {
		minTLS = tls.VersionTLS13
	}
	srv.TLSConfig = &tls.Config{MinVersion: minTLS}

	rateLimit := 120
	if configured := os.Getenv("API_RATE_LIMIT_PER_MINUTE"); configured != "" {
		if n, err := strconv.Atoi(configured); err == nil && n > 0 && n <= 10000 {
			rateLimit = n
		} else {
			slog.Warn("invalid API_RATE_LIMIT_PER_MINUTE; using default", "value", configured)
		}
	}
	return &Server{
		httpServer:      srv,
		router:          router,
		shutdownTimeout: secondsOrDefault(uint16(config.GracefulShutdownTimeoutSec), 10),
		certFile:        os.Getenv("TLS_CERT_FILE"),
		keyFile:         os.Getenv("TLS_KEY_FILE"),
		apiToken:        []byte(os.Getenv("API_BEARER_TOKEN")),
		rateLimit:       rateLimit,
		rateBuckets:     make(map[string]rateBucket),
	}
}

func secondsOrDefault(value uint16, fallback int) time.Duration {
	if value == 0 {
		return time.Duration(fallback) * time.Second
	}
	return time.Duration(value) * time.Second
}

func writeHealth(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": message})
}

func requestMetadata(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if len(requestID) == 0 || len(requestID) > 128 {
			requestID = uuid.NewString()
		}
		ctx := context.WithValue(r.Context(), REQUEST_ID_CONTEXT_KEY, requestID)
		ctx = context.WithValue(ctx, REQUEST_PATH_CONTEXT_KEY, r.URL.Path)
		ctx = context.WithValue(ctx, REQUEST_METHOD_CONTEXT_KEY, r.Method)
		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// Start serves TLS directly when certificate and key paths are configured.
// Otherwise HTTPS must be terminated by a trusted hosting ingress.
func (ths *Server) Start() error {
	if (ths.certFile == "") != (ths.keyFile == "") {
		return errors.New("TLS_CERT_FILE and TLS_KEY_FILE must be configured together")
	}
	slog.Info("starting HTTP server", "address", ths.httpServer.Addr)
	var err error
	if ths.certFile != "" {
		err = ths.httpServer.ListenAndServeTLS(ths.certFile, ths.keyFile)
	} else {
		slog.Info("TLS must be terminated by the hosting platform ingress")
		err = ths.httpServer.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("failed listening and serving: %w", err)
	}
	return nil
}

func (ths *Server) Stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), ths.shutdownTimeout)
	defer cancel()
	if err := ths.httpServer.Shutdown(ctx); err != nil {
		_ = ths.httpServer.Close()
		return fmt.Errorf("failed shutting down HTTP server: %w", err)
	}
	slog.Info("HTTP server stopped gracefully")
	return nil
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func (ths *Server) protect(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(ths.apiToken) > 0 {
			auth := r.Header.Get("Authorization")
			provided := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
			if !strings.HasPrefix(auth, "Bearer ") ||
				subtle.ConstantTimeCompare([]byte(provided), ths.apiToken) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeJSONError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		if !ths.allowRequest(r.RemoteAddr) {
			w.Header().Set("Retry-After", "60")
			writeJSONError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		handler.ServeHTTP(w, r)
	})
}

// Uses RemoteAddr and deliberately ignores client-supplied forwarded headers.
// Configure rate limiting at the trusted ingress as well when running behind a proxy.
func (ths *Server) allowRequest(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	now := time.Now()
	ths.rateMu.Lock()
	defer ths.rateMu.Unlock()
	bucket, exists := ths.rateBuckets[host]
	if !exists && len(ths.rateBuckets) >= 10000 {
		return false
	}
	if bucket.window.IsZero() || now.Sub(bucket.window) >= time.Minute {
		bucket = rateBucket{window: now}
	}
	if bucket.count >= ths.rateLimit {
		ths.rateBuckets[host] = bucket
		return false
	}
	bucket.count++
	ths.rateBuckets[host] = bucket
	if len(ths.rateBuckets) > 10000 {
		for key, value := range ths.rateBuckets {
			if now.Sub(value.window) >= 2*time.Minute {
				delete(ths.rateBuckets, key)
			}
		}
	}
	return true
}

// AddRoute registers an authenticated, rate-limited API route with JSON defaults.
func (ths *Server) AddRoute(method string, path string, handlerName string, handler http.Handler) {
	newHandler := func(h http.Handler) httprouter.Handle {
		return func(w http.ResponseWriter, r *http.Request, _ httprouter.Params) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			ctx := context.WithValue(r.Context(), REQUEST_HANDLER_CONTEXT_KEY, handlerName)
			slog.LogAttrs(ctx, slog.LevelInfo, "receiving HTTP request",
				slog.String("requestID", fmt.Sprint(ctx.Value(REQUEST_ID_CONTEXT_KEY))),
				slog.String("path", r.URL.Path),
				slog.String("method", r.Method),
				slog.String("handler", handlerName))
			h.ServeHTTP(w, r.WithContext(ctx))
		}
	}(ths.protect(handler))

	switch method {
	case http.MethodPost:
		ths.router.POST(path, newHandler)
	case http.MethodGet:
		ths.router.GET(path, newHandler)
	case http.MethodPut:
		ths.router.PUT(path, newHandler)
	case http.MethodPatch:
		ths.router.PATCH(path, newHandler)
	case http.MethodDelete:
		ths.router.DELETE(path, newHandler)
	default:
		slog.Warn("ignoring unsupported HTTP method", "method", method)
	}
}
