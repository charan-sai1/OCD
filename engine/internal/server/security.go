package server

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func generateMobileToken(dataDir string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil { return "", err }
	token := hex.EncodeToString(raw)
	if err := os.MkdirAll(dataDir, 0o700); err != nil { return "", err }
	if err := writeFileAtomic(filepath.Join(dataDir, "mobile.token"), []byte(token+"\n"), 0o600); err != nil {
		return "", err
	}
	return token, nil
}

func loadMobileToken(dataDir string) string {
	path := filepath.Join(dataDir, "mobile.token")
	if b, err := os.ReadFile(path); err == nil {
		token := strings.TrimSpace(string(b))
		if len(token) == 64 {
			if _, decodeErr := hex.DecodeString(token); decodeErr == nil { return token }
		}
	}
	token, _ := generateMobileToken(dataDir)
	return token
}

func (s *Server) rotateMobileToken() (string, error) {
	token, err := generateMobileToken(s.cfg.DataDir)
	if err != nil { return "", err }
	s.mu.Lock()
	s.mobileToken = token
	s.mu.Unlock()
	return token, nil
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
			// Browsers attach Origin to cross-site state-changing requests.
			// Reject those before the loopback exemption so a random website
			// cannot trigger local quarantine/import actions via CSRF.
			if origin := r.Header.Get("Origin"); origin != "" && !sameOriginHost(origin, r.Host) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request blocked"})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		provided := r.Header.Get("X-OCD-Token")
		s.mu.Lock()
		expected := s.mobileToken
		s.mu.Unlock()
		if expected == "" || !hmac.Equal([]byte(provided), []byte(expected)) {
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
	s.mu.Lock()
	token := s.mobileToken
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

func (s *Server) mobilePairingRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isLoopbackRequest(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "open OCD on the computer itself to rotate the pairing token"})
		return
	}
	token, err := s.rotateMobileToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "rotated": true})
}


func sameOriginHost(origin, host string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return strings.EqualFold(parsed.Host, host)
}
