package http

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestProtectedRouteRequiresBearerToken(t *testing.T) {
	t.Setenv("API_BEARER_TOKEN", "0123456789abcdef0123456789abcdef")
	t.Setenv("API_RATE_LIMIT_PER_MINUTE", "10")
	server := NewHTTPServer(ServerConfig{})
	server.AddRoute(http.MethodGet, "/private", "private", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	unauthorized := httptest.NewRequest(http.MethodGet, "/private", nil)
	unauthorized.RemoteAddr = "192.0.2.10:1234"
	unauthorizedResponse := httptest.NewRecorder()
	server.httpServer.Handler.ServeHTTP(unauthorizedResponse, unauthorized)
	if unauthorizedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", unauthorizedResponse.Code)
	}

	authorized := httptest.NewRequest(http.MethodGet, "/private", nil)
	authorized.RemoteAddr = "192.0.2.10:1234"
	authorized.Header.Set("Authorization", "Bearer "+os.Getenv("API_BEARER_TOKEN"))
	authorizedResponse := httptest.NewRecorder()
	server.httpServer.Handler.ServeHTTP(authorizedResponse, authorized)
	if authorizedResponse.Code != http.StatusNoContent {
		t.Fatalf("expected 204 with valid bearer token, got %d", authorizedResponse.Code)
	}
}

func TestProtectedRouteRateLimit(t *testing.T) {
	t.Setenv("API_BEARER_TOKEN", "")
	t.Setenv("API_RATE_LIMIT_PER_MINUTE", "1")
	server := NewHTTPServer(ServerConfig{})
	server.AddRoute(http.MethodGet, "/limited", "limited", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	for i, expected := range []int{http.StatusNoContent, http.StatusTooManyRequests} {
		request := httptest.NewRequest(http.MethodGet, "/limited", nil)
		request.RemoteAddr = "192.0.2.20:1234"
		response := httptest.NewRecorder()
		server.httpServer.Handler.ServeHTTP(response, request)
		if response.Code != expected {
			t.Fatalf("request %d: expected %d, got %d", i+1, expected, response.Code)
		}
	}
}

func TestHealthEndpointDoesNotRequireBearerToken(t *testing.T) {
	t.Setenv("API_BEARER_TOKEN", "0123456789abcdef0123456789abcdef")
	server := NewHTTPServer(ServerConfig{})
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	response := httptest.NewRecorder()
	server.httpServer.Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected health endpoint 200, got %d", response.Code)
	}
}
