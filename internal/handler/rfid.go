package handler

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"crypto/rand"

	"github.com/gin-gonic/gin"

	"sparepart-mgmt/internal/repository"
)

var (
	sseHub   = make(map[string]chan string)
	sseHubMu sync.Mutex
)

func registerSSE(sessionID string) chan string {
	ch := make(chan string, 10)
	sseHubMu.Lock()
	sseHub[sessionID] = ch
	sseHubMu.Unlock()
	return ch
}

func unregisterSSE(sessionID string) {
	sseHubMu.Lock()
	if ch, ok := sseHub[sessionID]; ok {
		close(ch)
		delete(sseHub, sessionID)
	}
	sseHubMu.Unlock()
}

func pushSSE(sessionID, eventType, data string) {
	sseHubMu.Lock()
	ch, ok := sseHub[sessionID]
	sseHubMu.Unlock()
	if !ok {
		return
	}
	msg := fmt.Sprintf("event: %s\ndata: %s\n\n", eventType, data)
	select {
	case ch <- msg:
	default:
	}
}

// CreateRFIDSession creates a new identification-transport session.
// Despite the name, this is now used purely to carry fingerprint/NIK
// identification events (biometric_ok, biometric_error, etc.) to the
// browser — decoupled from any actual RFID hardware, which is abandoned.
// POST /api/rfid/session
func CreateRFIDSession(c *gin.Context) {
	userID, _, _, _ := GetSessionUser(c)

	sessionID := generateSessionID()
	expiresAt := time.Now().Add(30 * time.Minute)

	_, err := repository.CreateRFIDSession(sessionID, userID, expiresAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat sesi RFID"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"session_id": sessionID,
		"expires_at": expiresAt.Format(time.RFC3339),
	})
}

// StreamRFID streams identification events (biometric_ok/biometric_error/
// fingerprint_cancelled) to the browser over SSE. Same note as above —
// name is legacy, purpose is now purely identity transport.
// GET /api/rfid/stream?session_id=...
func StreamRFID(c *gin.Context) {
	sessionID := c.Query("session_id")
	if sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "session_id wajib diisi"})
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	ch := registerSSE(sessionID)
	defer unregisterSSE(sessionID)

	fmt.Fprintf(c.Writer, "event: connected\ndata: {\"session_id\":\"%s\"}\n\n", sessionID)
	c.Writer.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	clientGone := c.Request.Context().Done()

	for {
		select {
		case <-clientGone:
			return

		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprint(c.Writer, msg)
			c.Writer.Flush()

		case <-ticker.C:
			fmt.Fprintf(c.Writer, ": heartbeat\n\n")
			c.Writer.Flush()
		}
	}
}

func generateSessionID() string {
	return "fmid-" + rand.Text()
}
