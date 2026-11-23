package handler

import (
	"fmt"
	"sparepart-mgmt/internal/model"
	"sparepart-mgmt/internal/repository"
	"time"

	"github.com/gin-gonic/gin"
)

// GET /api/scan-session/station/:station_id/stream
func StreamStationEvents(c *gin.Context) {
	stationID := c.Param("station_id")

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	key := stationSSEKey(stationID)
	ch := registerSSE(key)
	defer unregisterSSE(key)

	// Send current state immediately on connect, so a PDT that loads
	// mid-session doesn't have to wait for the next event to know what's going on.
	sess, err := repository.GetActiveOrExpiredScanSession(stationID)
	if err == nil && sess != nil {
		resolved, _ := resolveScanSession(sess.ID)
		if resolved != nil {
			pushStationSnapshot(stationID, resolved)
		}
	} else {
		fmt.Fprintf(c.Writer, "event: idle\ndata: {}\n\n")
		c.Writer.Flush()
	}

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

func stationSSEKey(stationID string) string {
	return "station-" + stationID
}

// pushStationSnapshot sends the full current state to a station's stream —
// used both on new PDT connect and whenever the session changes meaningfully.
func pushStationSnapshot(stationID string, sess *model.ScanSession) {
	if sess == nil {
		return
	}
	items, _ := repository.GetScanSessionItems(sess.ID)
	payload := gin.H{
		"status":      sess.Status,
		"session_id":  sess.ID,
		"expires_at":  sess.ExpiresAt.Format(time.RFC3339),
		"worker_name": sess.WorkerName,
		"worker_nik":  sess.WorkerNIK,
		"items":       items,
	}
	pushSSE(stationSSEKey(stationID), "session_update", mustJSON(payload))
}

func pushStationIdle(stationID string) {
	pushSSE(stationSSEKey(stationID), "idle", "{}")
}
