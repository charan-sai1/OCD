package server

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"strings"
	"path/filepath"
	"strings"
)

func loadMobileToken(dataDir string) string {
	path := filepath.Join(dataDir, "mobile.token")
	if b, err := os.ReadFile(path); err == nil {
		token := strings.TrimSpace(string(b))
		if len(token) >= 64 { return token }
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil { return "" }
	token := hex.EncodeToString(raw)
	_ = os.MkdirAll(dataDir, 0o700)
	_ = writeFileAtomic(path, []byte(token+"\n"), 0o600)
	return token
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil { host = strings.Trim(r.RemoteAddr, "[]") }
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// protectRemoteAPI keeps the desktop's loopback UI working while requiring a
// pairing token for all remote API access. Media reads are private too.
func (s *Server) protectRemoteAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/version" && r.Method == http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/api/mobile/pairing" && r.Method == http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		if isLoopbackRequest(r) {
			next.ServeHTTP(w, r)
			return
		}
		provided := r.Header.Get("X-OCD-Token")
		if s.mobileToken == "" || !hmac.Equal([]byte(provided), []byte(s.mobileToken)) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "pair this device with OCD to access your private library"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) mobilePairing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isLoopbackRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "open OCD on the computer itself to reveal the pairing token"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": s.mobileToken})
}
