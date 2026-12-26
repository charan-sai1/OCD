package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteWriteRequiresPairingToken(t *testing.T) {
	s := &Server{mobileToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}
	called := 0
	handler := s.protectRemoteAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusNoContent)
	}))

	unauthorized := httptest.NewRequest(http.MethodPost, "/api/mobile/upload", nil)
	unauthorized.RemoteAddr = "192.168.1.40:4567"
	unauthorizedRec := httptest.NewRecorder()
	handler.ServeHTTP(unauthorizedRec, unauthorized)
	if unauthorizedRec.Code != http.StatusUnauthorized { t.Fatalf("status=%d body=%s", unauthorizedRec.Code, unauthorizedRec.Body.String()) }

	privateRead := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	privateRead.RemoteAddr = "192.168.1.40:4567"
	privateReadRec := httptest.NewRecorder()
	handler.ServeHTTP(privateReadRec, privateRead)
	if privateReadRec.Code != http.StatusUnauthorized { t.Fatalf("private read status=%d", privateReadRec.Code) }

	authorized := httptest.NewRequest(http.MethodPost, "/api/mobile/upload", nil)
	authorized.RemoteAddr = "192.168.1.40:4567"
	authorized.Header.Set("X-OCD-Token", s.mobileToken)
	authorizedRec := httptest.NewRecorder()
	handler.ServeHTTP(authorizedRec, authorized)
	if authorizedRec.Code != http.StatusNoContent { t.Fatalf("status=%d body=%s", authorizedRec.Code, authorizedRec.Body.String()) }

	loopback := httptest.NewRequest(http.MethodPost, "/api/phone/import", nil)
	loopback.RemoteAddr = "127.0.0.1:4567"
	loopbackRec := httptest.NewRecorder()
	handler.ServeHTTP(loopbackRec, loopback)
	if loopbackRec.Code != http.StatusNoContent { t.Fatalf("loopback status=%d", loopbackRec.Code) }
	if called != 2 { t.Fatalf("handler called %d times, want 2", called) }
}

func TestMobilePairingTokenOnlyRevealedToLoopback(t *testing.T) {
	s := &Server{mobileToken: "pairing-secret"}
	remote := httptest.NewRequest(http.MethodGet, "/api/mobile/pairing", nil)
	remote.RemoteAddr = "192.168.1.40:4567"
	remoteRec := httptest.NewRecorder()
	s.mobilePairing(remoteRec, remote)
	if remoteRec.Code != http.StatusForbidden { t.Fatalf("remote status=%d", remoteRec.Code) }

	local := httptest.NewRequest(http.MethodGet, "/api/mobile/pairing", nil)
	local.RemoteAddr = "127.0.0.1:4567"
	localRec := httptest.NewRecorder()
	s.mobilePairing(localRec, local)
	if localRec.Code != http.StatusOK { t.Fatalf("local status=%d", localRec.Code) }
	if !strings.Contains(localRec.Body.String(), "pairing-secret") { t.Fatal("local pairing token missing from response") }
}

func TestMobileTokenIsPersistedAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	first := loadMobileToken(dir)
	second := loadMobileToken(dir)
	if len(first) != 64 { t.Fatalf("token length=%d, want 64", len(first)) }
	if first != second { t.Fatal("mobile token changed across restarts") }
	if _, err := os.Stat(filepath.Join(dir, "mobile.token")); err != nil { t.Fatal(err) }
}


func TestRotatingTokenRevokesPreviousDeviceToken(t *testing.T) {
	dir := t.TempDir()
	s := &Server{cfg: Config{DataDir: dir}, mobileToken: "old-token"}
	next, err := s.rotateMobileToken()
	if err != nil { t.Fatal(err) }
	if next == "" || next == "old-token" || len(next) != 64 { t.Fatalf("invalid rotated token %q", next) }

	handler := s.protectRemoteAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	oldRequest := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	oldRequest.RemoteAddr = "192.168.1.40:4567"
	oldRequest.Header.Set("X-OCD-Token", "old-token")
	oldResponse := httptest.NewRecorder()
	handler.ServeHTTP(oldResponse, oldRequest)
	if oldResponse.Code != http.StatusUnauthorized { t.Fatalf("old token status=%d", oldResponse.Code) }

	newRequest := httptest.NewRequest(http.MethodGet, "/api/photos", nil)
	newRequest.RemoteAddr = "192.168.1.40:4567"
	newRequest.Header.Set("X-OCD-Token", next)
	newResponse := httptest.NewRecorder()
	handler.ServeHTTP(newResponse, newRequest)
	if newResponse.Code != http.StatusNoContent { t.Fatalf("new token status=%d", newResponse.Code) }
}


func TestLoopbackAPIRejectsCrossOriginBrowserRequests(t *testing.T) {
	s := &Server{}
	called := false
	handler := s.protectRemoteAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	crossSite := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/api/dedupe/quarantine", nil)
	crossSite.Host = "127.0.0.1:8090"
	crossSite.RemoteAddr = "127.0.0.1:4567"
	crossSite.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, crossSite)
	if response.Code != http.StatusForbidden { t.Fatalf("cross-origin status=%d body=%s", response.Code, response.Body.String()) }
	if called { t.Fatal("cross-origin request reached API handler") }

	sameSite := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/api/dedupe/quarantine", nil)
	sameSite.Host = "127.0.0.1:8090"
	sameSite.RemoteAddr = "127.0.0.1:4567"
	sameSite.Header.Set("Origin", "http://127.0.0.1:8090")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, sameSite)
	if response.Code != http.StatusNoContent { t.Fatalf("same-origin status=%d", response.Code) }
	if !called { t.Fatal("same-origin request did not reach API handler") }
}
