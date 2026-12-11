package http

import (
	"context"
	"crypto/tls"
	"crypto/subtle"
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

type rateBucket struct {\n\twindow time.Time\n\tcount int\n}\n\ntype ServerConfig struct {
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

	shutdownTimeout := secondsOrDefault(config.GracefulShutdownTimeoutSec, 10)
	readTimeout := secondsOrDefault(config.ReadTimeoutSec, 15)
	readHeaderTimeout := secondsOrDefault(config.ReadHeaderTimeoutSec, 5)
	writeTimeout := secondsOrDefault(config.WriteTimeoutSec, 30)
	idleTimeout := secondsOrDefault(config.IdleTimeoutSec, 60)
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
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
	if os.Getenv("TLS_MIN_VERSION") == "1.3" {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	} else {
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	return &Server{
		httpServer:      srv,
		router:          router,
		shutdownTimeout: shutdownTimeout,
		certFile:        os.Getenv("TLS_CERT_FILE"),
		keyFile:         os.Getenv("TLS_KEY_FILE"),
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
	_, _ = fmt.Fprintf(w, `{"status":%q}\n`, message)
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

// Start serves TLS directly when TLS_CERT_FILE and TLS_KEY_FILE are set.
// When TLS is terminated by a trusted hosting platform or reverse proxy,
// leave both unset and expose the service only through that HTTPS ingress.
func (ths *Server) Start() error {
	slog.Info("starting HTTP server", "address", ths.httpServer.Addr)
	if (ths.certFile == "") != (ths.keyFile == "") {
		return errors.New("TLS_CERT_FILE and TLS_KEY_FILE must be configured together")
	}

	var err error
	if ths.certFile != "" {
		slog.Info("TLS enabled on application server")
		err = ths.httpServer.ListenAndServeTLS(ths.certFile, ths.keyFile)
	} else {
		slog.Info("TLS is expected to be terminated by the hosting platform ingress")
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

// AddRoute registers an API route with request metadata and JSON defaults.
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
	}(handler)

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
