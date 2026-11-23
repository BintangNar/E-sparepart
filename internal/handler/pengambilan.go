package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"sparepart-mgmt/internal/model"
	"sparepart-mgmt/internal/repository"
	"sparepart-mgmt/internal/service"
)

func ShowPengambilanForm(c *gin.Context) {
	userID, _, _, _ := GetSessionUser(c)
	renderTemplate(c, "pengambilan/form.html", gin.H{
		"Title":         "Pengambilan Sparepart",
		"Divisions":     []string{"MTC1", "MTC2", "UTL", "BM"},
		"CurrentUserID": userID,
	})
}

// ---------------------------------------------------------------------
// Scan session lifecycle
// ---------------------------------------------------------------------

// POST /api/scan-session/start
func StartScanSession(c *gin.Context) {
	userID, _, _, _ := GetSessionUser(c)

	var req struct {
		StationID  string `json:"station_id"`
		WorkerName string `json:"worker_name"`
		WorkerNIK  string `json:"worker_nik"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.StationID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "station_id wajib diisi"})
		return
	}

	existing, err := repository.GetActiveScanSession(req.StationID)
	if err == nil && existing != nil {
		c.JSON(http.StatusConflict, gin.H{
			"error":               fmt.Sprintf("Station %s sudah memiliki sesi aktif", req.StationID),
			"existing_session_id": existing.ID,
		})
		return
	}

	expiresAt := time.Now().Add(30 * time.Minute)
	sessionID, err := repository.CreateScanSession(req.StationID, userID, req.WorkerName, req.WorkerNIK, expiresAt)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuat sesi"})
		return
	}

	sess, _ := repository.GetScanSessionByID(sessionID)
	pushStationSnapshot(req.StationID, sess)

	c.JSON(http.StatusOK, gin.H{
		"session_id": sessionID,
		"station_id": req.StationID,
		"expires_at": expiresAt.Format(time.RFC3339),
		"status":     "active",
	})
}

// GET /api/scan-session/station/:station_id/current
func GetCurrentScanSession(c *gin.Context) {
	stationID := c.Param("station_id")

	sess, err := repository.GetActiveOrExpiredScanSession(stationID)
	if err != nil || sess == nil {
		c.JSON(http.StatusOK, gin.H{"status": "none"})
		return
	}

	resolved, err := resolveScanSession(sess.ID)
	if err != nil || resolved == nil {
		c.JSON(http.StatusOK, gin.H{"status": "none"})
		return
	}

	items, _ := repository.GetScanSessionItems(resolved.ID)

	c.JSON(http.StatusOK, gin.H{
		"status":     resolved.Status,
		"session_id": resolved.ID,
		"expires_at": resolved.ExpiresAt.Format(time.RFC3339),
		"started_by": resolved.StartedBy,
		"items":      items,
	})
}

// POST /api/scan-session/:session_id/items
func AddScanSessionItem(c *gin.Context) {
	sessionID, _ := strconv.Atoi(c.Param("session_id"))

	var req struct {
		SparepartID int `json:"sparepart_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.SparepartID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "sparepart_id wajib diisi"})
		return
	}

	sess, err := repository.GetScanSessionByID(sessionID)
	if err != nil || sess == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sesi tidak ditemukan"})
		return
	}
	if sess.Status != "active" {
		c.JSON(http.StatusOK, gin.H{
			"status": "rejected", "reason": "session_inactive",
			"message": "Sesi sudah berakhir. Tidak bisa menambah item.",
		})
		return
	}

	sp, err := repository.GetSparepartByID(req.SparepartID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Sparepart tidak ditemukan"})
		return
	}
	if sp.Stok == 0 {
		c.JSON(http.StatusOK, gin.H{
			"status": "rejected", "reason": "zero_stock",
			"message": fmt.Sprintf("Stok %s sudah habis (0). Tidak dapat direquest.", sp.NamaItem),
		})
		return
	}

	item, wasCapped, err := repository.UpsertScanSessionItem(sessionID, sp)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menambah item"})
		return
	}

	pushSSE(scanSessionSSEKey(sessionID), "item_updated", mustJSON(item))

	if resolved, _ := resolveScanSession(sessionID); resolved != nil {
		pushStationSnapshot(sess.StationID, resolved)
	}

	if wasCapped {
		c.JSON(http.StatusOK, gin.H{
			"status": "ok", "item": item,
			"warning": fmt.Sprintf("Stok hanya tersedia %d pcs. Jumlah sudah maksimal.", sp.Stok),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok", "item": item})
}

// PATCH /api/scan-session/:session_id/items/:item_id
func UpdateScanSessionItem(c *gin.Context) {
	sessionID, _ := strconv.Atoi(c.Param("session_id"))
	itemID, _ := strconv.Atoi(c.Param("item_id"))

	var req struct {
		Jumlah int `json:"jumlah"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Jumlah < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "jumlah tidak valid"})
		return
	}

	sess, err := resolveScanSession(sessionID)
	if err != nil || sess == nil || (sess.Status != "active" && sess.Status != "expired") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi tidak dapat diubah"})
		return
	}

	item, err := repository.GetScanSessionItemByID(itemID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Item tidak ditemukan"})
		return
	}

	sp, err := repository.GetSparepartByID(item.SparepartID)
	if err == nil && req.Jumlah > sp.Stok {
		c.JSON(http.StatusOK, gin.H{
			"status": "rejected", "reason": "exceeds_stock",
			"message": fmt.Sprintf("Stok hanya tersedia %d pcs.", sp.Stok),
		})
		return
	}

	if err := repository.UpdateScanSessionItemQty(itemID, req.Jumlah); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal mengubah jumlah"})
		return
	}

	updated, _ := repository.GetScanSessionItemByID(itemID)
	pushSSE(scanSessionSSEKey(sessionID), "item_updated", mustJSON(updated))
	pushStationSnapshot(sess.StationID, sess)

	c.JSON(http.StatusOK, gin.H{"status": "ok", "item": updated})
}

// DELETE /api/scan-session/:session_id/items/:item_id
func RemoveScanSessionItem(c *gin.Context) {
	sessionID, _ := strconv.Atoi(c.Param("session_id"))
	itemID, _ := strconv.Atoi(c.Param("item_id"))

	sess, err := resolveScanSession(sessionID)
	if err != nil || sess == nil || (sess.Status != "active" && sess.Status != "expired") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi tidak dapat diubah"})
		return
	}

	if err := repository.DeleteScanSessionItem(itemID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal menghapus item"})
		return
	}

	pushSSE(scanSessionSSEKey(sessionID), "item_removed", fmt.Sprintf(`{"item_id":%d}`, itemID))
	if resolved, _ := resolveScanSession(sessionID); resolved != nil {
		pushStationSnapshot(sess.StationID, resolved)
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// POST /api/scan-session/:session_id/discard
func DiscardScanSession(c *gin.Context) {
	sessionID, _ := strconv.Atoi(c.Param("session_id"))

	sess, err := resolveScanSession(sessionID)
	if err != nil || sess == nil || sess.Status != "expired" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Sesi tidak dapat dibuang"})
		return
	}

	if err := repository.DeleteScanSession(sessionID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Gagal membuang sesi"})
		return
	}

	pushStationIdle(sess.StationID)

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// GET /api/scan-session/:session_id/stream
func StreamScanSession(c *gin.Context) {
	sessionID := c.Param("session_id")

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	key := "scan-session-" + sessionID
	ch := registerSSE(key)
	defer unregisterSSE(key)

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
func scanSessionSSEKey(sessionID int) string {
	return fmt.Sprintf("scan-session-%d", sessionID)
}

func mustJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ---------------------------------------------------------------------
// Submit — now sources items from the scan session instead of POST arrays
// ---------------------------------------------------------------------

// POST /pengambilan/submit/:session_id
func SubmitRequest(c *gin.Context) {
	userID, _, userName, division := GetSessionUser(c)

	sessionID, err := strconv.Atoi(c.Param("session_id"))
	if err != nil {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title": "Pengambilan Sparepart", "Error": "Sesi tidak valid",
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	sess, err := repository.GetScanSessionByID(sessionID)
	if err != nil || sess == nil || (sess.Status != "active" && sess.Status != "expired") {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title": "Pengambilan Sparepart", "Error": "Sesi tidak dapat dikirim",
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	noWRWO := strings.TrimSpace(c.PostForm("no_wr_wo"))
	requesterName := strings.TrimSpace(c.PostForm("requester_name"))
	requesterSource := c.PostForm("requester_source")
	divisionInput := c.PostForm("division")
	mesinArea := strings.TrimSpace(c.PostForm("mesin_area"))

	if !isValidWRWO(noWRWO) {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title":     "Pengambilan Sparepart",
			"Error":     "Format No WR/WO tidak valid. Gunakan: WO-BAD-311273 (WO) atau 237830 (WR 6 digit)",
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	if requesterName == "" {
		requesterName = userName
	}
	if divisionInput != "" {
		division = divisionInput
	}

	sessionItems, err := repository.GetScanSessionItems(sessionID)
	if err != nil || len(sessionItems) == 0 {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title":     "Pengambilan Sparepart",
			"Error":     "Minimal harus ada 1 item sparepart",
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	req := &model.Request{
		NoWRWO:          noWRWO,
		PemohonID:       userID,
		RequesterName:   requesterName,
		RequesterSource: requesterSource,
		Division:        division,
		MesinArea:       mesinArea,
	}

	var items []model.RequestItem
	for _, si := range sessionItems {
		items = append(items, model.RequestItem{
			SparepartID: si.SparepartID,
			Jumlah:      si.Jumlah,
			NoBaki:      si.Lokasi,
		})
	}

	for i := range items {
		sp, err := repository.GetSparepartByID(items[i].SparepartID)
		if err != nil {
			continue
		}
		if sp.Stok == 0 {
			renderTemplate(c, "pengambilan/form.html", gin.H{
				"Title":     "Pengambilan Sparepart",
				"Error":     fmt.Sprintf(" Stok %s sudah habis (0). Tidak dapat direquest.", sp.NamaItem),
				"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
			})
			return
		}
		if items[i].Jumlah > sp.Stok {
			items[i].Jumlah = sp.Stok
		}
	}

	if division == "" {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title":     "Pengambilan Sparepart",
			"Error":     "Seksi wajib diisi.",
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	requestID, err := service.SubmitRequest(req, items)
	if err != nil {
		renderTemplate(c, "pengambilan/form.html", gin.H{
			"Title":     "Pengambilan Sparepart",
			"Error":     "Gagal mengirim request: " + err.Error(),
			"Divisions": []string{"MTC1", "MTC2", "UTL", "BM"},
		})
		return
	}

	_ = repository.CloseScanSession(sessionID)
	pushStationIdle(sess.StationID)

	c.Redirect(http.StatusFound, "/pengambilan/status/"+strconv.Itoa(requestID))
}

func ShowRequestStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}

	req, err := repository.GetRequestByID(id)
	if err != nil {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}

	validations, _ := repository.GetValidationsByRequest(id)

	renderTemplate(c, "pengambilan/status.html", gin.H{
		"Title":       "Status Request " + req.NoWRWO,
		"Request":     req,
		"Validations": validations,
	})
}

func resolveScanSession(sessionID int) (*model.ScanSession, error) {
	sess, err := repository.GetScanSessionByID(sessionID)
	if err != nil || sess == nil {
		return sess, err
	}
	if sess.Status == "active" && time.Now().After(sess.ExpiresAt) {
		_ = repository.MarkScanSessionExpired(sess.ID)
		sess.Status = "expired"
		pushStationSnapshot(sess.StationID, sess)
	}
	return sess, nil
}

func isValidWRWO(s string) bool {
	woPattern := regexp.MustCompile(`^[A-Za-z]{2}-[A-Za-z]{3}-\d{6}$`)
	wrPattern := regexp.MustCompile(`^\d{6}$`)
	return woPattern.MatchString(s) || wrPattern.MatchString(s)
}

// GET /pengambilan/pdt
func ShowPDTScan(c *gin.Context) {
	renderTemplate(c, "pengambilan/pdt.html", gin.H{
		"Title": "PDT Scan",
	})
}
